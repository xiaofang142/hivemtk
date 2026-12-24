package service

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	aiDebounceGatePrefix  = "hivemtk:ai:debounce:"
	aiDebounceMaxSeconds  = 30
	aiDebounceMaxMessages = 20
)

// aiDebounceScopedKey 把已确认租户纳入合并键。session_id 只在租户内唯一；
// 多租户共用 Redis 时只用 sessionID 会让 A 租户的爆发窗吞掉 B 租户的同名
// 会话消息，合并内容与追踪副本串租户（2026-11-29 全量 service 实测）。
func aiDebounceScopedKey(ctx context.Context, prefix, sessionID string) string {
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 {
		return prefix + strconv.FormatUint(uint64(tid), 10) + ":" + sessionID
	}
	return prefix + sessionID
}

func aiDebounceSeconds(ctx context.Context, event *model.MessageEvent) int {
	// 参数中心优先（2026-11-14 参数化并默认启用 12s：客户连发消息合并一批应答，
	// 防逐条轰炸——机制本就存在于本文件，此前仅 env 可开、生产恒 0 形同虚设）。
	def := BridgeAIDebounceSeconds(ctx)
	if v := os.Getenv("AI_DEBOUNCE_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			def = n
		}
	}
	if event != nil && event.Extra != nil {
		if v, ok := event.Extra["ai_debounce_seconds"]; ok {
			switch t := v.(type) {
			case int:
				if t >= 0 {
					return min(t, aiDebounceMaxSeconds)
				}
			case int64:
				if t >= 0 {
					return min(int(t), aiDebounceMaxSeconds)
				}
			case float64:
				if t >= 0 {
					return min(int(t), aiDebounceMaxSeconds)
				}
			}
		}
	}
	if def < 0 {
		return 0
	}
	return min(def, aiDebounceMaxSeconds)
}

func (s *InboxIngressService) triggerAIWithDebounce(ctx context.Context, event *model.MessageEvent) {
	if s == nil || event == nil || ctx == nil || ctx.Err() != nil || tenant.IsSystemScope(ctx) {
		return
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		logger.Ctx(ctx).Warn().Msg("AI debounce requires a confirmed tenant")
		return
	}
	parent := tracing.CarrierFromContext(ctx)
	if parent != nil && parent.TenantID != 0 && parent.TenantID != tenantID {
		logger.Ctx(ctx).Warn().Msg("AI debounce carrier tenant does not match request")
		return
	}
	tenantCtx := tenant.OnlyTenant(ctx, tenantID)
	boundTenantID, _ := tenant.FromContext(ctx)
	if version, ok := edition.FromContext(ctx); ok && boundTenantID == tenantID {
		tenantCtx = edition.WithContext(tenantCtx, version)
	}
	ctx = tenantCtx
	if parent != nil {
		carrier := parent.Child()
		carrier.TenantID = tenantID
		ctx = tracing.WithCarrier(ctx, carrier)
	}
	seconds := aiDebounceSeconds(ctx, event)
	content := strings.TrimSpace(event.Content)

	if seconds <= 0 || s.cache == nil || content == "" ||
		MatchTransferKeywords(content) || MatchExplicitKeywords(content) {
		s.triggerAIForEvent(ctx, event)
		return
	}
	sessionID := event.SessionID
	if sessionID == "" {
		s.triggerAIForEvent(ctx, event)
		return
	}
	sessionID = inboxConversationKey(ctx, "", event.ConversationID, inboxScopeForEvent(event))

	if gap := s.inboundCreationGap(ctx, event); gap >= time.Duration(seconds)*time.Second {
		logger.Ctx(ctx).Info().
			Str("session_id", sessionID).
			Str("conv_id", event.ConversationID).
			Str("since_prev", gap.String()).
			Msg("[Inbox][Debounce] 会话静默后首条消息，跳过合并窗立即触发（首响提速）")
		s.triggerAIForEvent(ctx, event)
		return
	}

	// 带序号的消息用结构化载荷入队：合并窗关闭时按 client_seq 排序，
	// 而不是只按 LPush 的到达顺序反转，避免补报/重试打乱回复顺序。
	if event.ClientSeq > 0 {
		if err := s.appendPendingOrderedMessage(ctx, sessionID, event.ClientSeq, event.EventID, content); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("session_id", sessionID).Msg("[Inbox][Debounce] append ordered pending failed, fallback to immediate trigger")
			s.triggerAIForEvent(ctx, event)
			return
		}
	} else if err := s.AppendPendingMessage(ctx, sessionID, content); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("session_id", sessionID).Msg("[Inbox][Debounce] append pending failed, fallback to immediate trigger")
		s.triggerAIForEvent(ctx, event)
		return
	}

	gate := aiDebounceScopedKey(ctx, aiDebounceGatePrefix, sessionID)
	gateToken := uuid.NewString()
	ok, err := s.cache.SetNX(ctx, gate, gateToken, time.Duration(seconds)*time.Second+time.Second)
	if err != nil {

		logger.Ctx(ctx).Warn().Err(err).Str("session_id", sessionID).Msg("[Inbox][Debounce] gate backend error, fallback to immediate trigger")

		s.drainOnePending(ctx, sessionID)
		s.triggerAIForEvent(ctx, event)
		return
	}
	if !ok {
		logger.Ctx(ctx).Info().
			Str("session_id", sessionID).
			Str("conv_id", event.ConversationID).
			Int("debounce_seconds", seconds).
			Msg("[Inbox][Debounce] window active, message coalesced (waiting for window close)")
		return
	}

	s.scheduleAIReplyRecovery(tenant.BackgroundWithTenant(ctx), &model.AIReplyRecovery{
		GroupCode:      event.GroupCode,
		AccountID:      resolveAccountID(event),
		ConversationID: event.ConversationID,
		OriginKey:      sessionID,
		Reason:         aiReplyRecoveryReasonDebounceWindow,
	}, time.Duration(seconds+2)*time.Second)

	latestContent := content
	ordered := event.ClientSeq > 0
	mergedEvent := *event

	if event.Extra != nil {
		extraCopy := make(map[string]any, len(event.Extra)+1)
		for k, v := range event.Extra {
			extraCopy[k] = v
		}
		mergedEvent.Extra = extraCopy
	}
	callbackCtx := context.WithoutCancel(tenantCtx)
	if carrier := tracing.CarrierFromContext(ctx); carrier != nil {
		callbackCtx = tracing.WithCarrier(callbackCtx, carrier.Child())
	}
	time.AfterFunc(time.Duration(seconds)*time.Second, func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Ctx(callbackCtx).Warn().Interface("panic", recovered).Msg("[Inbox][Debounce] delayed AI trigger recovered")
			}
		}()

		bctx := callbackCtx
		var pending []string
		var perr error
		if ordered {
			var orderedPending []pendingOrderedMessage
			orderedPending, perr = s.popPendingOrderedMessages(bctx, sessionID)
			if perr == nil && len(orderedPending) > 0 {
				lastSeq := orderedPending[0].Seq
				lastEventID := orderedPending[0].EventID
				for _, p := range orderedPending {
					if p.Seq > lastSeq || (p.Seq == lastSeq && p.EventID > lastEventID) {
						lastSeq = p.Seq
						lastEventID = p.EventID
					}
				}
				mergedEvent.ClientSeq = lastSeq
				mergedEvent.ReplyToSeq = lastSeq
				if lastEventID != "" {
					mergedEvent.ReplyToEventID = lastEventID
				} else if mergedEvent.ReplyToEventID == "" {
					mergedEvent.ReplyToEventID = event.EventID
				}
				if mergedEvent.Extra == nil {
					mergedEvent.Extra = map[string]any{}
				}
				mergedEvent.Extra["ai_debounce_last_seq"] = lastSeq
				pending = make([]string, 0, len(orderedPending))
				for _, p := range orderedPending {
					pending = append(pending, p.Content)
				}
			}
		} else {
			pending, perr = s.PopPendingMessages(bctx, sessionID)
		}

		_, _ = s.cache.ReleaseLock(bctx, gate, gateToken)
		if perr != nil {
			logger.Ctx(bctx).Warn().Err(perr).Str("session_id", sessionID).Msg("[Inbox][Debounce] pop pending failed, trigger with latest only")
			pending = []string{latestContent}
		}
		if len(pending) == 0 {
			pending = []string{latestContent}
		}

		if ordered {
			// 结构化序号已按 (seq,content) 升序排好；只保留最新 N 条，不能再反转，
			// 否则送给模型的内容顺序会与回复锚定的自然顺序相反。
			if len(pending) > aiDebounceMaxMessages {
				pending = pending[len(pending)-aiDebounceMaxMessages:]
			}
		} else {
			pending = coalescePending(pending)
		}

		mergedEvent.Content = strings.Join(pending, "\n")
		if mergedEvent.Extra == nil {
			mergedEvent.Extra = map[string]any{}
		}
		mergedEvent.Extra["ai_debounce_merged"] = len(pending)

		logger.Ctx(bctx).Info().
			Str("session_id", sessionID).
			Str("conv_id", mergedEvent.ConversationID).
			Int("merged_count", len(pending)).
			Int("content_len", len(mergedEvent.Content)).
			Msg("[Inbox][Debounce] window closed, triggering AI with merged messages")

		s.triggerAIForEvent(bctx, &mergedEvent)
	})
}

func (s *InboxIngressService) inboundCreationGap(ctx context.Context, event *model.MessageEvent) time.Duration {
	if s.hubRepo == nil || event.EventID == "" {
		return 0
	}
	current, err := s.findIngressEvent(ctx, event, event.EventID)
	if err != nil || current == nil || current.Direction != "inbound" || current.CreatedAt.IsZero() {
		return 0
	}
	previousAt, err := s.hubRepo.PrevInboundCreatedAt(ctx, current.GroupCode, current.AccountID, current.ConversationID, current.CreatedAt)
	if err != nil || previousAt.IsZero() {
		return 0
	}
	return current.CreatedAt.Sub(previousAt)
}

func (s *InboxIngressService) drainOnePending(ctx context.Context, sessionID string) {
	if s.cache == nil || sessionID == "" {
		return
	}
	if _, err := s.cache.LPop(ctx, aiDebounceScopedKey(ctx, InboxPendingKey, sessionID)); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("session_id", sessionID).Msg("[Inbox][Debounce] drain pending failed (TTL will reclaim)")
	}
}

// pendingOrderedMessage 把客户端自然序号随内容一起暂存，避免合并窗只按
// LPush 到达顺序反转（补报时会把旧消息排到新消息之后）。
type pendingOrderedMessage struct {
	Seq     int64  `json:"s"`
	EventID string `json:"e"`
	Content string `json:"c"`
}

func (s *InboxIngressService) appendPendingOrderedMessage(ctx context.Context, sessionID string, seq int64, eventID, content string) error {
	if s.cache == nil || sessionID == "" {
		return nil
	}
	encoded, err := json.Marshal(pendingOrderedMessage{Seq: seq, EventID: eventID, Content: content})
	if err != nil {
		return err
	}
	return s.cache.LPush(ctx, aiDebounceScopedKey(ctx, InboxPendingKey, sessionID), string(encoded), inboxPendingTTL())
}

// popPendingOrderedMessages 返回按 (Seq, 内容) 升序排列的缓冲消息；
// 非结构化旧载荷（滚动升级期）以 Seq=0 兼容，排在最前。
func (s *InboxIngressService) popPendingOrderedMessages(ctx context.Context, sessionID string) ([]pendingOrderedMessage, error) {
	if s.cache == nil || sessionID == "" {
		return nil, nil
	}
	items, err := s.cache.PopAll(ctx, aiDebounceScopedKey(ctx, InboxPendingKey, sessionID))
	if err != nil {
		return nil, err
	}
	out := make([]pendingOrderedMessage, 0, len(items))
	for _, item := range items {
		var p pendingOrderedMessage
		if err := json.Unmarshal([]byte(item), &p); err != nil || p.Content == "" {
			out = append(out, pendingOrderedMessage{Content: item})
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return out[i].Content < out[j].Content
	})
	return out, nil
}

func coalescePending(pending []string) []string {
	if len(pending) > aiDebounceMaxMessages {
		pending = pending[:aiDebounceMaxMessages]
	}
	for i, j := 0, len(pending)-1; i < j; i, j = i+1, j-1 {
		pending[i], pending[j] = pending[j], pending[i]
	}
	return pending
}
