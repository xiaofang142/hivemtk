package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"runtime/debug"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/websocket"
)

var errInboundFragmentDropped = errors.New("inbound: outbound content fragment dropped")

func (s *InboxIngressService) persistMessage(ctx context.Context, event *model.MessageEvent) error {
	return s.persistMessageWithLeadEligibility(ctx, event, false)
}

func (s *InboxIngressService) persistMessageWithLeadEligibility(ctx context.Context, event *model.MessageEvent, trustedLive bool) error {
	if s.hubRepo == nil {
		return nil
	}
	ctx = qualityReceiptTenantContext(ctx)
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	if accountID == "" {
		logger.Ctx(ctx).Error().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 拒绝落库：链路未提供 account_id（禁止回落 default）")
		return errors.New("inbox: event missing account_id")
	}

	now := time.Now()
	messageTime := event.OccurredAt
	if messageTime.IsZero() {
		messageTime = event.Timestamp
	}
	untrustedTime := messageTime.IsZero()
	originalTime := messageTime
	if untrustedTime {
		messageTime = now
		logger.Ctx(ctx).Warn().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 发生时间缺失：上报未提供 occurred_at/timestamp，落库时间按 now 记为不可信")
	} else if messageTime.After(now.Add(InboxBackfillFutureTolerance)) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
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

	replyToSeq := event.ReplyToSeq
	occurredPtr := occurredAt
	direction := "inbound"
	if event.SenderType == "self" || event.SenderType == "agent" {
		direction = "outbound"
	}

	if direction == "outbound" && event.ConversationID != "" && (event.ReceiverID == "" || event.ReceiverID == event.SenderID) {
		event.ReceiverID = event.ConversationID
	}
	if direction == "outbound" && event.Content != "" && s.isOutboundFragmentOfRecent(ctx, event, event.Content) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Int("runes", utf8.RuneCountInString(event.Content)).
			Msg("[Inbox] 丢弃出站碎片：与近期出站正文互为包含/重排关系")
		if event.Extra == nil {
			event.Extra = map[string]any{}
		}
		event.Extra["fragment_dropped"] = true
		return errInboundFragmentDropped
	}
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
		MsgID:              firstNonEmpty(event.EventID, ContentHashMsgIDTyped(event.GroupCode, event.ConversationID, event.MsgType, event.MediaURL, event.Content)),
		GroupCode:          normalizeServiceGroupCode(event.GroupCode),
		AccountID:          accountID,
		InstallationID:     event.InstallationID,
		TenantID:           tenant.WriteTenantID(ctx),
		Direction:          direction,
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
		ConversationKey:    event.ConversationKey,
		ReplyToEventID:     event.ReplyToEventID,
		ReplyToSeq:         &replyToSeq,
		Extra:              nil,
		Visibility:         visibility.Visibility,
		AudienceJSON:       append([]string{}, visibility.Audience...),
		VisibilityEvidence: visibility.Evidence,
	}
	if event.ClientSeq != 0 {
		clientSeq := event.ClientSeq
		hub.ClientSeq = &clientSeq
	}

	hub.DedupHash = ContentHashWithSender(event.GroupCode, s.senderKeyForDedup(event), MediaAwareDedupInput(event.MsgType, event.MediaURL, event.Content))

	if hub.Direction == "inbound" {
		hub.Status = "received"
	}
	if hub.Direction == "outbound" {
		hub.Status = "delivered"
	}
	if notice && hub.Direction == "outbound" {
		hub.Status = "received"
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
	rawSourcePlatform := strings.ToLower(strings.TrimSpace(event.GroupCode))
	if rawSourcePlatform != "" && rawSourcePlatform != hub.GroupCode {
		hub.Extra["source_channel"] = rawSourcePlatform
	}
	for k, v := range hubIngressAuthorityExtraFromEvent(ctx, accountID, event) {
		hub.Extra[k] = v
	}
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
		delete(hub.Extra, "analysis_eligible")
		delete(hub.Extra, "analysis_account_id")
	}
	hub.BridgeLeadEligible = trustedLive && bridgeLeadEventEligible(event, accountID, notice, now)
	if len(event.History) > 0 {
		if hub.Extra == nil {
			hub.Extra = model.JSONMap{}
		}
		hub.Extra["history"] = event.History
	}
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
			if leadAnalysisDiscoveryEligible(hub) {
				if s.leadDiscoverySvc != nil {
					s.leadDiscoverySvc.Process(ctx, hub)
				} else if s.leadMiningSvc != nil {
					s.leadMiningSvc.Enqueue(hub)
				}
			}
			EnqueueCustomerProfile(hub)
			if err := websocket.BroadcastToAgents(ctx, websocket.TypeNewMessage, map[string]any{
				"msg_id":          hub.MsgID,
				"platform":        hub.GroupCode,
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
		backfill := hubIsBridgeHistoryRow(hub) || hub.Extra["history_only"] == true || hub.Extra["backfill"] == true || hub.Extra["is_backfill"] == true
		if s.hubRepo != nil && event.ConversationID != "" {
			if anchor, aerr := s.hubRepo.GetLastInboundInScope(ctx, event.GroupCode, accountID, event.ConversationID); aerr == nil && anchor != nil {
				if sentAt.Before(anchor.SentAt) {
					backfill = true
					logger.Ctx(ctx).Info().
						Str("channel", event.GroupCode).
						Str("conv_id", event.ConversationID).
						Str("event_id", event.EventID).
						Time("msg_timestamp", sentAt).
						Time("anchor_timestamp", anchor.SentAt).
						Msg("[Inbox] 时序锚点：消息 timestamp 早于最近入站锚点，标记为 backfill 历史堆积")
				}
			}
		}
		s.markTrustedLeadAnalysis(ctx, event, hub, trustedLive && !backfill, notice, now)
		hubRepo := repository.NewMessageHubRepositoryWithInboundReceipts(s.hubRepo, s.buildQualityReceipts, backfill)
		hubRepo = hubRepo.WithSupplyChainTaskEnqueue(ctx, func(callbackCtx context.Context, persistedHub *model.MessageHub, writer repository.SupplyChainTaskWriter) error {
			if !supplyChainIngressCandidate(event, persistedHub, trustedLive, backfill, now) {
				return nil
			}
			callbackTenantID, tenantBound := tenant.FromContext(callbackCtx)
			if !tenantBound || tenant.IsSystemScope(callbackCtx) || callbackTenantID != persistedHub.TenantID {
				return nil
			}
			namespace := ""
			if persistedHub.Extra != nil {
				namespace, _ = persistedHub.Extra["account_namespace"].(string)
			}
			canonicalAccountID, accountValid, identityErr := s.hubRepo.SupplyChainCanonicalAccountID(
				callbackCtx, persistedHub.TenantID, persistedHub.GroupCode, namespace, persistedHub.AccountID,
			)
			if identityErr != nil {
				logger.Ctx(callbackCtx).Warn().Err(identityErr).
					Str("channel", event.GroupCode).Str("account_id", persistedHub.AccountID).
					Msg("[SupplyChain] 入队账号身份映射失败，已跳过任务")
				return nil
			}
			if !accountValid {
				return nil
			}
			supplyChainHub := *persistedHub
			supplyChainHub.AccountID = canonicalAccountID
			binding, authorization, configurationVersion, authorizationErr := writer.FindSupplyChainTaskAuthorization(callbackCtx, supplyChainHub.TenantID, supplyChainHub.AccountID)
			if authorizationErr != nil {
				logger.Ctx(callbackCtx).Warn().Err(authorizationErr).
					Str("channel", event.GroupCode).Str("account_id", supplyChainHub.AccountID).
					Msg("[SupplyChain] 入站任务授权校验失败，保留入站消息")
				return nil
			}
			if !supplyChainIngressEligible(event, &supplyChainHub, trustedLive, backfill, binding, authorization, now) {
				return nil
			}
			if binding == nil || authorization == nil || binding.Version != configurationVersion {
				return nil
			}
			if err := writer.EnqueueSupplyChainTask(callbackCtx, supplyChainHub.TenantID, event.EventID, supplyChainHub.ID, binding, authorization); err != nil {
				logger.Ctx(callbackCtx).Warn().Err(err).
					Str("channel", event.GroupCode).Str("account_id", supplyChainHub.AccountID).
					Msg("[SupplyChain] 入站任务入队失败，保留入站消息")
				return nil
			}
			return nil
		})

		if s.inboxSvc != nil && hub.Direction == "inbound" {
			if _, uerr := s.inboxSvc.UpsertFromHubMessageTx(ctx, hub, hubRepo); uerr != nil {
				return s.hubRepo.ResolveMessageCreateError(ctx, hub, uerr)
			}
			hubRepo.RunInboundPostCommit(ctx, hub)
			persisted = hub.ID != 0
			ingestCompleted := time.Now()

			tracing.RecordNode(ctx, tracing.NodeSpan{
				TraceID:        hub.TraceID,
				ConversationID: hub.ConversationID,
				AccountID:      hub.AccountID,
				GroupCode:      hub.GroupCode,
				Node:           tracing.NodeIngest,
				Direction:      hub.Direction,
				MsgID:          hub.MsgID,
				Input: map[string]any{
					"channel":     event.GroupCode,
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
				GroupCode:      hub.GroupCode,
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
		if cerr := hubRepo.Create(ctx, hub); cerr != nil {
			return s.hubRepo.ResolveMessageCreateError(ctx, hub, cerr)
		}
		persisted = true
		ingestCompleted := time.Now()

		tracing.RecordNode(ctx, tracing.NodeSpan{
			TraceID:        hub.TraceID,
			ConversationID: hub.ConversationID,
			AccountID:      hub.AccountID,
			GroupCode:      hub.GroupCode,
			Node:           tracing.NodeIngest,
			Direction:      hub.Direction,
			MsgID:          hub.MsgID,
			Input: map[string]any{
				"channel":     event.GroupCode,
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
	}, inboxScopeForEvent(event))
	return err
}

func (s *InboxIngressService) markTrustedLeadAnalysis(ctx context.Context, event *model.MessageEvent, hub *model.MessageHub, trustedLive, notice bool, now time.Time) {
	if !trustedLive || notice || hub.Direction != "inbound" || event.IsAIReply ||
		(event.SenderType != "customer" && event.SenderType != "user") ||
		inboundDirectionUnverified(event) || leadMiningSkipHub(hub) || strings.TrimSpace(hub.Content) == "" ||
		strings.TrimSpace(event.EventID) == "" || !leadAnalysisIdentifier(event.SenderID) ||
		strings.TrimSpace(event.ConversationID) == "" || hub.AccountID == "default" ||
		hub.Visibility == model.VisibilityUnknown || hubIsBridgeHistoryRow(hub) {
		return
	}
	for _, key := range []string{"event_id_untrusted", "time_untrusted", "history_only", "backfill", "is_backfill"} {
		if marked, _ := event.Extra[key].(bool); marked {
			return
		}
	}
	occurredAt := event.OccurredAt
	if occurredAt.IsZero() || occurredAt.Before(now.Add(-InboxAnalysisWindow)) || occurredAt.After(now.Add(InboxBackfillFutureTolerance)) {
		return
	}
	decision, err := s.leadDiscoverySvc.messageGate().Decide(ctx,
		messagePolicyScope(event.GroupCode, hub.AccountID, hub.IsGroup, hub.Extra), AccountMessageLead)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("event_id", hub.MsgID).Msg("[Inbox] 账号线索策略未核实，仅持久化消息")
		return
	}
	if !decision.Enabled || decision.Account == nil {
		return
	}
	if leadMiningDisabled() {
		return
	}
	hub.Extra["analysis_eligible"] = true
	hub.Extra["analysis_account_id"] = strconv.FormatUint(uint64(decision.Account.ID), 10)
}

func bridgeHistorySenderUnknown(hub *model.MessageHub) bool {
	if hub == nil || hub.Extra == nil {
		return false
	}
	t, _ := hub.Extra["sender_type"].(string)
	return t == "unknown"
}

func (s *InboxIngressService) PersistBridgeHistory(ctx context.Context, event *model.MessageEvent, direction string) error {
	_, err := s.PersistBridgeHistoryWithStatus(ctx, event, direction)
	return err
}

func (s *InboxIngressService) PersistBridgeHistoryWithStatus(ctx context.Context, event *model.MessageEvent, direction string) (string, error) {
	if isPlaceholderOnlyMessage(event) {
		return "", nil
	}
	if err := s.NormalizeEvent(ctx, event); err != nil {
		return "", err
	}
	switch direction {
	case "inbound":
		if event.SenderType == "self" || event.SenderType == "agent" {
			logger.Ctx(ctx).Warn().Str("channel", event.GroupCode).Str("event_id", event.EventID).
				Msg("[Inbox] 跳过方向冲突的历史行：customer 方向但发送者是自己")
			return "", nil
		}
	case "outbound":
		if event.SenderType != "self" && event.SenderType != "agent" {
			logger.Ctx(ctx).Warn().Str("channel", event.GroupCode).Str("event_id", event.EventID).
				Str("sender_type", event.SenderType).
				Msg("[Inbox] 跳过方向冲突的历史行：outbound 方向但发送者不是自己")
			return "", nil
		}
	default:
		logger.Ctx(ctx).Info().Str("channel", event.GroupCode).Str("event_id", event.EventID).
			Str("direction", direction).Msg("[Inbox] 跳过方向未知的历史行")
		return "", nil
	}

	if direction == "outbound" && event.ConversationID != "" && (event.ReceiverID == "" || event.ReceiverID == event.SenderID) {
		event.ReceiverID = event.ConversationID
	}
	if (event.SenderType == "self" || event.SenderType == "agent") && looksDegenerateText(event.Content) {
		logger.Ctx(ctx).Warn().Str("channel", event.GroupCode).Str("event_id", event.EventID).
			Int("content_runes", len([]rune(event.Content))).
			Msg("[Inbox] 跳过退化的历史自发言文本：疑似模型重复拼接")
		return "", nil
	}

	if s.hubRepo != nil && event.EventID != "" {
		if existing, err := s.findIngressEvent(ctx, event, event.EventID); err != nil {
			return "", fmt.Errorf("查询历史消息身份失败: %w", err)
		} else if existing != nil {
			trustedShip := !inboundDirectionUnverified(event)
			correctInbound := direction == "inbound" && event.SenderType == "customer" && trustedShip
			correctOutbound := direction == "outbound" && (event.SenderType == "self" || event.SenderType == "agent") && trustedShip
			if bridgeHistorySenderUnknown(existing) && (correctInbound || correctOutbound) {
				if err := s.hubRepo.CorrectBridgeHistoryDirection(ctx, event.GroupCode, resolveAccountID(event), event.EventID, event.ConversationID,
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
				Str("channel", event.GroupCode).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2 命中：msg_id 已存在，幂等跳过（防回环）")
			return "", nil
		}
	}

	distinct := eventAssertsDistinctMessage(event.EventID)
	if s.hubRepo != nil && event.Content != "" && event.GroupCode != "" && (!distinct || direction == "inbound") {
		echoSince := time.Now().Add(-InboxOutboundEchoWindow)
		if !distinct {
			canonicalHash := ContentHashMsgID(event.GroupCode, event.ConversationID, event.Content)
			if existing, err := s.hubRepo.GetByContentHashInAccount(ctx, event.GroupCode, resolveAccountID(event), canonicalHash, event.ConversationID, echoSince); err == nil && existing != nil {
				logger.Ctx(ctx).Info().
					Str("module", "bridge").
					Str("canonical_hash", canonicalHash).
					Str("existing_msg_id", existing.MsgID).
					Str("existing_direction", existing.Direction).
					Str("conv_id", event.ConversationID).
					Str("channel", event.GroupCode).
					Str("sender_id", event.SenderID).
					Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：canonical contentHash 已存在，幂等跳过（防回环）")
				return "", nil
			}
		}
		if existing, err := s.hubRepo.GetByContentInAccount(ctx, event.GroupCode, resolveAccountID(event), event.Content, event.ConversationID, echoSince); err == nil && existing != nil {
			logger.Ctx(ctx).Info().
				Str("module", "bridge").
				Str("existing_msg_id", existing.MsgID).
				Str("existing_direction", existing.Direction).
				Str("conv_id", event.ConversationID).
				Str("channel", event.GroupCode).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：platform+content 已存在，幂等跳过（防回环）")
			return "", nil
		}

		if existing, err := s.hubRepo.GetByNormalizedContentInAccount(ctx, event.GroupCode, resolveAccountID(event), event.Content, event.ConversationID, echoSince); err == nil && existing != nil {
			logger.Ctx(ctx).Info().
				Str("module", "bridge").
				Str("existing_msg_id", existing.MsgID).
				Str("existing_direction", existing.Direction).
				Str("existing_conv_id", existing.ConversationID).
				Str("conv_id", event.ConversationID).
				Str("channel", event.GroupCode).
				Str("sender_id", event.SenderID).
				Msg("[Inbox] PersistBridgeHistory 钩子2.5 命中：normalized platform+content 已存在，幂等跳过（防回环）")
			return "", nil
		}
	}
	return s.persistHistoryMessageWithStatus(ctx, event, direction)
}

func (s *InboxIngressService) persistHistoryMessageWithStatus(ctx context.Context, event *model.MessageEvent, direction string) (string, error) {
	if s.hubRepo == nil {
		return "", nil
	}
	ctx = qualityReceiptTenantContext(ctx)
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	if accountID == "" {
		logger.Ctx(ctx).Warn().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Msg("[Inbox] 跳过历史落库：未提供 account_id（禁止回落 default）")
		return "", nil
	}
	if direction == "outbound" && s.isOutboundFragmentOfRecent(ctx, event, event.Content) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Int("runes", utf8.RuneCountInString(event.Content)).
			Msg("[Inbox] 丢弃出站碎片：与近期出站正文互为包含/重排关系")
		return "fragment_dropped", nil
	}
	hub := &model.MessageHub{
		MsgID:          firstNonEmpty(event.EventID, ContentHashMsgIDTyped(event.GroupCode, event.ConversationID, event.MsgType, event.MediaURL, event.Content)),
		GroupCode:      normalizeServiceGroupCode(event.GroupCode),
		AccountID:      accountID,
		InstallationID: event.InstallationID,
		TenantID:       tenant.WriteTenantID(ctx),
		Direction:      direction,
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
		for _, key := range []string{"analysis_eligible", "analysis_account_id", "bridge_lead_eligible", "turn_id", "answer_attempt"} {
			delete(hub.Extra, key)
		}
	}
	rawSourcePlatform := strings.ToLower(strings.TrimSpace(event.GroupCode))
	if rawSourcePlatform != "" && rawSourcePlatform != hub.GroupCode {
		if hub.Extra == nil {
			hub.Extra = model.JSONMap{}
		}
		if existingRaw, _ := hub.Extra["source_channel"].(string); strings.TrimSpace(existingRaw) == "" {
			hub.Extra["source_channel"] = rawSourcePlatform
		}
	}
	persisted, err := repository.NewMessageHubRepositoryWithInboundReceipts(s.hubRepo, s.buildQualityReceipts, true).CreateWithStatus(ctx, hub)
	if err != nil {
		if err := s.hubRepo.ResolveMessageCreateError(ctx, hub, err); err != nil {
			return "", err
		}
	}

	if s.inboxSvc != nil {

		if _, err := s.inboxSvc.UpsertFromHubMessage(ctx, hub); err != nil {
			logger.Warnf("[Inbox] 桥接历史消息同步统一收件箱失败(conv=%s): %v", event.ConversationID, err)
		}
	}
	if persisted {
		return hub.MsgID, nil
	}
	return "", nil
}

func qualityReceiptTenantContext(ctx context.Context) context.Context {
	if ctx == nil || tenant.IsMultiTenant() || tenant.IsSystemScope(ctx) {
		return ctx
	}
	if _, ok := tenant.FromContext(ctx); !ok {
		return tenant.ContextWithDefault(ctx)
	}
	return ctx
}

func leadAnalysisDiscoveryEligible(hub *model.MessageHub) bool {
	if hub == nil {
		return false
	}
	eligible, _ := hub.Extra["analysis_eligible"].(bool)
	return eligible
}
