package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	InboxHumanLockKey = "hivemtk:lock:human:"

	InboxAILockKey = "hivemtk:lock:ai_processing:"

	InboxPendingKey = "hivemtk:pending:"

	InboxLockTTL = 24 * time.Hour

	InboxAILockTTL = 15 * time.Second

	InboxPendingTTL = 5 * time.Minute

	IngestLockKey = "hivemtk:lock:ingest:"

	IngestLockTTL = 25 * time.Second

	InboxContentDedupTTL = 5 * time.Minute

	InboxSenderContentDedupKey = "hivemtk:dedup:sender-content:"

	InboxOutboundEchoWindow      = 7 * 24 * time.Hour
	InboxOutboundEchoWindowShort = 2 * time.Hour

	InboxReplyWindow = 5 * time.Minute

	InboxAnalysisWindow = 7 * 24 * time.Hour

	InboxBackfillFutureTolerance = 5 * time.Second

	InboxAIProcessingKey = "hivemtk:ai_processing:"

	InboxAIProcessingTTL = 2 * time.Minute

	RecheckDelayAfterRelease = 800 * time.Millisecond

	InboxRecheckBudgetKey = "hivemtk:recheck:budget:"

	InboxRecheckBudgetMax int64 = 1
)

type AITrigger interface {
	TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption)
}

type InboxIngressResult struct {
	Accepted      bool   `json:"accepted"`
	Duplicate     bool   `json:"duplicate,omitempty"`
	HumanLocked   bool   `json:"human_locked"`
	QueuedForAI   bool   `json:"queued_for_ai"`
	SessionID     string `json:"session_id"`
	Reason        string `json:"reason,omitempty"`
	RouteRuleID   uint   `json:"route_rule_id,omitempty"`
	InteractionID string `json:"interaction_id,omitempty"`
}

type InboxIngressService struct {
	hubRepo                *repository.MessageHubRepository
	buildQualityReceipts   repository.AgentQualityReceiptBuilder
	replyMessageBatches    repository.ReplyMessageBatchRepository
	feedbackRepo           *repository.FeedbackRecordRepository
	cache                  cache.Cache
	triggerCh              chan string
	aiTrigger              AITrigger
	inboxSvc               *InboxService
	leadMiningSvc          *Service
	autoReplySvc           *AutoReplyService
	replyAuthorization     ReplyAuthorizationService
	leadDiscoverySvc       *LeadDiscoveryService
	bridgeLeadProcessor    BridgeLeadProcessor
	outboundAuthorizer     BridgeCapabilityAuthorizer
	sharedBusinessForEvent func(context.Context, *model.MessageEvent) SharedBusinessInput

	bridgeFollow *BridgeFollowService

	pendingOutbound *repository.DelayedOutboundRepository

	replyRecovery AIReplyRecoveryRecorder

	auditRepo *repository.ChannelEventAuditRepository

	interactionRepo *repository.ChannelInteractionRepository

	routeEngine *ChannelRouteEngine

	contentDedupTTL time.Duration

	identitySource func(context.Context, *model.MessageEvent) (selfName, selfAvatar string)
}

func (s *InboxIngressService) contentDedupWindow() time.Duration {
	if s.contentDedupTTL > 0 {
		return s.contentDedupTTL
	}
	return inboxContentDedupTTL()
}

func (s *InboxIngressService) SetPendingOutboundProbe(repo *repository.DelayedOutboundRepository) {
	if s == nil {
		return
	}
	s.pendingOutbound = repo
}

func NewInboxIngressService(authorizers ...BridgeCapabilityAuthorizer) *InboxIngressService {
	var hubRepo *repository.MessageHubRepository
	var replyMessageBatches repository.ReplyMessageBatchRepository
	var feedbackRepo *repository.FeedbackRecordRepository
	var pendingOutbound *repository.DelayedOutboundRepository
	var auditRepo *repository.ChannelEventAuditRepository
	var interactionRepo *repository.ChannelInteractionRepository
	var routeEngine *ChannelRouteEngine
	if repository.DBReady() {
		hubRepo = repository.NewMessageHubRepository()
		replyMessageBatches = repository.NewReplyMessageBatchRepository()
		auditRepo = repository.NewChannelEventAuditRepositoryDefault()
		interactionRepo = repository.NewChannelInteractionRepositoryDefault()
		routeEngine = NewChannelRouteEngine(repository.NewChannelRouteRuleRepositoryDefault())
		feedbackRepo = repository.NewFeedbackRecordRepositoryDefault()
		pendingOutbound = repository.NewDelayedOutboundRepositoryDefault()
	}
	var authorizer BridgeCapabilityAuthorizer
	if len(authorizers) == 1 {
		authorizer = authorizers[0]
	}
	return &InboxIngressService{
		buildQualityReceipts: buildAgentQualityReceipts,
		outboundAuthorizer:   authorizer,
		hubRepo:              hubRepo,
		replyMessageBatches:  replyMessageBatches,
		auditRepo:            auditRepo,
		interactionRepo:      interactionRepo,
		routeEngine:          routeEngine,
		feedbackRepo:         feedbackRepo,
		pendingOutbound:      pendingOutbound,
		replyAuthorization:   NewReplyAuthorizationServiceDefault(),
		cache:                cache.GetGlobalCache(),
		triggerCh:            make(chan string, 1024),
	}
}

func (s *InboxIngressService) SetAITrigger(t AITrigger) {
	s.aiTrigger = t
}

func (s *InboxIngressService) SetInboxService(svc *InboxService) {
	s.inboxSvc = svc
}

func (s *InboxIngressService) SetLeadMining(svc *Service) {
	s.leadMiningSvc = svc
}

func (s *InboxIngressService) SetAutoReplyGate(svc *AutoReplyService) {
	if s != nil {
		s.autoReplySvc = svc
	}
}

func (s *InboxIngressService) SetLeadDiscoveryGate(svc *LeadDiscoveryService) {
	if s != nil {
		s.leadDiscoverySvc = svc
	}
}

func (s *InboxIngressService) SetSharedBusinessProvider(provider func(context.Context, *model.MessageEvent) SharedBusinessInput) {
	if s != nil {
		s.sharedBusinessForEvent = provider
	}
}

func (s *InboxIngressService) SetBridgeLeadProcessor(process BridgeLeadProcessor) {
	if s != nil {
		s.bridgeLeadProcessor = process
	}
}

func (s *InboxIngressService) BridgeLeadProcessor() BridgeLeadProcessor {
	if s == nil {
		return nil
	}
	return s.bridgeLeadProcessor
}

func (s *InboxIngressService) ProcessBridgeLead(ctx context.Context, hub *model.MessageHub) error {
	id, ok := tenant.FromContext(ctx)
	if s == nil || !ok || id == 0 || tenant.IsSystemScope(ctx) || hub == nil || hub.ID == 0 ||
		hub.TenantID != id || !hub.BridgeLeadEligible || hub.Direction != "inbound" ||
		hub.AccountID == "" || hub.AccountID == "default" ||
		hub.ConversationID == "" || hub.SenderID == "" || hub.MsgID == "" || hub.IsAIReply {
		return errors.New("bridge lead processing requires trusted persisted tenant and message scope")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.leadDiscoverySvc != nil {
		s.leadDiscoverySvc.Process(ctx, hub)
	} else if s.leadMiningSvc != nil {
		s.leadMiningSvc.Enqueue(hub)
	}
	EnqueueCustomerProfile(hub)
	return nil
}

func (s *InboxIngressService) SetBridgeFollowService(svc *BridgeFollowService) {
	if s == nil {
		return
	}
	s.bridgeFollow = svc
}

func inboundDirectionUnverified(event *model.MessageEvent) bool {
	if event == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(event.SenderType), "unknown") {
		return true
	}
	if event.Extra == nil {
		return false
	}
	v, ok := event.Extra["direction_observed"]
	if !ok {
		return false
	}
	s, _ := v.(string)
	return strings.EqualFold(strings.TrimSpace(s), "unknown")
}

func hubDirectionUnverified(hub *model.MessageHub) bool {
	if hub == nil || hub.Extra == nil {
		return false
	}
	if v, ok := hub.Extra["sender_type"].(string); ok && strings.EqualFold(strings.TrimSpace(v), "unknown") {
		return true
	}
	v, ok := hub.Extra["direction_observed"]
	if !ok {
		return false
	}
	s, _ := v.(string)
	return strings.EqualFold(strings.TrimSpace(s), "unknown")
}

func hubIsBridgeHistoryRow(hub *model.MessageHub) bool {
	if hub == nil || hub.Extra == nil {
		return false
	}
	if b, _ := hub.Extra["bridge"].(bool); !b {
		return false
	}
	_, live := hub.Extra["ingress_entry"]
	return !live
}

func followSignalOfEvent(event *model.MessageEvent) (marked bool, signal string) {
	if event == nil || event.Extra == nil {
		return false, ""
	}
	if v, ok := event.Extra["new_user_unfollowed"]; ok {
		switch t := v.(type) {
		case bool:
			marked = t
		case string:
			marked = t == "true" || t == "1"
		}
	}
	if sv, ok := event.Extra["new_user_signal"].(string); ok {
		signal = sv
	}
	if marked && signal == "" {
		signal = model.FollowSignalUnfollowedTab
	}
	return marked, signal
}

func (s *InboxIngressService) maybeRegisterNewUserUnfollowed(ctx context.Context, event *model.MessageEvent) {
	if s == nil || s.bridgeFollow == nil || event == nil {
		return
	}
	marked, signal := followSignalOfEvent(event)
	if !marked && s.hubRepo != nil && event.SenderType == "customer" && !event.IsGroup &&
		!inboundDirectionUnverified(event) && !eventTimeUntrusted(event) {
		now := time.Now()
		occurredAt := event.OccurredAt
		if occurredAt.IsZero() {
			occurredAt = event.Timestamp
		}
		if occurredAt.IsZero() || occurredAt.Before(now.Add(-10*time.Minute)) ||
			occurredAt.After(now.Add(InboxBackfillFutureTolerance)) {
			return
		}
		accountID := resolveAccountID(event)
		excludeMsgIDs := []string{event.EventID}
		excludeMsgIDs = append(excludeMsgIDs, event.BridgeHistoryPersistedIDs...)
		prior, err := s.hubRepo.CountPriorInboundExcluding(ctx, event.GroupCode, accountID, event.ConversationID, excludeMsgIDs)
		if err == nil && prior == 0 {
			marked, signal = true, model.FollowSignalNotMutual
		}
	}
	if !marked {
		return
	}
	if _, err := s.bridgeFollow.RegisterUnfollowedFirstTouch(ctx, event, signal); err != nil {
		logger.Ctx(ctx).Warn().
			Str("module", "bridge_follow").
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Err(err).
			Msg("[BridgeFollow] 首触事件登记失败（不影响消息链路）")
	}
	if !FollowUserEnabled(ctx) {
		return
	}
	allowed := FollowUserChannels(ctx)
	if !containsChannelName(allowed, event.GroupCode) {
		return
	}
	if !FollowSignalActionable(signal) {
		return
	}
	accountID := resolveAccountID(event)
	convID := event.ConversationID
	channel := event.GroupCode
	senderName := event.SenderName
	sourceEventID := event.EventID
	utils.SafeGo(ctx, "bridge_follow.trigger", func(_ context.Context) {
		triggerCtx := tenant.BackgroundWithTenant(ctx)
		if err := s.bridgeFollow.TriggerFollowUser(triggerCtx, channel, accountID, convID, senderName, signal, sourceEventID, "first_touch"); err != nil {
			logger.Ctx(triggerCtx).Warn().
				Str("module", "bridge_follow").
				Str("channel", channel).
				Str("conv_id", convID).
				Err(err).
				Msg("[BridgeFollow] 关注动作触发失败（留痕于日志，不影响消息链路）")
		}
		s.FlushConversationBacklog(triggerCtx, channel, accountID, convID)
	})
}

func (s *InboxIngressService) FlushConversationBacklog(ctx context.Context, channel, accountID, conversationID string) {
	if s == nil || channel == "" || accountID == "" || conversationID == "" {
		return
	}
	if !FollowFlushBacklogEnabled(ctx) {
		return
	}
	if s.pendingOutbound != nil {
		n, err := s.pendingOutbound.MarkDueByConversation(ctx, channel, accountID, conversationID, time.Now())
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("module", "bridge_follow").
				Str("channel", channel).Str("conv_id", conversationID).
				Msg("[BridgeFollow] 积压补发：延迟行到期标记失败（不影响主链路）")
		} else if n > 0 {
			logger.Ctx(ctx).Info().Int64("rows", n).Str("module", "bridge_follow").
				Str("channel", channel).Str("conv_id", conversationID).
				Msg("[BridgeFollow] 积压补发：延迟行已到期，进入常规认领")
		}
	}
	if s.hubRepo != nil {
		n, err := s.hubRepo.ReviveSendFailedByConversation(ctx, channel, accountID, conversationID)
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("module", "bridge_follow").
				Str("channel", channel).Str("conv_id", conversationID).
				Msg("[BridgeFollow] 积压补发：send_failed 行复活失败（不影响主链路）")
		} else if n > 0 {
			logger.Ctx(ctx).Info().Int64("rows", n).Str("module", "bridge_follow").
				Str("channel", channel).Str("conv_id", conversationID).
				Msg("[BridgeFollow] 积压补发：限额阻塞行已复活为 pending")
		}
	}
}

func eventTimeUntrusted(event *model.MessageEvent) bool {
	if event == nil || event.Extra == nil {
		return false
	}
	marked, _ := event.Extra["time_untrusted"].(bool)
	return marked
}

func containsChannelName(list []string, name string) bool {
	if len(list) == 0 || name == "" {
		return false
	}
	for _, c := range list {
		if c == name {
			return true
		}
	}
	return false
}

func (s *InboxIngressService) IsSessionHumanLocked(ctx context.Context, sessionID string, recentUserMsg ...string) (bool, error) {
	if s.cache == nil || sessionID == "" {
		return false, nil
	}
	key := tenant.RedisKey(ctx, InboxHumanLockKey+sessionID)
	v, err := s.cache.Get(ctx, key)
	switch {
	case err == nil:
		return v == "true", nil
	case errors.Is(err, redis.Nil), errors.Is(err, cache.ErrCacheMiss):
		return false, nil
	default:
		content := ""
		for _, c := range recentUserMsg {
			if c != "" {
				content = c
				break
			}
		}
		if content != "" && (MatchTransferKeywords(content) || MatchExplicitKeywords(content)) {
			logger.Errorf("[Inbox] Redis 读取失败且最近用户消息命中转人工关键词，保守判定为人工接管 session=%s err=%v", sessionID, err)
			return true, nil
		}
		logger.Errorf("[Inbox] Redis 读取失败且无转人工关键词命中，放行 AI 路由 session=%s err=%v", sessionID, err)
		return false, nil
	}
}

func (s *InboxIngressService) LockSessionForHuman(ctx context.Context, sessionID, reason string) error {
	if s.cache == nil || sessionID == "" {
		return errors.New("cache unavailable")
	}
	key := tenant.RedisKey(ctx, InboxHumanLockKey+sessionID)
	if err := s.cache.Set(ctx, key, "true", inboxHumanLockTTL()); err != nil {
		return err
	}
	if reason != "" {
		_ = s.cache.Set(ctx, tenant.RedisKey(ctx, InboxHumanLockKey+"reason:"+sessionID), reason, inboxHumanLockTTL())
	}
	logger.Infof("[Inbox] 会话 %s 已被人工接管: %s", sessionID, reason)
	return nil
}

func (s *InboxIngressService) UnlockSessionForHuman(ctx context.Context, sessionID string) error {
	if s.cache == nil || sessionID == "" {
		return nil
	}
	_ = s.cache.Delete(ctx, tenant.RedisKey(ctx, InboxHumanLockKey+sessionID))
	_ = s.cache.Delete(ctx, tenant.RedisKey(ctx, InboxHumanLockKey+"reason:"+sessionID))
	return nil
}

func (s *InboxIngressService) RenewSessionHumanLock(ctx context.Context, sessionID string, ttl time.Duration) error {
	if s.cache == nil || sessionID == "" {
		return errors.New("cache or sessionID unavailable")
	}
	if ttl <= 0 {
		ttl = inboxHumanLockTTL()
	}
	if err := s.cache.Set(ctx, tenant.RedisKey(ctx, InboxHumanLockKey+sessionID), "true", ttl); err != nil {
		return err
	}
	logger.Infof("[Inbox] session=%s 人工锁已续期 ttl=%s", sessionID, ttl)
	return nil
}

func (s *InboxIngressService) tryAcquireAILock(ctx context.Context, sessionID string) (bool, error) { //nolint:unused
	if s.cache == nil || sessionID == "" {
		return true, nil
	}
	key := InboxAILockKey + sessionID
	return s.cache.SetNX(ctx, key, "busy", InboxAILockTTL)
}

func (s *InboxIngressService) ReleaseAILock(ctx context.Context, sessionID string) {
	if s.cache == nil || sessionID == "" {
		return
	}
	_ = s.cache.Delete(ctx, InboxAILockKey+sessionID)
}

func (s *InboxIngressService) IsSessionAIBusy(ctx context.Context, sessionID string) (bool, error) {
	if s.cache == nil || sessionID == "" {
		return false, nil
	}
	v, err := s.cache.Get(ctx, InboxAILockKey+sessionID)
	if err != nil {
		return false, nil
	}
	return v == "busy", nil
}

func (s *InboxIngressService) AppendPendingMessage(ctx context.Context, sessionID string, content string) error {
	if s.cache == nil || sessionID == "" {
		return nil
	}
	return s.cache.LPush(ctx, aiDebounceScopedKey(ctx, InboxPendingKey, sessionID), content, inboxPendingTTL())
}

func (s *InboxIngressService) PopPendingMessages(ctx context.Context, sessionID string) ([]string, error) {
	if s.cache == nil || sessionID == "" {
		return nil, nil
	}
	key := aiDebounceScopedKey(ctx, InboxPendingKey, sessionID)

	items, err := s.cache.PopAll(ctx, key)
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *InboxIngressService) NormalizeEvent(ctx context.Context, event *model.MessageEvent) error {
	if event == nil {
		return errors.New("event is nil")
	}
	NormalizeInboundContract(event)
	if event.EventID == "" {
		event.Extra["event_id_untrusted"] = true
		event.EventID = uuid.NewString()
	}
	if channelHasGroupCapability(event.GroupCode, groupCapabilityMemberSessionLock) && !event.IsGroup {
		event.SessionID = inboxAISessionID(event.GroupCode, resolveAccountID(event), event.SenderID)
	} else if event.SessionID == "" {
		event.SessionID = event.GroupCode + ":" + event.SenderID
	}
	if event.GroupCode == "" {
		return fmt.Errorf("invalid channel (empty)")
	}
	if event.SenderID == "" {

		if event.SenderName != "" {
			event.SenderID = event.SenderName
		} else {
			event.SenderID = event.GroupCode + ":unknown"
		}
	}

	if event.ConversationID == "" {
		if event.SessionID != "" {
			event.ConversationID = event.SessionID
		} else {
			accountID := ""
			if event.Extra != nil {
				if v, ok := event.Extra["account_id"].(string); ok {
					accountID = v
				}
			}
			if accountID == "" {
				accountID = event.GroupCode + ":unknown"
			}
			event.ConversationID = event.GroupCode + ":" + accountID
		}
	}
	if !channelHasGroupCapability(event.GroupCode, groupCapabilityMemberMsgTypeAuthoritative) && (event.MsgType == "" || event.MsgType == model.MsgTypeText) {
		if normalized := PlaceholderMsgType(event.Content); normalized != "" {
			event.MsgType = normalized
			if event.Extra == nil {
				event.Extra = make(map[string]any)
			}
			event.Extra["placeholder_normalized"] = normalized
			event.Extra["source_placeholder"] = strings.TrimSpace(event.Content)
		}
	}
	if event.MsgType == "" {
		event.MsgType = model.MsgTypeText
	}
	if event.EventType == "" {
		event.EventType = model.EventTypeMessageReceived
	}
	if event.Timestamp.IsZero() {
		if event.OccurredAt.IsZero() {
			event.Extra["time_untrusted"] = true
		}
		event.Timestamp = time.Now()
	}
	return nil
}

type channelOwnedAITriggerKey struct{}

func WithChannelOwnedAITrigger(ctx context.Context) context.Context {
	return context.WithValue(ctx, channelOwnedAITriggerKey{}, true)
}

func channelOwnsAITrigger(ctx context.Context) bool {
	v, _ := ctx.Value(channelOwnedAITriggerKey{}).(bool)
	return v
}

func (s *InboxIngressService) HandleIngressMessage(ctx context.Context, event *model.MessageEvent) (*InboxIngressResult, error) {
	result := &InboxIngressResult{
		SessionID: event.SessionID,
	}
	s.applyServerDirection(ctx, event)
	if err := s.NormalizeEvent(ctx, event); err != nil {
		return result, err
	}
	result.SessionID = event.SessionID

	if decision := s.resolveRoute(ctx, event, result); decision != nil {
		if decision.Target == model.ChannelRouteTargetDiscard {
			s.recordRouteDiscard(ctx, event, decision)
			result.Accepted = false
			result.QueuedForAI = false
			result.Reason = fmt.Sprintf("discarded by route rule %d", decision.RuleID)
			s.recordAITriggerDecision(ctx, event, "skipped", "route_discard")
			return result, nil
		}
	}

	if event.EventType != model.EventTypeMessageReceived && model.IsKnownEventType(event.EventType) {
		return s.handlePlatformEvent(ctx, event, result)
	}

	isSystemMsg := event.SenderType == "system"

	if isPlaceholderOnlyMessage(event) {
		result.Accepted = true
		result.QueuedForAI = false
		result.Reason = "non-text placeholder; skipped before persistence"
		s.recordAITriggerDecision(ctx, event, "skipped", "placeholder_message")
		return result, nil
	}

	if s.hubRepo != nil {
		existing, err := s.findIngressEvent(ctx, event, event.EventID)
		if err != nil {
			return result, fmt.Errorf("查询入站消息身份失败: %w", err)
		}
		if existing != nil {
			s.registerReplyMessage(ctx, event, int64(existing.ID))
			result.Accepted = true
			result.Duplicate = true
			result.QueuedForAI = false

			incomingDir := "inbound"
			if event.SenderType == "self" || event.SenderType == "agent" {
				incomingDir = "outbound"
			}
			if existing.Direction != incomingDir && existing.Direction != "" {
				logger.Ctx(ctx).Warn().
					Str("event_id", event.EventID).
					Str("conv_id", event.ConversationID).
					Str("db_direction", existing.Direction).
					Str("incoming_direction", incomingDir).
					Msg("[Inbox] 钩子2：msg_id 已存在且方向冲突，以 DB 方向为准（幂等跳过）")
				result.Reason = "msg_id exists with different direction; DB direction preserved"
			} else {
				result.Reason = "msg_id already exists in DB; idempotent skip"
			}
			logger.Ctx(ctx).Info().
				Str("channel", event.GroupCode).
				Str("conv_id", event.ConversationID).
				Str("event_id", event.EventID).
				Msg("[Inbox] 钩子2：msg_id 已存在，幂等跳过")
			s.recordAITriggerDecision(ctx, event, "skipped", "duplicate_msg_id")
			return result, nil
		}
	}

	humanLocked, _ := s.IsSessionHumanLocked(ctx, event.SessionID, event.Content)
	if humanLocked {
		result.HumanLocked = true
		result.Accepted = true
		result.Reason = "session is human-locked; bypass AI routing"
		s.recordAITriggerDecision(ctx, event, "skipped", "human_locked")
		if err := s.persistMessage(ctx, event); err != nil {
			return result, fmt.Errorf("持久化消息失败: %w", err)
		}
		s.maybeRegisterNewUserUnfollowed(ctx, event)
		return result, nil
	}

	decision, derr := s.interceptInbound(ctx, event)
	if derr != nil {
		logger.Ctx(ctx).Warn().Err(derr).Str("event_id", event.EventID).Msg("[Inbox] interceptInbound 出错，放行（不阻断业务）")
		decision = nil
	}
	if decision != nil && decision.Blocked {
		result.Accepted = true
		result.QueuedForAI = false
		result.Reason = fmt.Sprintf("intercepted by middleware: %s (self_echo=%v dup=%v)", decision.Reason, decision.IsSelfEcho, decision.IsDup)
		s.recordAITriggerDecision(ctx, event, "skipped", "middleware_intercepted")
		logger.Ctx(ctx).Info().
			Str("event_id", event.EventID).
			Bool("self_echo", decision.IsSelfEcho).
			Bool("dup", decision.IsDup).
			Str("reason", decision.Reason).
			Msg("[Inbox] 中间件拦截：消息被去重/回环拦截，不穿透业务层")
		if !decision.IsSelfEcho {
			if err := s.persistMessage(ctx, event); err != nil {
				return result, fmt.Errorf("持久化消息失败: %w", err)
			}
			s.registerReplyMessage(ctx, event, 0)
			s.maybeRegisterNewUserUnfollowed(ctx, event)
		}
		return result, nil
	}

	if err := s.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
		s.releaseInboundDedup(ctx, decision)
		if errors.Is(err, errInboundFragmentDropped) {
			result.Accepted = false
			result.Reason = "outbound fragment dropped"
			s.recordAITriggerDecision(ctx, event, "skipped", "outbound_fragment")
			return result, nil
		}
		return result, fmt.Errorf("持久化消息失败: %w", err)
	}
	if channelHasGroupCapability(event.GroupCode, groupCapabilityWeComApplicationEligible) && !weComApplicationReplyEligible(event) {
		result.Accepted = true
		result.Reason = "wecom_member_text_required"
		s.recordAITriggerDecision(ctx, event, "skipped", result.Reason)
		return result, nil
	}
	s.registerReplyMessage(ctx, event, 0)
	result.Accepted = true

	s.maybeRegisterNewUserUnfollowed(ctx, event)

	if isSystemMsg {
		result.QueuedForAI = false
		result.Reason = "sender_type=system; persisted only (系统消息不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "system_message")
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 系统消息：仅落库不触发 AI")
		return result, nil
	}

	if channelOwnsAITrigger(ctx) {
		result.QueuedForAI = false
		result.Reason = "AI 由渠道 webhook dispatch 按门控触发；中台仅落库，避免同一消息双路径重复回复"
		s.recordAITriggerDecision(ctx, event, "skipped", "channel_owned_trigger")
		s.markAIProcessing(ctx, event.ConversationID, inboxScopeForEvent(event))
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 渠道自管 AI 触发：仅落库不重复触发")
		return result, nil
	}

	if isNonTextMessage(event) {
		result.QueuedForAI = false
		result.Reason = "non-text message; persisted only (非文本不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "non_text_message")
		return result, nil
	}
	if inboundDirectionUnverified(event) {
		result.QueuedForAI = false
		result.Reason = "sender direction unverified; persisted only (方向不可信不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "direction_unverified")
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 方向不可信：仅落库不触发 AI")
		return result, nil
	}

	if s.hubRepo != nil {
		unreplied, withinWindow, err := s.hubRepo.HasUnrepliedCustomerMessage(ctx, event.ConversationID, InboxReplyWindow, inboxScopeForEvent(event))
		if err != nil {

			logger.Ctx(ctx).Warn().Err(err).
				Str("conv_id", event.ConversationID).
				Msg("[Inbox] 钩子3：查询最后一条消息方向失败，fail-open 放行本次 AI 触发")
		} else if !unreplied {
			result.QueuedForAI = false
			result.Reason = "last message is outbound (平台自己发的); not triggering AI"
			s.recordAITriggerDecision(ctx, event, "skipped", "last_message_outbound")
			logger.Ctx(ctx).Info().
				Str("channel", event.GroupCode).
				Str("conv_id", event.ConversationID).
				Str("event_id", event.EventID).
				Msg("[Inbox] 钩子3：最后一条是平台自己发的，不触发 AI")
			return result, nil
		} else if !withinWindow {
			result.QueuedForAI = false
			result.Reason = "last inbound outside 5min window; not triggering AI (历史消息)"
			s.recordAITriggerDecision(ctx, event, "skipped", "outside_reply_window")
			logger.Ctx(ctx).Info().
				Str("channel", event.GroupCode).
				Str("conv_id", event.ConversationID).
				Str("event_id", event.EventID).
				Msg("[Inbox] 钩子3：最后一条 inbound 超过 5 分钟，历史消息不触发 AI")
			return result, nil
		}
	}

	s.triggerAIWithDebounce(ctx, event)
	result.QueuedForAI = true
	result.Reason = "trigger AI customer service"
	return result, nil
}

func (s *InboxIngressService) recordAITriggerDecision(ctx context.Context, event *model.MessageEvent, outcome, reason string, policySource ...string) {
	if s == nil || event == nil {
		return
	}
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	now := time.Now()
	status := tracing.StatusOk
	abnormal := ""
	switch outcome {
	case "skipped":
		status = tracing.StatusSkipped
		abnormal = reason
	case "failed":
		status = tracing.StatusAbnormal
		abnormal = reason
	}
	traceID := tracing.NodeTraceID(event.ConversationID, "")
	turnID := tracing.BusinessTurnID(tenant.WriteTenantID(ctx), normalizeServiceGroupCode(event.GroupCode), accountID, event.ConversationID, event.EventID)
	output := map[string]any{"outcome": outcome, "reason": reason}
	if len(policySource) > 0 && policySource[0] != "" {
		output["policy_source"] = policySource[0]
	}
	_ = tracing.RecordNodeContext(ctx, tracing.NodeSpan{
		TraceID: traceID, TurnID: turnID, ConversationID: event.ConversationID,
		AccountID: accountID, GroupCode: event.GroupCode,
		Node: tracing.NodeAITriggerDecision, NodeOrder: tracing.NodeOrder(tracing.NodeAITriggerDecision),
		Direction: "inbound", MsgID: event.EventID,
		Input:  map[string]any{"event_id": event.EventID, "session_id": event.SessionID},
		Output: output,
		Status: status, Abnormal: abnormal, StartedAt: &now, CompletedAt: &now, DurationMeasured: true,
	})
}

type aiTriggerOutcome int

const (
	aiTriggerNotStarted aiTriggerOutcome = iota
	aiTriggerStarted
	aiTriggerThresholdPending
	aiTriggerBatchBusy
	aiTriggerClaimFailed
	aiTriggerPolicyDenied
)

func (s *InboxIngressService) triggerAIForEvent(ctx context.Context, event *model.MessageEvent) aiTriggerOutcome {
	return s.triggerAIWithAttempt(ctx, event, event.EventID)
}

func (s *InboxIngressService) triggerAIWithAttempt(ctx context.Context, event *model.MessageEvent, attemptID string) aiTriggerOutcome {
	outcome := s.attemptAITrigger(ctx, event, attemptID)
	if outcome != aiTriggerClaimFailed {
		return outcome
	}
	s.scheduleAIReplyRecovery(tenant.BackgroundWithTenant(ctx), &model.AIReplyRecovery{
		GroupCode:      event.GroupCode,
		AccountID:      strings.TrimSpace(resolveAccountID(event)),
		ConversationID: event.ConversationID,
		OriginKey:      event.EventID,
		Reason:         aiReplyRecoveryReasonClaimFailed,
	}, aiReplyRecoveryRetryBase)
	return aiTriggerNotStarted
}

func (s *InboxIngressService) attemptAITrigger(ctx context.Context, event *model.MessageEvent, attemptID string) aiTriggerOutcome {
	if channelHasGroupCapability(event.GroupCode, groupCapabilityWeComApplicationEligible) {
		if !weComApplicationReplyEligible(event) {
			return aiTriggerPolicyDenied
		}
		if locked, _ := s.IsSessionHumanLocked(ctx, inboxAISessionID(event.GroupCode, resolveAccountID(event), event.SenderID), event.Content); locked {
			return aiTriggerNotStarted
		}
	}
	if decision := ResolveChannelAutoReplyPolicy(event); !decision.Allowed {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("event_id", event.EventID).
			Str("reason", decision.Reason).
			Str("policy_source", decision.Source).
			Msg("[Inbox] channel policy disabled AI auto-reply")
		s.recordAITriggerDecision(ctx, event, "skipped", decision.Reason, decision.Source)
		return aiTriggerPolicyDenied
	}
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
			Msg("[Inbox] 缺 account_id：跳过自动回复触发（禁止回落 default）")
		s.recordAITriggerDecision(ctx, event, "skipped", "missing_account_id")
		return aiTriggerNotStarted
	}
	if s.autoReplySvc != nil && !s.autoReplySvc.Enabled(ctx, event.GroupCode, accountID, messagePolicyScope(event.GroupCode, accountID, event.IsGroup, event.Extra)) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("account_id", accountID).
			Str("conv_id", event.ConversationID).
			Msg("[Inbox] auto reply module disabled for channel account — skip AI trigger")
		s.recordAITriggerDecision(ctx, event, "skipped", "auto_reply_disabled")
		return aiTriggerPolicyDenied
	}
	accountGroupOptIn := s.autoReplySvc != nil &&
		s.autoReplySvc.Enabled(ctx, event.GroupCode, accountID, messagePolicyScope(event.GroupCode, accountID, true, event.Extra))
	if !gatewayGroupAIAllowed(event.GroupCode, event.IsGroup, event.Extra, accountGroupOptIn) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("conv_id", event.ConversationID).
			Str("group_id", event.GroupID).
			Msg("[Inbox] gateway group message without mention/opt-in — skip AI trigger")
		s.recordAITriggerDecision(ctx, event, "skipped", "gateway_group_requires_mention")
		return aiTriggerNotStarted
	}
	var replyDecision *ReplyAuthorizationDecision
	if s.replyAuthorization != nil {
		scope := messagePolicyScope(event.GroupCode, accountID, event.IsGroup, event.Extra)
		scope.ConversationID, scope.SenderID = event.ConversationID, event.SenderID
		decision, authErr := s.replyAuthorization.AuthorizeGroupScope(
			ctx,
			scope,
			event.GroupID,
			event.Content,
		)
		if authErr != nil || decision == nil || decision.Enforced && !decision.Allowed {
			reason := "group_not_authorized"
			if decision != nil && decision.Reason != "" {
				reason = decision.Reason
			}
			logger.Ctx(ctx).Info().
				Str("channel", event.GroupCode).
				Str("account_id", accountID).
				Str("group_id", event.GroupID).
				Str("reason", reason).
				Msg("[Inbox] reply authorization denied — skip AI trigger")
			s.recordAITriggerDecision(ctx, event, "skipped", reason)
			return aiTriggerPolicyDenied
		}
		replyDecision = decision
		if event.Extra == nil {
			event.Extra = model.JSONMap{}
		}
		writeReplyAuthorizationMetadata(event.Extra, decision)
	}
	if s.autoReplySvc != nil && (event.ConversationID != "" || (event.IsGroup && event.GroupID != "")) {
		sharedHub := &model.MessageHub{GroupCode: event.GroupCode, AccountID: accountID, ConversationID: event.ConversationID, IsGroup: event.IsGroup, GroupID: event.GroupID, Extra: event.Extra}
		if account, err := (&Service{}).historyScope(ctx, sharedHub); err == nil && account.accountID > 0 {
			scope := ConversationContextScope{GroupCode: event.GroupCode, IsGroup: event.IsGroup, GroupID: event.GroupID}
			if notes := s.autoReplySvc.ReferLeadNotes(ctx, account.accountID, event.ConversationID, scope); len(notes) > 0 {
				logger.Infof("[auto-reply] 交叉引用线索发现备注 account=%d conv=%s notes=%v", account.accountID, event.ConversationID, redactSharedNotesForLog(notes))
			}
			if err := s.autoReplySvc.RecordNote(ctx, account.accountID, event.ConversationID, "自动回复链路已介入", scope); err != nil {
				logger.Warnf("[auto-reply] 写交叉引用备注失败 account=%d conv=%s: %v", account.accountID, event.ConversationID, err)
			}
		} else {
			logger.Warnf("[auto-reply] 跳过未自证账号的共享上下文 account=%s: %v", accountID, err)
		}
	}
	if s.aiTrigger == nil {
		logger.Ctx(ctx).Error().
			Str("channel", event.GroupCode).
			Str("account_id", accountID).
			Str("session_id", event.SessionID).
			Msg("[Inbox] aiTrigger 未配置 — 桥接入站消息不会创建 customer_sessions / 不会生成 AI 回复。请检查 router.Setup() 中 bridgeIngressSvc.SetAITrigger(webhookSvc) 是否在 bridge WS 注册前调用。")
		s.recordAITriggerDecision(ctx, event, "skipped", "ai_trigger_unconfigured")
		return aiTriggerNotStarted
	}
	replyBatch, err := s.claimReplyMessageBatch(ctx, event)
	if errors.Is(err, repository.ErrReplyMessageBatchBusy) {
		s.recordAITriggerDecision(ctx, event, "skipped", aiReplyRecoveryReasonBatchBusy)
		return aiTriggerBatchBusy
	}
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[Inbox] 回复批次认领失败，停止本次生成")
		s.recordAITriggerDecision(ctx, event, "failed", aiReplyRecoveryReasonClaimFailed)
		return aiTriggerClaimFailed
	}
	if s.replyMessageBatches != nil && replyBatch == nil {
		s.recordAITriggerDecision(ctx, event, "skipped", "reply_message_threshold_not_reached")
		return aiTriggerThresholdPending
	}
	if replyBatch != nil {
		ctx = context.WithValue(ctx, replyMessageBatchClaimContextKey{}, replyBatch)
	}
	opts := make([]TriggerInboundOption, 0, 9)
	if event.SenderName != "" {
		opts = append(opts, WithSenderName(event.SenderName))
	}
	if event.IsGroup {
		opts = append(opts, WithGroup(event.GroupID, groupNameOf(event)))
	}
	if replyDecision != nil {
		opts = append(opts, WithReplyAuthorization(replyDecision))
	}
	originalAt := event.Timestamp
	if !event.OccurredAt.IsZero() {
		originalAt = event.OccurredAt
	}
	opts = append(opts,
		WithConversationID(event.ConversationID),
		WithMessageID(event.EventID),
		WithDirection("inbound"),
		WithBusLLMSessionID(event.BusLLMSessionID),
		WithOriginalSentAt(originalAt),
		WithNaturalOrder(event.ClientSeq, event.ConversationKey, event.ReplyToEventID, event.ReplyToSeq),
	)
	if event.Extra != nil {
		if member, ok := event.Extra["wecom_member_id"].(string); ok && normalizeServiceGroupCode(event.GroupCode) == channelgroup.CodeWeCom {
			opts = append(opts, WithWeComMemberID(member))
		}
		if v, ok := event.Extra["account_namespace"].(string); ok && v != "" {
			opts = append(opts, WithAccountNamespace(v))
		}
		if v, ok := event.Extra["session_webhook"].(string); ok && v != "" {
			var exp int64
			switch t := event.Extra["session_webhook_expired_at"].(type) {
			case int64:
				exp = t
			case float64:
				exp = int64(t)
			}
			opts = append(opts, WithSessionWebhook(v, exp))
		}
		if v, ok := event.Extra["channel_msg_id"].(string); ok && v != "" {
			opts = append(opts, WithChannelMsgID(v))
		}
		if v, ok := event.Extra["platform_msg_id"].(string); ok && v != "" {
			opts = append(opts, WithPlatformMsgID(v))
		}
		if v, ok := event.Extra["correlation_id"].(string); ok && v != "" {
			opts = append(opts, WithCorrelationID(v))
		}
	}
	started := aiTriggerNotStarted
	func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Ctx(ctx).Error().
					Interface("panic", r).
					Str("channel", event.GroupCode).
					Str("account_id", accountID).
					Str("conv_id", event.ConversationID).
					Str("event_id", event.EventID).
					Str("sender", event.SenderID).
					Msg("[Inbox] aiTrigger.TriggerInboundAI panic recovered — AI 链路已断开，请查 root cause")
			}
		}()
		aiContent := AppendMediaContextToContent(event.Content, event.MsgType, event.MediaURL)
		if s.sharedBusinessForEvent != nil {
			if shared := s.sharedBusinessForEvent(ctx, event); !shared.empty() {
				noteCount := len(shared.Notes) + len(shared.Tags)
				if strings.TrimSpace(shared.Summary) != "" {
					noteCount++
				}
				logger.Ctx(ctx).Debug().
					Str("channel", event.GroupCode).
					Str("conv_id", event.ConversationID).
					Int("shared_business_count", noteCount).
					Str("shared_business_digest", fmt.Sprintf("%x", sha256.Sum256([]byte(shared.PromptBlock())))[:12]).
					Msg("[Inbox] 共享业务信息仅作结构化事实出口，不进入用户当前消息")
			}
		}
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("account_id", accountID).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Str("sender", event.SenderID).
			Int("content_len", len(aiContent)).
			Msg("[Inbox] aiTrigger.TriggerInboundAI start")

		proceed, processingLockClaimed := s.markAIProcessingWithOwnership(ctx, event.ConversationID, inboxScopeForEvent(event))
		if !proceed {
			if replyBatch != nil {
				if err := replyBatch.release(context.WithoutCancel(ctx)); err != nil {
					logger.Ctx(ctx).Warn().Err(err).Msg("release reply batch after AI processing lock")
				}
			}
			s.recordAITriggerDecision(ctx, event, "skipped", "ai_processing_locked")
			return
		}
		if processingLockClaimed {
			opts = append(opts, withProcessingLockClaimed())
		}
		triggerChannel := event.GroupCode
		if source, ok := event.Extra["source_channel"].(string); ok && strings.TrimSpace(source) != "" {
			triggerChannel = strings.ToLower(strings.TrimSpace(source))
		}
		s.aiTrigger.TriggerInboundAI(ctx, triggerChannel, accountID, event.ConversationID, event.SenderID, aiContent, attemptID, opts...)
		s.recordAITriggerDecision(ctx, event, "queued", "ok")
		started = aiTriggerStarted
	}()
	return started
}

func inboxScopeForEvent(event *model.MessageEvent) repository.MessageHubConversationScope {
	return inboxScopeForChannelAccount(event.GroupCode, resolveAccountID(event))
}

func inboxScopeForChannelAccount(channel, accountID string) repository.MessageHubConversationScope {
	return repository.MessageHubConversationScope{GroupCode: normalizeServiceGroupCode(channel), AccountID: strings.TrimSpace(accountID)}
}

func inboxConversationKey(ctx context.Context, prefix, conversationID string, scopes ...repository.MessageHubConversationScope) string {
	if len(scopes) == 0 {
		return tenant.RedisKey(ctx, prefix+conversationID)
	}
	scope := scopes[0]
	scope.GroupCode = normalizeServiceGroupCode(scope.GroupCode)
	identity := fmt.Sprintf("%d:%d:%s%d:%s%s", tenant.WriteTenantID(ctx), len(scope.GroupCode), scope.GroupCode, len(scope.AccountID), scope.AccountID, conversationID)
	return tenant.RedisKey(ctx, fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(identity))))
}

func InboxAIProcessingKeyForConversation(ctx context.Context, conversationID string, scope repository.MessageHubConversationScope) string {
	return inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
}

func (s *InboxIngressService) markAIProcessing(ctx context.Context, conversationID string, scopes ...repository.MessageHubConversationScope) bool {
	proceed, _ := s.markAIProcessingWithOwnership(ctx, conversationID, scopes...)
	return proceed
}

func (s *InboxIngressService) markAIProcessingWithOwnership(ctx context.Context, conversationID string, scopes ...repository.MessageHubConversationScope) (proceed, claimed bool) {
	if len(scopes) > 0 && (scopes[0].GroupCode == "" || scopes[0].AccountID == "") {
		return false, false
	}
	if s.cache == nil || conversationID == "" {
		return true, false
	}
	aiKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scopes...)
	acquired, lerr := s.cache.SetNX(ctx, aiKey, "1", aiProcessingTTL())
	if lerr != nil {
		logger.Ctx(ctx).Warn().Err(lerr).
			Str("conv_id", conversationID).
			Msg("[Inbox] 设置 AI 处理中标记失败（放行本次触发，但可能重复触发）")
		return true, false
	}
	if !acquired {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Msg("[Inbox] AI 已在进行中（分布式排他命中），跳过本次触发避免重复回复")
	}
	return acquired, acquired
}

func (s *InboxIngressService) ReleaseAIProcessingFlag(ctx context.Context, conversationID string, scopes ...repository.MessageHubConversationScope) {
	if s == nil || s.cache == nil || conversationID == "" {
		return
	}
	aiKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scopes...)
	if err := s.cache.Delete(ctx, aiKey); err != nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("conv_id", conversationID).
			Msg("[Inbox] 释放 AI 处理中标记失败")
	}
}

func (s *InboxIngressService) withIngestLock(ctx context.Context, conversationID string, fn func() error, scopes ...repository.MessageHubConversationScope) (bool, error) {
	if s.cache == nil || conversationID == "" {
		return true, fn()
	}
	key := inboxConversationKey(ctx, IngestLockKey, conversationID, scopes...)
	token := uuid.NewString()
	const retries = 4
	for i := 0; i < retries; i++ {
		ok, err := s.cache.SetNX(ctx, key, token, ingestLockTTL())
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).
				Str("conv_id", conversationID).
				Msg("[Ingest] 锁后端异常，退化为直接执行（DB 唯一约束兜底去重）")
			return true, fn()
		}
		if ok {
			defer func() { _, _ = s.cache.ReleaseLock(ctx, key, token) }()
			if ferr := fn(); ferr != nil {
				return true, ferr
			}
			return true, nil
		}
		time.Sleep(40 * time.Millisecond)
	}
	logger.Ctx(ctx).Warn().
		Str("conv_id", conversationID).
		Msg("[Ingest] 入库锁被占用（重试耗尽），拒绝确认未落库事件")
	return false, fmt.Errorf("ingestion lock retries exhausted for conversation %s", conversationID)
}

func (s *InboxIngressService) RecheckUnrepliedAndTrigger(ctx context.Context, conversationID, sessionID string, scopes ...repository.MessageHubConversationScope) {
	if s == nil || conversationID == "" {
		return
	}

	select {
	case <-time.After(RecheckDelayAfterRelease):
	case <-ctx.Done():
		return
	}

	if sessionID != "" {
		if humanLocked, _ := s.IsSessionHumanLocked(ctx, sessionID); humanLocked {
			logger.Ctx(ctx).Info().
				Str("conv_id", conversationID).
				Str("session_id", sessionID).
				Msg("[Inbox][Recheck] 会话已被人工接管，跳过补触发")
			return
		}
	}

	if s.hubRepo == nil {
		return
	}

	var last *model.MessageHub
	var err error
	if len(scopes) > 0 {
		last, err = s.hubRepo.GetLastInboundInScope(ctx, scopes[0].GroupCode, scopes[0].AccountID, conversationID)
	} else {
		last, err = s.hubRepo.GetLastInboundByConversation(ctx, conversationID)
	}
	if err != nil || last == nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("conv_id", conversationID).
			Msg("[Inbox][Recheck] 获取最后一条客户消息失败，跳过补触发")
		return
	}
	if allowed, guardError := s.hubRepo.GuardReplyRecheckHistorySource(ctx, last, time.Now()); guardError != nil || !allowed {
		if guardError != nil {
			logger.Ctx(ctx).Warn().Err(guardError).
				Str("conv_id", conversationID).
				Msg("[Inbox][Recheck] 历史来源边界检查未通过，停止补触发")
		}
		return
	}

	if s.pendingOutbound != nil {
		var pending bool
		var perr error
		if len(scopes) > 0 {
			pending, perr = s.pendingOutbound.HasPendingInConversation(ctx, scopes[0].GroupCode, scopes[0].AccountID, conversationID)
		} else {
			pending, perr = s.pendingOutbound.HasPendingByConversation(ctx, conversationID)
		}
		if perr != nil {
			logger.Ctx(ctx).Warn().Err(perr).
				Str("conv_id", conversationID).
				Msg("[Inbox][Recheck] 查询待投回复失败，按无排队继续")
		} else if pending {
			logger.Ctx(ctx).Info().
				Str("conv_id", conversationID).
				Msg("[Inbox][Recheck] 该回复已在延迟出站队列等待投递，跳过补触发避免双投")
			return
		}
	}

	unreplied, withinWindow, err := s.hubRepo.HasUnrepliedCustomerMessage(ctx, conversationID, InboxReplyWindow, scopes...)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("conv_id", conversationID).
			Msg("[Inbox][Recheck] 查询未回复消息失败，跳过补触发")
		return
	}
	if !unreplied {

		return
	}
	if !withinWindow {

		return
	}

	if s.cache != nil {
		aiKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scopes...)
		if exists, _ := s.cache.Exists(ctx, aiKey); exists {
			logger.Ctx(ctx).Info().
				Str("conv_id", conversationID).
				Msg("[Inbox][Recheck] 新一轮 AI 已在处理中，跳过补触发")
			return
		}
	}

	if hubDirectionUnverified(last) {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Str("msg_id", last.MsgID).
			Msg("[Inbox][Recheck] 最后一条入站方向不可信，跳过补触发")
		return
	}
	if hubIsBridgeHistoryRow(last) {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Str("msg_id", last.MsgID).
			Msg("[Inbox][Recheck] 最后一条入站是扩展历史行（只落库不触发 AI），跳过补触发")
		return
	}

	if channelHasGroupCapability(last.GroupCode, groupCapabilityMemberSessionLock) {
		sessionID = inboxAISessionID(last.GroupCode, last.AccountID, last.SenderID)
		if locked, _ := s.IsSessionHumanLocked(ctx, sessionID, last.Content); locked {
			return
		}
	}
	if last.GroupCode == string(ChannelTelegram) && last.IsGroup &&
		!tgVerifiedSpeechWorthReply(last.MsgType, last.Content) {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Str("msg_type", last.MsgType).Uint("hub_id", last.ID).
			Msg("[Inbox][Recheck] TG 群待补触发的正文未过内容闸（非文本/不像问话），跳过")
		return
	}

	if s.cache != nil && last.ID != 0 {
		budgetKey := inboxConversationKey(ctx, InboxRecheckBudgetKey, conversationID, repository.MessageHubConversationScope{GroupCode: last.GroupCode, AccountID: last.AccountID}) + ":" + strconv.FormatUint(uint64(last.ID), 10)
		n, berr := s.cache.Incr(ctx, budgetKey, InboxReplyWindow)
		if berr != nil {
			logger.Ctx(ctx).Warn().Err(berr).
				Str("conv_id", conversationID).
				Msg("[Inbox][Recheck] 补触发预算计数失败，放行本次（可能重复触发）")
		} else if n > InboxRecheckBudgetMax {
			logger.Ctx(ctx).Info().Int64("attempt", n).
				Str("conv_id", conversationID).Uint("hub_id", last.ID).
				Msg("[Inbox][Recheck] 该消息补触发预算已用尽——发送失败≠未回复，禁止反复重新生成 AI，跳过")
			return
		}
	}

	extra := model.JSONMap{"account_id": last.AccountID, "account_namespace": last.Extra["account_namespace"]}
	copyRecoveryPolicyMetadata(extra, last.Extra)
	copyWeComApplicationIdentity(extra, last)
	ev := &model.MessageEvent{
		EventID:        last.MsgID,
		GroupCode:      last.GroupCode,
		ConversationID: conversationID,
		SessionID:      sessionID,
		SenderID:       last.SenderID,
		SenderName:     last.SenderName,
		Content:        last.Content,
		MsgType:        last.MsgType,
		MediaURL:       last.MediaURL,
		IsGroup:        last.IsGroup,
		GroupID:        last.GroupID,
		Timestamp:      last.SentAt,
		Extra:          extra,
	}
	copySageXSourceMarkers(extra, last.Extra)
	logger.Ctx(ctx).Info().
		Str("conv_id", conversationID).
		Str("event_id", ev.EventID).
		Str("sender", last.SenderID).
		Msg("[Inbox][Recheck] 检测到 AI 推理期间遗漏的未回复客户消息，补触发 AI")
	s.triggerAIWithAttempt(ctx, ev, uuid.NewString())
}

type InboxIngressBatchResult struct {
	PerEvent    []*InboxIngressResult `json:"per_event"`
	TriggeredAI bool                  `json:"triggered_ai"`
	Reason      string                `json:"reason,omitempty"`
}

func (s *InboxIngressService) HandleIngressBatch(ctx context.Context, events []*model.MessageEvent) (*InboxIngressBatchResult, error) {
	batchResult := &InboxIngressBatchResult{
		PerEvent: make([]*InboxIngressResult, len(events)),
	}
	if len(events) == 0 {
		return batchResult, nil
	}

	type indexedEvent struct {
		idx   int
		event *model.MessageEvent
	}
	groups := make(map[string][]indexedEvent)
	for i, ev := range events {

		if ev != nil {
			_ = s.NormalizeEvent(ctx, ev)
			identity := inboxConversationKey(ctx, "", ev.ConversationID, inboxScopeForEvent(ev))
			groups[identity] = append(groups[identity], indexedEvent{idx: i, event: ev})
		}
	}

	for _, groupEvents := range groups {
		convID := groupEvents[0].event.ConversationID
		var newInboundContents []string
		var firstInboundEvent *model.MessageEvent
		for _, ie := range groupEvents {
			ev := ie.event

			r, err := s.handleIngressSingleForBatch(ctx, ev)
			batchResult.PerEvent[ie.idx] = r
			if err != nil {
				r.Reason = fmt.Sprintf("batch handle error: %v", err)
				continue
			}

			if r.Accepted && r.QueuedForAI && ev.SenderType != "self" && ev.SenderType != "agent" && ev.SenderType != "system" {
				newInboundContents = append(newInboundContents, ev.Content)
				if firstInboundEvent == nil {
					firstInboundEvent = ev
				}
			}
		}

		if len(newInboundContents) == 0 || firstInboundEvent == nil {
			s.recordAITriggerDecision(ctx, groupEvents[0].event, "skipped", "no_new_inbound")
			continue
		}

		humanLocked, _ := s.IsSessionHumanLocked(ctx, firstInboundEvent.SessionID, firstInboundEvent.Content)
		if humanLocked {
			s.recordAITriggerDecision(ctx, firstInboundEvent, "skipped", "batch_human_locked")
			continue
		}

		if s.cache != nil {
			aiKey := inboxConversationKey(ctx, InboxAIProcessingKey, convID, inboxScopeForEvent(firstInboundEvent))
			if exists, _ := s.cache.Exists(ctx, aiKey); exists {
				s.recordAITriggerDecision(ctx, firstInboundEvent, "skipped", "batch_ai_processing_locked")
				logger.Ctx(ctx).Info().
					Str("conv_id", convID).
					Msg("[Inbox][Batch] AI 处理中（标记存在），跳过本次触发避免重复回复")
				continue
			}
		}

		mergedEvent := *firstInboundEvent
		attemptID := mergedEvent.EventID
		if len(newInboundContents) > 1 {
			mergedEvent.Content = strings.Join(newInboundContents, "\n")
			attemptID = uuid.NewString()
			logger.Ctx(ctx).Info().
				Str("channel", mergedEvent.GroupCode).
				Str("conv_id", convID).
				Int("merged_count", len(newInboundContents)).
				Int("merged_content_len", len(mergedEvent.Content)).
				Msg("[Inbox][Batch] 合并多条 inbound 消息触发一次 AI")
		}
		if s.triggerAIWithAttempt(ctx, &mergedEvent, attemptID) == aiTriggerStarted {
			batchResult.TriggeredAI = true
			batchResult.Reason = fmt.Sprintf("batch: %d messages merged, 1 AI trigger", len(newInboundContents))
		}
	}
	return batchResult, nil
}

func (s *InboxIngressService) handleIngressSingleForBatch(ctx context.Context, event *model.MessageEvent) (*InboxIngressResult, error) {
	result := &InboxIngressResult{
		SessionID: event.SessionID,
	}

	isSystemMsg := event.SenderType == "system"

	if s.hubRepo != nil {

		if event.EventID != "" {
			if existing, err := s.findIngressEvent(ctx, event, event.EventID); err != nil {
				return result, fmt.Errorf("查询入站消息身份失败: %w", err)
			} else if existing != nil {
				result.Accepted = true
				result.Duplicate = true
				result.QueuedForAI = false
				result.Reason = "msg_id already exists in DB; idempotent skip"
				return result, nil
			}
			if base := stripOccurrenceSuffix(event.EventID); base != event.EventID {
				if existing, err := s.findIngressEvent(ctx, event, base); err != nil {
					return result, fmt.Errorf("查询出站回声身份失败: %w", err)
				} else if existing != nil {
					result.Accepted = true
					result.QueuedForAI = false
					result.Reason = "msg_id base hash already exists in DB (outbound echo with #N suffix); idempotent skip"
					s.recordAITriggerDecision(ctx, event, "skipped", "outbound_echo_msg_id")
					return result, nil
				}
			}
		}

		if ch, ok := event.Extra["content_hash"].(string); ok && ch != "" {
			if existing, err := s.findIngressEvent(ctx, event, ch); err != nil {
				return result, fmt.Errorf("查询出站回声身份失败: %w", err)
			} else if existing != nil {
				result.Accepted = true
				result.QueuedForAI = false
				result.Reason = "content_hash already exists in DB (platform outbound echo); idempotent skip"
				s.recordAITriggerDecision(ctx, event, "skipped", "outbound_echo_content_hash")
				return result, nil
			}
		}
	}

	humanLocked, _ := s.IsSessionHumanLocked(ctx, event.SessionID, event.Content)
	if humanLocked {
		result.HumanLocked = true
		result.Accepted = true
		result.Reason = "session is human-locked; bypass AI routing"
		s.recordAITriggerDecision(ctx, event, "skipped", "human_locked")
		if err := s.persistMessage(ctx, event); err != nil {
			return result, fmt.Errorf("持久化消息失败: %w", err)
		}
		s.registerReplyMessage(ctx, event, 0)
		s.maybeRegisterNewUserUnfollowed(ctx, event)
		return result, nil
	}

	decision, derr := s.interceptInbound(ctx, event)
	if derr != nil {
		logger.Ctx(ctx).Warn().Err(derr).Str("event_id", event.EventID).Msg("[Inbox] interceptInbound 出错，放行（不阻断业务）")
		decision = nil
	}
	if decision != nil && decision.Blocked {
		result.Accepted = true
		result.QueuedForAI = false
		result.Reason = fmt.Sprintf("intercepted by middleware: %s (self_echo=%v dup=%v)", decision.Reason, decision.IsSelfEcho, decision.IsDup)
		s.recordAITriggerDecision(ctx, event, "skipped", "middleware_intercepted")
		logger.Ctx(ctx).Info().
			Str("event_id", event.EventID).
			Bool("self_echo", decision.IsSelfEcho).
			Bool("dup", decision.IsDup).
			Str("reason", decision.Reason).
			Msg("[Inbox] 中间件拦截（批次）：消息被去重/回环拦截，不穿透业务层")
		if !decision.IsSelfEcho {
			if err := s.persistMessage(ctx, event); err != nil {
				return result, fmt.Errorf("持久化消息失败: %w", err)
			}
			s.maybeRegisterNewUserUnfollowed(ctx, event)
		}
		return result, nil
	}

	if err := s.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
		s.releaseInboundDedup(ctx, decision)
		return result, fmt.Errorf("持久化消息失败: %w", err)
	}
	result.Accepted = true

	s.maybeRegisterNewUserUnfollowed(ctx, event)

	if channelHasGroupCapability(event.GroupCode, groupCapabilityWeComApplicationEligible) && !weComApplicationReplyEligible(event) {
		result.QueuedForAI = false
		result.Reason = "wecom_member_text_required"
		s.recordAITriggerDecision(ctx, event, "skipped", result.Reason)
		return result, nil
	}
	if isSystemMsg {
		result.QueuedForAI = false
		result.Reason = "sender_type=system; persisted only"
		s.recordAITriggerDecision(ctx, event, "skipped", "system_message")
		return result, nil
	}
	if event.SenderType == "self" || event.SenderType == "agent" {
		result.QueuedForAI = false
		result.Reason = "sender_type=self/agent; persisted only (平台自己发的不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "sender_self_or_agent")
		return result, nil
	}
	if isNonTextMessage(event) {
		result.QueuedForAI = false
		result.Reason = "non-text message; persisted only (非文本不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "non_text_message")
		return result, nil
	}
	if inboundDirectionUnverified(event) {
		result.QueuedForAI = false
		result.Reason = "sender direction unverified; persisted only (方向不可信不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "direction_unverified")
		return result, nil
	}
	s.registerReplyMessage(ctx, event, 0)

	result.QueuedForAI = true
	result.Reason = "batched; will be merged and triggered at batch end"
	return result, nil
}
