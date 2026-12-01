package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"runtime/debug"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/websocket"
)

func (s *InboxIngressService) persistMessage(ctx context.Context, event *model.MessageEvent) error {
	return s.persistMessageWithLeadEligibility(ctx, event, false)
}

func (s *InboxIngressService) persistMessageWithLeadEligibility(ctx context.Context, event *model.MessageEvent, trustedLive bool) error {
	if s.hubRepo == nil {
		return nil
	}
	// account_id 必须由链路显式给出（四条链路都写 Extra["account_id"]）。
	// **不再回落 "default"**：回落会让「链路漏填」变成「消息静默落进一个叫 default
	// 的假账号」，既查不出是谁发的，也无法用识别码解析回真实账号。
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	if accountID == "" {
		logger.Ctx(ctx).Error().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 拒绝落库：链路未提供 account_id（禁止回落 default）")
		return errors.New("inbox: event missing account_id")
	}

	now := time.Now()
	// 自然顺序口径：occurred_at 是客户端在消息发生当下冻结的时间，优先于通用
	// timestamp；两者都缺时只能标记为不可信并用 now 兜底落库，但要在 extra 留痕，
	// 绝不把「不知道发生时间」伪装成「现在发生」。
	messageTime := event.OccurredAt
	if messageTime.IsZero() {
		messageTime = event.Timestamp
	}
	untrustedTime := messageTime.IsZero()
	originalTime := messageTime
	if untrustedTime {
		messageTime = now
		logger.Ctx(ctx).Warn().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 发生时间缺失：上报未提供 occurred_at/timestamp，落库时间按 now 记为不可信")
	} else if messageTime.After(now.Add(InboxBackfillFutureTolerance)) {
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Time("orig_timestamp", messageTime).
			Msg("[Inbox] 时序修正：发生时间未来超过容差，截断为 now 并在 extra 留痕")
		messageTime = now
	}
	sentAt := messageTime
	occurredAt := originalTime
	if untrustedTime || originalTime.After(now.Add(InboxBackfillFutureTolerance)) {
		occurredAt = messageTime
	}

	clientSeq := event.ClientSeq
	replyToSeq := event.ReplyToSeq
	occurredPtr := occurredAt
	direction := "inbound"
	if event.SenderType == "self" || event.SenderType == "agent" {
		direction = "outbound"
	}

	if direction == "outbound" && event.ConversationID != "" && (event.ReceiverID == "" || event.ReceiverID == event.SenderID) {
		event.ReceiverID = event.ConversationID
	}
	// outbound 方向永不被认领推送（status=received），inbound 方向不触发 AI；
	// IsAIReply 不再按 direction==outbound 误标（采集回推的公告会被当 AI 回复）。
	notice := IsPlatformSystemNotice(event.Content)
	if notice {
		if event.Extra == nil {
			event.Extra = map[string]any{}
		}
		event.Extra["sender_type"] = "system"
		event.IsAIReply = false
	}

	visibility := hubIngressVisibilityFromEvent(event)
	hub := &model.MessageHub{
		// 非文本消息的 msg_id 用带类型口径（002-multi-type-messages）：event_id 为空时
		// 兜底生成的哈希并入 msg_type+media_url，否则同会话两张图（content 同为「[图片]」
		// 占位符）哈希碰撞，第二条被钩子2 判重吞掉。文本消息与旧口径逐字节一致。
		MsgID:     firstNonEmpty(event.EventID, ContentHashMsgIDTyped(event.Channel, event.ConversationID, event.MsgType, event.MediaURL, event.Content)),
		Platform:  event.Channel,
		AccountID: accountID,
		Direction: direction,
		// WA / TG / QQ 三渠道共同的落库点，且不经 hub.Push → Normalize 的词表校验：
		// event.MsgType 是渠道官方名（WA 的 document/sticker…），原样写进去就是写一行
		// 工作台「按类型筛选」（msg_type = ?）与 by_msg_type 统计永远筛不到的记录。
		// 这里只归一不校验：校验会把整条消息丢掉。
		MsgType:            InboundHubMsgType(event.MsgType),
		SenderID:           event.SenderID,
		SenderName:         event.SenderName,
		SenderAvatar:       model.TruncateMediaURL(event.SenderAvatar),
		ReceiverID:         event.ReceiverID,
		Content:            event.Content,
		MediaURL:           model.TruncateMediaURL(event.MediaURL),
		ConversationID:     event.ConversationID,
		IsGroup:            event.IsGroup,
		GroupID:            event.GroupID,
		IsAIReply:          event.IsAIReply && !notice,
		AIAgent:            event.AIAgent,
		IsRead:             false,
		SentAt:             sentAt,
		OccurredAt:         &occurredPtr,
		ClientSeq:          &clientSeq,
		ConversationKey:    event.ConversationKey,
		ReplyToEventID:     event.ReplyToEventID,
		ReplyToSeq:         &replyToSeq,
		Extra:              nil,
		Visibility:         visibility.Visibility,
		AudienceJSON:       append([]string{}, visibility.Audience...),
		VisibilityEvidence: visibility.Evidence,
	}

	// dedup_hash 列与 interceptInbound 的 Redis 窗口键共用 MediaAwareDedupInput（F1 收口）：
	// 媒体消息并入 msg_type+media_url，键与列可互相对账；文本消息逐字节与旧口径一致。
	hub.DedupHash = ContentHashWithSender(event.Channel, s.senderKeyForDedup(event), MediaAwareDedupInput(event.MsgType, event.MediaURL, event.Content))

	if hub.Direction == "inbound" {
		hub.Status = "received"
	}
	// 网关上报的 outbound 是平台上已发生的事实（自己/账号此前发出的气泡），
	// 不是待发送队列；必须落 delivered，否则历史回放与方向回声会被再次推送。
	if hub.Direction == "outbound" {
		hub.Status = "delivered"
	}
	if notice && hub.Direction == "outbound" {
		hub.Status = "received" // 公告留痕即可，永不进下行队列（不浪费平台额度）
	}

	if hub.TraceID == "" {
		if hub.Direction == "inbound" {
			hub.TraceID = tracing.LinkInboundTraceID(ctx, hub.ConversationID)
		} else {
			hub.TraceID = tracing.LinkOutboundTraceID(ctx, hub.ConversationID)
		}
	}
	if event.Extra != nil {
		extra := model.JSONMap{}
		for k, v := range event.Extra {
			extra[k] = v
		}
		hub.Extra = extra
	}
	if hub.Extra == nil {
		hub.Extra = model.JSONMap{}
	}
	for k, v := range hubIngressAuthorityExtraFromEvent(ctx, accountID, event) {
		hub.Extra[k] = v
	}
	// 时序/顺序证据留痕：发生时间是冻结事实，落库时间是到达事实，两者都可能被
	// 修正；把原始值和修正原因写进 extra，运维可对账而不需要猜。
	if untrustedTime {
		hub.Extra["time_untrusted"] = true
	}
	if !originalTime.IsZero() && !originalTime.Equal(messageTime) {
		hub.Extra["original_occurred_at"] = originalTime.UnixMilli()
	}
	if event.ReplyToEventID != "" {
		hub.Extra["reply_to_event_id"] = event.ReplyToEventID
	}
	if event.ReplyToSeq > 0 {
		hub.Extra["reply_to_seq"] = event.ReplyToSeq
	}
	if hub.Extra != nil {
		delete(hub.Extra, "bridge_lead_eligible")
	}
	hub.BridgeLeadEligible = trustedLive && bridgeLeadEventEligible(event, accountID, notice, now)
	if len(event.History) > 0 {
		if hub.Extra == nil {
			hub.Extra = model.JSONMap{}
		}
		hub.Extra["history"] = event.History
	}
	// 关联由服务端完整作用域派生，不接受客户端自称的turn。
	if hub.Extra != nil {
		delete(hub.Extra, "turn_id")
		delete(hub.Extra, "answer_attempt")
	}
	carrier := tracing.CarrierForHub(ctx, hub)
	ctx = tracing.WithCarrier(ctx, carrier)
	if hub.Extra == nil {
		hub.Extra = model.JSONMap{}
	}
	if carrier.TurnID != "" {
		hub.Extra["turn_id"] = carrier.TurnID
	}

	var persisted bool
	defer func() {
		if !persisted || hub == nil {
			return
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
				}
			}()
			// T049：线索发现模块独立启停闸门。按 channel_account.lead_mining_agent_id 判定；
			// 关闭时只跳过线索发现，绝不触碰自动回复触发（两条腿互不调用）。
			// 闸门未装配时回落到 legacy Enqueue，保持既有行为。
			if s.leadDiscoverySvc != nil {
				s.leadDiscoverySvc.Process(ctx, hub)
			} else if s.leadMiningSvc != nil {
				s.leadMiningSvc.Enqueue(hub)
			}
			if err := websocket.BroadcastToAgents(ctx, websocket.TypeNewMessage, map[string]any{
				"msg_id":          hub.MsgID,
				"platform":        hub.Platform,
				"conversation_id": hub.ConversationID,
				"direction":       hub.Direction,
				"sender_name":     hub.SenderName,
				"content":         hub.Content,
				"sent_at":         hub.SentAt,
			}); err != nil {
				logger.Warnf("[Ingest] 广播新消息给客服失败 conv=%s: %v", hub.ConversationID, err)
			}

			if hub.Direction == "inbound" && event.SessionID != "" {
				if s.feedbackRepo != nil {
					if rows, err := s.feedbackRepo.UpdateCustomerAcceptBySession(ctx, event.SessionID); err != nil {
						logger.Warnf("[feedback] UpdateCustomerAcceptBySession failed session=%s: %v", event.SessionID, err)
					} else if rows > 0 {
						logger.Debugf("[feedback] customer_accept marked session=%s rows=%d", event.SessionID, rows)
					}
				}
			}
		}()
	}()

	ingestStarted := time.Now()
	_, err := s.withIngestLock(ctx, event.ConversationID, func() error {

		if s.hubRepo != nil && event.ConversationID != "" {
			if anchor, aerr := s.hubRepo.GetLastByConversation(ctx, event.ConversationID); aerr == nil && anchor != nil {
				if sentAt.Before(anchor.SentAt) {
					logger.Ctx(ctx).Info().
						Str("channel", event.Channel).
						Str("conv_id", event.ConversationID).
						Str("event_id", event.EventID).
						Time("msg_timestamp", sentAt).
						Time("anchor_timestamp", anchor.SentAt).
						Msg("[Inbox] 时序锚点：消息 timestamp 早于锚点，标记为 backfill 历史堆积")
				}
			}
		}

		if s.inboxSvc != nil && hub.Direction == "inbound" {
			if _, uerr := s.inboxSvc.UpsertFromHubMessageTx(ctx, hub, s.hubRepo); uerr != nil {
				if isDuplicateKey(uerr) {
					logger.Warnf("[Inbox] message_hub duplicate msg_id (idempotent skip): msg_id=%s session=%s",
						event.EventID, event.SessionID)
					return nil
				}
				return uerr
			}
			persisted = true
			ingestCompleted := time.Now()

			tracing.RecordNode(ctx, tracing.NodeSpan{
				TraceID:        hub.TraceID,
				ConversationID: hub.ConversationID,
				AccountID:      hub.AccountID,
				Channel:        hub.Platform,
				Node:           tracing.NodeIngest,
				Direction:      hub.Direction,
				MsgID:          hub.MsgID,
				Input: map[string]any{
					"channel":     event.Channel,
					"account_id":  accountID,
					"conv_id":     event.ConversationID,
					"sender_id":   event.SenderID,
					"sender_type": event.SenderType,
					"event_id":    event.EventID,
					"content_len": len(event.Content),
					"direction":   hub.Direction,
				},
				Output: map[string]any{
					"msg_id": hub.MsgID,
					"status": hub.Status,
					"id":     hub.ID,
				},
				DurationMs:       ingestCompleted.Sub(ingestStarted).Milliseconds(),
				StartedAt:        &ingestStarted,
				CompletedAt:      &ingestCompleted,
				DurationMeasured: true,
				Expected:         "客户消息落库 message_hub + 同步 inbox_conversations（平台统一收件箱可见）",
				Status:           tracing.StatusOk,
			})

			tracing.RecordNode(ctx, tracing.NodeSpan{
				TraceID:        hub.TraceID,
				ConversationID: hub.ConversationID,
				AccountID:      hub.AccountID,
				Channel:        hub.Platform,
				Node:           tracing.NodeInboxSync,
				Direction:      hub.Direction,
				MsgID:          hub.MsgID,
				Input:          map[string]any{"conv_id": event.ConversationID},
				Output:         map[string]any{"synced": true, "id": hub.ID},
				Expected:       "inbox_conversations 已建立/更新（避免 sync_gap：桥接活跃但平台收件箱看不到）",
				Status:         tracing.StatusOk,
			})
			return nil
		}
		if cerr := s.hubRepo.Create(ctx, hub); cerr != nil {
			if isDuplicateKey(cerr) {
				logger.Warnf("[Inbox] message_hub duplicate msg_id (idempotent skip): msg_id=%s session=%s",
					event.EventID, event.SessionID)
				return nil
			}
			return cerr
		}
		persisted = true
		ingestCompleted := time.Now()

		tracing.RecordNode(ctx, tracing.NodeSpan{
			TraceID:        hub.TraceID,
			ConversationID: hub.ConversationID,
			AccountID:      hub.AccountID,
			Channel:        hub.Platform,
			Node:           tracing.NodeIngest,
			Direction:      hub.Direction,
			MsgID:          hub.MsgID,
			Input: map[string]any{
				"channel":     event.Channel,
				"account_id":  accountID,
				"conv_id":     event.ConversationID,
				"sender_id":   event.SenderID,
				"sender_type": event.SenderType,
				"event_id":    event.EventID,
				"content_len": len(event.Content),
				"direction":   hub.Direction,
			},
			Output: map[string]any{
				"msg_id": hub.MsgID,
				"status": hub.Status,
				"id":     hub.ID,
			},
			DurationMs:       ingestCompleted.Sub(ingestStarted).Milliseconds(),
			StartedAt:        &ingestStarted,
			CompletedAt:      &ingestCompleted,
			DurationMeasured: true,
			Expected:         "消息落库 message_hub",
			Status:           tracing.StatusOk,
		})
		return nil
	})
	return err
}

// bridgeHistorySenderUnknown 旧客户端历史回放会把客户气泡标成 outbound，且只写 sender_type=unknown。
// 只有这种无身份行才允许用后续客户方向证据纠正；明确的 self/agent 行不在此列。
func bridgeHistorySenderUnknown(hub *model.MessageHub) bool {
	if hub == nil || hub.Extra == nil {
		return false
	}
	t, _ := hub.Extra["sender_type"].(string)
	return t == "unknown"
}

func (s *InboxIngressService) PersistBridgeHistory(ctx context.Context, event *model.MessageEvent, direction string) error {
	if isPlaceholderOnlyMessage(event) {
		return nil
	}
	if err := s.NormalizeEvent(ctx, event); err != nil {
		return err
	}
	// 历史行只接受方向自洽的两类：客户=inbound、自己/坐席=outbound。
	// 旧客户端会把方向未知的历史一律标为 outbound，进库后就成了待发队列；
	// 这类行无法证明归属，直接丢弃比污染收件箱安全。
	switch direction {
	case "inbound":
		if event.SenderType == "self" || event.SenderType == "agent" {
			logger.Ctx(ctx).Warn().Str("channel", event.Channel).Str("event_id", event.EventID).
				Msg("[Inbox] 跳过方向冲突的历史行：customer 方向但发送者是自己")
			return nil
		}
	case "outbound":
		if event.SenderType != "self" && event.SenderType != "agent" {
			logger.Ctx(ctx).Warn().Str("channel", event.Channel).Str("event_id", event.EventID).
				Str("sender_type", event.SenderType).
				Msg("[Inbox] 跳过方向冲突的历史行：outbound 方向但发送者不是自己")
			return nil
		}
	default:
		logger.Ctx(ctx).Info().Str("channel", event.Channel).Str("event_id", event.EventID).
			Str("direction", direction).Msg("[Inbox] 跳过方向未知的历史行")
		return nil
	}

	if direction == "outbound" && event.ConversationID != "" && (event.ReceiverID == "" || event.ReceiverID == event.SenderID) {
		event.ReceiverID = event.ConversationID
	}
	if (event.SenderType == "self" || event.SenderType == "agent") && looksDegenerateText(event.Content) {
		logger.Ctx(ctx).Warn().Str("channel", event.Channel).Str("event_id", event.EventID).
			Int("content_runes", len([]rune(event.Content))).
			Msg("[Inbox] 跳过退化的历史自发言文本：疑似模型重复拼接")
		return nil
	}

	if s.hubRepo != nil && event.EventID != "" {
		if existing, err := s.hubRepo.GetByMsgID(ctx, event.EventID); err == nil && existing != nil && existing.ConversationID == event.ConversationID {
			// 旧客户端把认不出方向的气泡按 customer/outbound 兜底，这类证据不能拿来翻转方向。
			// 只有新客户端给出与发送者身份自洽、且方向观测不是 unknown 的证据才允许纠正。
			trustedShip := !inboundDirectionUnverified(event)
			correctInbound := direction == "inbound" && event.SenderType == "customer" && trustedShip
			correctOutbound := direction == "outbound" && (event.SenderType == "self" || event.SenderType == "agent") && trustedShip
			if bridgeHistorySenderUnknown(existing) && (correctInbound || correctOutbound) {
				if err := s.hubRepo.CorrectBridgeHistoryDirection(ctx, event.EventID, event.ConversationID,
					direction, event.SenderType, event.SenderID, event.SenderName); err != nil {
					logger.Ctx(ctx).Warn().Err(err).
						Str("event_id", event.EventID).
						Str("direction", direction).
						Msg("[Inbox] 修正历史行方向失败")
				} else {
					logger.Ctx(ctx).Info().
						Str("module", "bridge").
						Str("event_id", event.EventID).
						Str("old_direction", existing.Direction).
						Str("new_direction", direction).
						Str("sender_type", event.SenderType).
						Str("sender_id", event.SenderID).
						Msg("[Inbox] 已修正历史行的方向与发送者")
				}
			}
			logger.Ctx(ctx).Info().
				Str("module", "bridge").
				Str("event_id", event.EventID).
				Str("existing_direction", existing.Direction).
				Str("conv_id", event.ConversationID).
				Str("channel", event.Channel).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2 命中：msg_id 已存在，幂等跳过（防回环）")
			return nil
		}
	}

	// 钩子2.5 全部按内容判等，是「内容即身份」时代的产物。上报方一旦用 `mh:<hash>#<n>` 这种
	// 发生次数身份显式声明「这是同一句话的第二条」（§8.3-17），内容维度就没有权判它重复；
	// 上面的钩子2（msg_id 精确判等）不受影响，所以同一帧重发依旧只有一行。
	// 例外是入站行撞上本会话的出站原文：发生次数只能区分同方向的两句话，页面上我们自己的
	// 回复被认成客户气泡时同样带 `#n`，这时仍要按出站回显挡掉（与实时入站的回显判定一致）。
	distinct := eventAssertsDistinctMessage(event.EventID)
	if s.hubRepo != nil && event.Content != "" && event.Channel != "" && (!distinct || direction == "inbound") {
		echoSince := time.Now().Add(-InboxOutboundEchoWindow)
		// canonical contentHash 不区分方向，只对非 `#n` 行判等；下面两个查找只看出站行。
		if !distinct {
			canonicalHash := ContentHashMsgID(event.Channel, event.ConversationID, event.Content)
			if existing, err := s.hubRepo.GetByContentHash(ctx, canonicalHash, event.ConversationID, echoSince); err == nil && existing != nil && existing.ConversationID == event.ConversationID {
				logger.Ctx(ctx).Info().
					Str("module", "bridge").
					Str("canonical_hash", canonicalHash).
					Str("existing_msg_id", existing.MsgID).
					Str("existing_direction", existing.Direction).
					Str("conv_id", event.ConversationID).
					Str("channel", event.Channel).
					Str("sender_id", event.SenderID).
					Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：canonical contentHash 已存在，幂等跳过（防回环）")
				return nil
			}
		}
		if existing, err := s.hubRepo.GetByPlatformContent(ctx, event.Channel, event.Content, event.ConversationID, echoSince); err == nil && existing != nil {
			logger.Ctx(ctx).Info().
				Str("module", "bridge").
				Str("existing_msg_id", existing.MsgID).
				Str("existing_direction", existing.Direction).
				Str("conv_id", event.ConversationID).
				Str("channel", event.Channel).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：platform+content 已存在，幂等跳过（防回环）")
			return nil
		}

		if existing, err := s.hubRepo.GetByPlatformContentNormalized(ctx, event.Channel, event.Content, event.ConversationID, echoSince); err == nil && existing != nil {
			logger.Ctx(ctx).Info().
				Str("module", "bridge").
				Str("existing_msg_id", existing.MsgID).
				Str("existing_direction", existing.Direction).
				Str("existing_conv_id", existing.ConversationID).
				Str("conv_id", event.ConversationID).
				Str("channel", event.Channel).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：normalized platform+content 已存在，幂等跳过（防回环）")
			return nil
		}
	}
	return s.persistHistoryMessage(ctx, event, direction)
}

func (s *InboxIngressService) persistHistoryMessage(ctx context.Context, event *model.MessageEvent, direction string) error {
	if s.hubRepo == nil {
		return nil
	}
	// 同 persistMessage：不回落 default。历史补拉若缺 account_id，跳过并留痕，
	// 不中断主流程（历史不是实时路径，丢一条比写错归属好）。
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	if accountID == "" {
		logger.Ctx(ctx).Warn().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Msg("[Inbox] 跳过历史落库：未提供 account_id（禁止回落 default）")
		return nil
	}
	hub := &model.MessageHub{
		// 同 persistMessage：非文本空 event_id 兜底哈希并入类型与媒体（002-multi-type-messages）。
		MsgID:     firstNonEmpty(event.EventID, ContentHashMsgIDTyped(event.Channel, event.ConversationID, event.MsgType, event.MediaURL, event.Content)),
		Platform:  event.Channel,
		AccountID: accountID,
		Direction: direction,
		// WA / TG / QQ 三渠道共同的落库点，且不经 hub.Push → Normalize 的词表校验：
		// event.MsgType 是渠道官方名（WA 的 document/sticker…），原样写进去就是写一行
		// 工作台「按类型筛选」（msg_type = ?）与 by_msg_type 统计永远筛不到的记录。
		// 这里只归一不校验：校验会把整条消息丢掉。
		MsgType:        InboundHubMsgType(event.MsgType),
		SenderID:       event.SenderID,
		SenderName:     event.SenderName,
		SenderAvatar:   model.TruncateMediaURL(event.SenderAvatar),
		ReceiverID:     event.ReceiverID,
		Content:        event.Content,
		MediaURL:       model.TruncateMediaURL(event.MediaURL),
		ConversationID: event.ConversationID,
		IsGroup:        event.IsGroup,
		GroupID:        event.GroupID,

		IsAIReply: direction == "outbound" && !IsPlatformSystemNotice(event.Content),
		AIAgent:   event.AIAgent,
		IsRead:    direction == "outbound",
		SentAt:    event.Timestamp,
	}
	// 历史事件也保留归一后的自然排序与回复关联；客户端未提供的可选值仍留空。
	if !event.OccurredAt.IsZero() {
		occurredAt := event.OccurredAt
		hub.OccurredAt = &occurredAt
	}
	if event.ClientSeq != 0 {
		clientSeq := event.ClientSeq
		hub.ClientSeq = &clientSeq
	}
	hub.ConversationKey = event.ConversationKey
	hub.ReplyToEventID = event.ReplyToEventID
	if event.ReplyToSeq != 0 {
		replyToSeq := event.ReplyToSeq
		hub.ReplyToSeq = &replyToSeq
	}
	// 历史帧是已在平台上发生的事实：入站已收到、出站已由账号发出。
	// 若留空，数据库默认把出站行写成 pending，扩展开机回放历史时会把
	// 客户消息/自己此前的回复当成待发送队列重新发出去。
	switch direction {
	case "outbound":
		hub.Status = "delivered"
	case "inbound":
		hub.Status = "received"
	}
	if IsPlatformSystemNotice(event.Content) {
		if event.Extra == nil {
			event.Extra = map[string]any{}
		}
		event.Extra["sender_type"] = "system"
		hub.Status = "received"
	}
	if event.Extra != nil {
		extra := model.JSONMap{}
		for k, v := range event.Extra {
			extra[k] = v
		}
		hub.Extra = extra

		if v, ok := event.Extra["status"].(string); ok && v != "" && hub.Status != "received" {
			hub.Status = v
		}
	}
	if err := s.hubRepo.Create(ctx, hub); err != nil {

		if isDuplicateKey(err) {
			logger.Warnf("[Inbox] message_hub duplicate msg_id (history idempotent skip): msg_id=%s session=%s",
				event.EventID, event.ConversationID)
			return nil
		}
		return err
	}

	// 历史帧是回放事实，不是待下发队列：这里绝不发布 SSE。发布会让扩展把同一条文案
	// 重新打进页面，下一轮窗口历史再把它带回来，形成自我放大的重复发送回环。

	if s.inboxSvc != nil {

		if _, err := s.inboxSvc.UpsertFromHubMessage(ctx, hub); err != nil {
			logger.Warnf("[Inbox] 桥接历史消息同步统一收件箱失败(conv=%s): %v", event.ConversationID, err)
		}
	}
	return nil
}
