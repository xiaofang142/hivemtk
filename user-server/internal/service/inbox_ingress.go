package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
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

	// InboxLockTTL 人工接管锁的兜底 TTL（可被参数中心覆盖，见 lock_idempotency_params.go）。
	//
	// 跨进程/重启语义（CS-04 显式声明）：锁是**带 TTL 的缓存键**（Redis/进程内存），
	// 不是库行——进程重启不销毁它，重启后该会话依旧人工持有，AI 在 TTL 内不会抢答，
	// 这是有意为之（接管是坐席的明确意图，重启不该替坐席放手）。锁随两条路径消失：
	// ① 坐席显式释放/再回复完成（unlockHumanSession）② TTL 到期自然蒸发（兜底 24h，
	// 防坐席离职/进程故障后永久哑火）。到期后 AI 恢复托管，会话行 handler_type 仍是
	// human——库态与锁态可能短暂不一致，入站判锁（IsSessionHumanLocked）与发送前
	// 复核（webhook_ai.go）都只认缓存键，这是既有口径：库态给工作台看，锁态管 AI 放行。
	InboxLockTTL = 24 * time.Hour

	InboxAILockTTL = 15 * time.Second

	InboxPendingTTL = 5 * time.Minute

	IngestLockKey = "hivemtk:lock:ingest:"

	IngestLockTTL = 25 * time.Second

	InboxContentDedupTTL = 5 * time.Minute

	InboxSenderContentDedupKey = "hivemtk:dedup:sender-content:"

	// InboxOutboundEchoWindow 出站回声的回看窗口：一条出站消息 only 在这个窗口内才有
	// 「平台把它回显回来 / DOM 抖动重报」的可能，超出之后同内容命中就不再是回声，而是客户
	// 把同一句话又说了一遍——此时按内容吞掉＝「说了没回」。入口与 hub 两层共用这一个界。
	//（rescan 每 10-30 分钟）会把数天前投递的出站气泡变形重采为假入站
	//（第五形态 5033/5034：FAQ 原文逐字收录），2h 窗罩不住。非桥接渠道
	//（官网浮标/API 直连，消息为真实 HTTP 发送、无 DOM 重采）维持 2h 旧契约
	//（web_embed 客户重复发同一段话=真实提问，50h 后也应回应）。
	// 使用点：inbox_ingress_ingest.go 的 echo 检查按 event.Channel 分层取窗。
	InboxOutboundEchoWindow      = 7 * 24 * time.Hour
	InboxOutboundEchoWindowShort = 2 * time.Hour

	InboxReplyWindow = 5 * time.Minute

	InboxBackfillFutureTolerance = 5 * time.Second

	InboxAIProcessingKey = "hivemtk:ai_processing:"

	InboxAIProcessingTTL = 2 * time.Minute

	RecheckDelayAfterRelease = 800 * time.Millisecond

	// InboxRecheckBudgetKey 补触发预算键（按最后一条入站消息 ID 计数）。
	// 背景：出站发送以 retryable 错误失败时 message_hub 不落任何出站痕迹，
	// sendOutbound 尾部又会无条件 release+recheck，导致 recheck 把「投递失败」
	// 误判为「从未回复」，以全新 uuid event 反复重触发 AI（2026-09 实测单条消息 11 次 LLM 调用）。
	// 语义：recheck 只负责补「AI 推理期间遗漏的新消息」，同一条消息至多补触发 Max 次；
	// 投递重试不是它的职责。
	InboxRecheckBudgetKey = "hivemtk:recheck:budget:"

	InboxRecheckBudgetMax int64 = 1
)

type AITrigger interface {
	TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption)
}

type InboxIngressResult struct {
	Accepted    bool   `json:"accepted"`
	Duplicate   bool   `json:"duplicate,omitempty"`
	HumanLocked bool   `json:"human_locked"`
	QueuedForAI bool   `json:"queued_for_ai"`
	SessionID   string `json:"session_id"`
	Reason      string `json:"reason,omitempty"`
	// RouteRuleID 命中的路由规则（specs/024 D3）；0 表示未命中、走默认行为。
	RouteRuleID uint `json:"route_rule_id,omitempty"`
	// InteractionID 交互回调命中的平台交互 id（specs/024 D8）。
	InteractionID string `json:"interaction_id,omitempty"`
}

type InboxIngressService struct {
	hubRepo       *repository.MessageHubRepository
	feedbackRepo  *repository.FeedbackRecordRepository
	cache         cache.Cache
	triggerCh     chan string
	aiTrigger     AITrigger
	inboxSvc      *InboxService
	leadMiningSvc *Service
	// US3 解耦闸门（T048/T049）：为 nil 时（未装配/单测）保持既有行为。
	autoReplySvc        *AutoReplyService
	leadDiscoverySvc    *LeadDiscoveryService
	bridgeLeadProcessor BridgeLeadProcessor
	outboundAuthorizer  BridgeCapabilityAuthorizer
	// sharedBusinessForEvent LEAD-04：按事件所属账号/会话读取对方共享业务信息。
	// 由 SetSharedBusinessProvider 注入；nil 时保持既有行为（单测/未装配）。
	sharedBusinessForEvent func(context.Context, *model.MessageEvent) SharedBusinessInput

	// bridgeFollow 新用户（非关注好友）事件登记与自动关注策略（M-6）。
	// 为 nil 时（未装配/单测）识别信号不打扰任何既有路径，行为与接入前一致。
	bridgeFollow *BridgeFollowService

	// pendingOutbound 延迟出站队列探针：查「该会话是否还有一条排队待投的回复」。
	// 为 nil 时（未接库/单测）视为无排队，行为与接入前一致。
	pendingOutbound *repository.DelayedOutboundRepository

	// 但必须有证据落库——总线是 best-effort（队列满即丢），不能当证据。
	auditRepo *repository.ChannelEventAuditRepository

	// interactionRepo 交互上下文（specs/024 D8）：卡片点击 ↔ 答复状态。
	interactionRepo *repository.ChannelInteractionRepository

	// routeEngine 入站事件路由（specs/024 T304）。nil = 未装配（单测/无 DB），行为与今天一致。
	routeEngine *ChannelRouteEngine

	// contentDedupTTL 是入口那把「渠道+发送者+内容」窗口键的存活时间，零值取 InboxContentDedupTTL。
	// 做成字段而非常量，只为了让"窗口真的有界"这一句能被断言：常量下那条腿要睡满 5 分钟。
	contentDedupTTL time.Duration
}

// contentDedupWindow 返回内容窗口的实际存活时间（未显式注入时用包级默认值）。
func (s *InboxIngressService) contentDedupWindow() time.Duration {
	if s.contentDedupTTL > 0 {
		return s.contentDedupTTL
	}
	return inboxContentDedupTTL()
}

// SetPendingOutboundProbe 注入延迟出站队列仓储，让 recheck 在「回复已排队待投」时让位。
func (s *InboxIngressService) SetPendingOutboundProbe(repo *repository.DelayedOutboundRepository) {
	if s == nil {
		return
	}
	s.pendingOutbound = repo
}

func NewInboxIngressService(authorizers ...BridgeCapabilityAuthorizer) *InboxIngressService {
	// 与原 WithDB 语义一致：全局无 DB 时 repo 留 nil，落库路径 no-op（单测密封验证依赖此行为）。
	// AV-04c 批次6：句柄判断收回 repository.DBReady() 探针，仓储走包内捕获全局句柄
	// 的 Default/无参构造——连接与原「取一次句柄传三个构造」完全一致。
	var hubRepo *repository.MessageHubRepository
	var feedbackRepo *repository.FeedbackRecordRepository
	var pendingOutbound *repository.DelayedOutboundRepository
	var auditRepo *repository.ChannelEventAuditRepository
	var interactionRepo *repository.ChannelInteractionRepository
	var routeEngine *ChannelRouteEngine
	if repository.DBReady() {
		hubRepo = repository.NewMessageHubRepository()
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
		outboundAuthorizer: authorizer,
		hubRepo:            hubRepo,
		auditRepo:          auditRepo,
		interactionRepo:    interactionRepo,
		routeEngine:        routeEngine,
		feedbackRepo:       feedbackRepo,
		pendingOutbound:    pendingOutbound,
		cache:              cache.GetGlobalCache(),
		triggerCh:          make(chan string, 1024),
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

// SetAutoReplyGate 注入自动回复独立启停闸门（T048）。nil 等价于不设闸门（保持既有行为）。
func (s *InboxIngressService) SetAutoReplyGate(svc *AutoReplyService) {
	if s != nil {
		s.autoReplySvc = svc
	}
}

// SetLeadDiscoveryGate 注入线索发现独立启停闸门（T049）。nil 时回落到 legacy Enqueue。
func (s *InboxIngressService) SetLeadDiscoveryGate(svc *LeadDiscoveryService) {
	if s != nil {
		s.leadDiscoverySvc = svc
	}
}

// SetSharedBusinessProvider 注入 LEAD-04 共享业务信息提供方（通常为线索侧读共享上下文）。
// 提供方须自行按授权/长度预算过滤；nil 表示不注入（单测/未装配保持既有行为）。
func (s *InboxIngressService) SetSharedBusinessProvider(provider func(context.Context, *model.MessageEvent) SharedBusinessInput) {
	if s != nil {
		s.sharedBusinessForEvent = provider
	}
}

// SetBridgeLeadProcessor 仅装配后台执行依赖，不在入站请求里调用。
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

// ProcessBridgeLead 统一发掘出口的后台处理器（P0-c）：只接受已持久化、服务端
// 确认资格的入站引用，经 LeadDiscoveryService → Service.Enqueue 进入主引擎。
// 取代原先 douyin_lead_miner.go 中写线索库的 ProcessBridgeLead 双轨实现。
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
	return nil
}

// SetBridgeFollowService 注入新用户（非关注好友）登记与自动关注策略（M-6）。
func (s *InboxIngressService) SetBridgeFollowService(svc *BridgeFollowService) {
	if s == nil {
		return
	}
	s.bridgeFollow = svc
}

// inboundDirectionUnverified 判断桥接入站的方向是否不可信：扩展明确上报
// direction_observed=unknown，或 sender_type 归一后仍是 unknown。这类消息可能是
// 平台自己发出的气泡（历史回放/回显）被误判为客户消息，落库后进入 AI 上下文会
// 触发自我回复循环，因此只允许查询与人工查看，绝不自动触发 AI。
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

// hubDirectionUnverified 是 inboundDirectionUnverified 的已落库版本：recheck 只看
// 库里的最后一条入站，必须同样认 extra.direction_observed / sender_type 标记。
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

// hubIsBridgeHistoryRow 判断已落库行是否来自扩展帧的 history 数组（channelgw.HistoryToEvent）。
// 实时帧（ToEvent）同时带 bridge=true 与 ingress_entry=gateway；history 行只有 bridge=true。
// history 只落库不触发 AI，recheck 也不能把它回锅成待回复消息：扩展重扫时会把旧气泡以
// `#n` 重新上报，落库时间是扫描时间，看起来像刚到的客户消息。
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

// followSignalOfEvent 从事件 Extra 提取 M-6 关注信号（未标记返回空串）。
// 键经 channelgw 显式白名单（IngestExtraAllowKeys）透传，键名与扩展端 follow-signal.js 一致。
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

// maybeRegisterNewUserUnfollowed M-6 钩子：识别信号登记 + 策略触发自动关注。
//
// 调用点：HandleIngressMessage / handleIngressSingleForBatch 两路 persistMessage
// 成功之后（含 system 消息——信号主要由系统文案承载，system 归类与「不触发 AI」
// 现状不变，本钩子只登记/触发，不影响消息流向）。
//
// 硬性边界：
//   - 未装配 bridgeFollow / 未标记 → no-op；
//   - 登记/触发任何一步失败只留日志（fail-open），绝不影响入库结果与 AI 触发；
//   - 关注动作经 utils.SafeGo 异步旁路（panic-safe），默认开关关时连 goroutine 都不起。
func (s *InboxIngressService) maybeRegisterNewUserUnfollowed(ctx context.Context, event *model.MessageEvent) {
	if s == nil || s.bridgeFollow == nil || event == nil {
		return
	}
	marked, signal := followSignalOfEvent(event)
	// 陌生人私信不一定带平台「非好友」系统文案。首次入站（同会话此前无入站）
	// 且发生在近 10 分钟内，视为陌生人首触，按 not_mutual 处理以便回关。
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
		for _, item := range event.History {
			excludeMsgIDs = append(excludeMsgIDs, item.EventID)
		}
		prior, err := s.hubRepo.CountPriorInboundExcluding(ctx, event.Channel, accountID, event.ConversationID, excludeMsgIDs)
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
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Err(err).
			Msg("[BridgeFollow] 首触事件登记失败（不影响消息链路）")
	}
	// 策略预检（默认关）：开关关 / 渠道不在清单 / 信号不可动作（互关已建立）→ 不触发。
	if !FollowUserEnabled(ctx) {
		return
	}
	allowed := FollowUserChannels(ctx)
	if !containsChannelName(allowed, event.Channel) {
		return
	}
	if !FollowSignalActionable(signal) {
		return
	}
	accountID := resolveAccountID(event)
	convID := event.ConversationID
	channel := event.Channel
	senderName := event.SenderName
	sourceEventID := event.EventID
	// 异步旁路（panic-safe）：DeliverBridgeOutboundMedia 落库 + SSE 推送都在这里做，
	// 不阻塞 ingest 主链路。ctx 派生保留租户、丢请求取消（动作行必须落库成功）。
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
		// 关注成立（动作行已入队或幂等命中）→ 限额解除，补发该会话积压待发。
		// 幂等：重复关注事件只会把已到期行再标一次，无副作用。
		s.FlushConversationBacklog(triggerCtx, channel, accountID, convID)
	})
}

// 对方关注我们后补发积压待发」）：客户关注我们后平台限额解除，该会话两类积压立即
// 可投——① reach_delayed_outbound quiet_hours/send_retry 行到期（send_at=now，常规
// 认领消费）；② message_hub 该会话 send_failed 行复活为 pending（预算清零重投）。
// 参数 bridge/follow_flush_backlog_enabled（默认 true）一键关回。全部幂等，失败仅
// 日志，不影响关注动作与消息主链路。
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

// containsChannelName 渠道清单包含判定（空清单 = 全关）。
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
	// 未命中（RedisCache 返 redis.Nil、MemoryCache 返 cache.ErrCacheMiss）＝该会话没有人工锁，
	// 不是故障：缺 redis.Nil 这一支会让每条正常入站都打成「Redis 故障」Error 日志。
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

func (s *InboxIngressService) tryAcquireAILock(ctx context.Context, sessionID string) (bool, error) { //nolint:unused //// 仅被 *_test.go 引用，生产路径未用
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
	// 四链路契约收敛（inbound_contract.go）：把 Bridge / SageX / Webhook / WebEmbed
	// 各自构造时漏填或写歪的字段，统一成一套契约。必须排在任何业务判定之前——
	// 其后的路由、事件分流、幂等、人肉锁、落库方向都要读这些字段。
	// 只补缺省/归一取值域/搬移语义等价字段，不猜、不查库。
	NormalizeInboundContract(event)

	if event.EventID == "" {
		event.Extra["event_id_untrusted"] = true
		event.EventID = uuid.NewString()
	}
	if event.SessionID == "" {

		event.SessionID = event.Channel + ":" + event.SenderID
	}
	if event.Channel == "" {
		return fmt.Errorf("invalid channel (empty)")
	}
	if event.SenderID == "" {

		if event.SenderName != "" {
			event.SenderID = event.SenderName
		} else {
			event.SenderID = event.Channel + ":unknown"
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
				accountID = event.Channel + ":unknown"
			}
			event.ConversationID = event.Channel + ":" + accountID
		}
	}
	// 非文字占位符反向归一：部分渠道把 [图片]/[表情]/[视频] 写进 content 却标
	// msg_type=text，导致按类型统计永远看不到、线索判定又拿占位文本当正文。
	if event.MsgType == "" || event.MsgType == model.MsgTypeText {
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
	// 事件类型归一（specs/024 D2）：这里是唯一收口点——channelbot 客户端与各渠道解析器
	// 两条构建路径都会经过此函数，默认值加在这里，存量调用零改动。
	// 未知类型不在这里改写：交给 dispatch 的 default 分支按 message.received 处理，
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

// channelOwnedAITriggerKey 标记「本次入站的 AI 触发由渠道 dispatch 自己负责」。
type channelOwnedAITriggerKey struct{}

// WithChannelOwnedAITrigger 让这条入站只落库、不在中台触发 AI。
//
// 用于 webhook 原生 dispatch（如 Telegram）：它们在调 Ingress 之后还会按渠道门控
// （群聊 @mention / 商机 / /start 网关 / 账号 AI 开关）自行 triggerSalesEngine，
// 两条路径都触发就会对同一条消息生成多份回复并各自真实投递。
// 标记走 ctx，不影响 bridge/其他渠道照常触发 AI。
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
	if err := s.NormalizeEvent(ctx, event); err != nil {
		return result, err
	}
	result.SessionID = event.SessionID

	// 路由决策（specs/024 T304）：归一之后、任何落库/触发之前。
	// 无命中即放行——这是「没有规则时行为与今天完全一致」的唯一保证点。
	if decision := s.resolveRoute(ctx, event, result); decision != nil {
		if decision.Target == model.ChannelRouteTargetDiscard {
			// discard 必须留证据：不落库不回复，但「这条事件来过、被哪条规则丢了」要查得到。
			s.recordRouteDiscard(ctx, event, decision)
			result.Accepted = false
			result.QueuedForAI = false
			result.Reason = fmt.Sprintf("discarded by route rule %d", decision.RuleID)
			s.recordAITriggerDecision(ctx, event, "skipped", "route_discard")
			return result, nil
		}
	}

	// 事件类型分流（specs/024 D2/T203）：非 message.received 的平台事件不进消息链路——
	// 它们没有「一条新消息」的语义，进落库/去重/触发 AI 会制造幽灵回复与未读数。
	// 未知类型仍按 message.received 处理（渠道新事件不能被静默吞掉）。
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

	// 幂等判定必须排在人工锁定之前：运营正在回话的会话恰恰是「出站内容被渠道回灌」最常发生的
	// 状态，锁定判定抢在前面会让同一条 msg_id 每次都再落一行，回声保护在该状态下彻底失效。
	if s.hubRepo != nil {
		existing, err := s.findIngressEvent(ctx, event, event.EventID)
		if err != nil {
			return result, fmt.Errorf("查询入站消息身份失败: %w", err)
		}
		if existing != nil {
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
				Str("channel", event.Channel).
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
		// M-6：识别信号登记（人工接管中的会话同样登记首触，供运营观测）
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
		// 拦截只抑制「穿透业务层」，不销毁记录：按内容判的重复是客户真说过的一句话，
		// 不落库就是工作台上一条也查不到的「说了没回」（§8.3-18）。唯一什么都不落的是
		// 自己的出站回声——那条在库里已经有本体，再落一行就是把自己的话存两遍。
		if !decision.IsSelfEcho {
			if err := s.persistMessage(ctx, event); err != nil {
				return result, fmt.Errorf("持久化消息失败: %w", err)
			}
			// M-6：重复消息的信号登记是幂等的（dedup_key 唯一索引）——
			// 仍走一遍，防「首触消息被前序拦截判定吃掉」的极端时序漏登记。
			s.maybeRegisterNewUserUnfollowed(ctx, event)
		}
		return result, nil
	}

	if err := s.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
		// §8.3-9(c)：入口那把内容窗口键是「先占后写」的，写失败就得把坑退回去 ——
		// 否则扩展按重投队列原样再发一次时，会被自己留下的键判成 duplicate，只剩留痕不回 AI。
		s.releaseInboundDedup(ctx, decision)
		return result, fmt.Errorf("持久化消息失败: %w", err)
	}
	result.Accepted = true

	// M-6：识别信号登记 + 策略触发自动关注（异步旁路；system 消息同样登记，
	// 但 system 归类与「不触发 AI」现状不变——见下方 isSystemMsg 早退分支）。
	s.maybeRegisterNewUserUnfollowed(ctx, event)

	if isSystemMsg {
		result.QueuedForAI = false
		result.Reason = "sender_type=system; persisted only (系统消息不触发 AI)"
		s.recordAITriggerDecision(ctx, event, "skipped", "system_message")
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Msg("[Inbox] 系统消息：仅落库不触发 AI")
		return result, nil
	}

	if channelOwnsAITrigger(ctx) {
		result.QueuedForAI = false
		result.Reason = "AI 由渠道 webhook dispatch 按门控触发；中台仅落库，避免同一消息双路径重复回复"
		s.recordAITriggerDecision(ctx, event, "skipped", "channel_owned_trigger")
		// 仍要打「AI 处理中」标记：渠道 dispatch 紧接着就会开始推理，
		// 否则并发到达的消息会被 sendOutbound 尾部的 recheck 误判为孤儿并补触发重复回复。
		s.markAIProcessing(ctx, event.ConversationID, inboxScopeForEvent(event))
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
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
			Str("channel", event.Channel).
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
				Str("channel", event.Channel).
				Str("conv_id", event.ConversationID).
				Str("event_id", event.EventID).
				Msg("[Inbox] 钩子3：最后一条是平台自己发的，不触发 AI")
			return result, nil
		} else if !withinWindow {
			result.QueuedForAI = false
			result.Reason = "last inbound outside 5min window; not triggering AI (历史消息)"
			s.recordAITriggerDecision(ctx, event, "skipped", "outside_reply_window")
			logger.Ctx(ctx).Info().
				Str("channel", event.Channel).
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

// recordAITriggerDecision 把"这条消息为什么不触发 AI"显式落进链路追踪。
//
// 线上曾出现抖音会话只有 ingest/inbox_sync 两个 Span、却没有 AI 与出站 Span 的
// 卡住消息：过去只能猜是落库后哪道闸门吞了触发。本节点是 best-effort 观测，
// 任何失败都不影响入站主链；outcome=skipped/queued，reason 给出闸门名。
func (s *InboxIngressService) recordAITriggerDecision(ctx context.Context, event *model.MessageEvent, outcome, reason string) {
	if s == nil || event == nil {
		return
	}
	// 观测留痕：缺 account_id 时用空串记账，不用 "default" ——
	// 那会让「链路漏填」在决策日志里看起来像「有个叫 default 的账号」。
	accountID := ""
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
	}
	now := time.Now()
	status := tracing.StatusOk
	abnormal := ""
	if outcome == "skipped" {
		status = tracing.StatusSkipped
		// 只有"未触发 AI"才是异常；queued/ok 必须留空，否则 lifecycle checklist
		// 会把正常决策也判成节点异常（Abnormal 非空即视为异常）。
		abnormal = reason
	}
	// 与 ingest Span 走同一个确定性 trace_id：LineInboundTraceID 按会话派生，
	// 不依赖 Carrier（早退分支可能还没注入 carrier），否则决策节点会落到空 trace 上，
	// 在 /api/monitor/trace-tree 里表现为「missing=[ai_trigger_decision]」的假缺失。
	// 只取值不改调用方 Carrier：trigger 已把回调副本交给下游，事后回写会把
	traceID := tracing.NodeTraceID(event.ConversationID, "")
	// TraceTreeRows 以最新 span 的 turn_id 锚定整轮链路；早退分支没有 carrier，
	// 必须按与 CarrierForHub 相同的确定性公式补 turn_id，否则会把同轮 ingest/
	// inbox_sync 从 trace-tree 里挤掉（表现为 missing=[ingest,inbox_sync]）。
	turnID := tracing.BusinessTurnID(tenant.WriteTenantID(ctx), event.Channel, accountID, event.ConversationID, event.EventID)
	_ = tracing.RecordNodeContext(ctx, tracing.NodeSpan{
		TraceID:          traceID,
		TurnID:           turnID,
		ConversationID:   event.ConversationID,
		AccountID:        accountID,
		Channel:          event.Channel,
		Node:             tracing.NodeAITriggerDecision,
		NodeOrder:        tracing.NodeOrder(tracing.NodeAITriggerDecision),
		Direction:        "inbound",
		MsgID:            event.EventID,
		Input:            map[string]any{"event_id": event.EventID, "session_id": event.SessionID},
		Output:           map[string]any{"outcome": outcome, "reason": reason},
		Status:           status,
		Abnormal:         abnormal,
		StartedAt:        &now,
		CompletedAt:      &now,
		DurationMeasured: true,
	})
}

func (s *InboxIngressService) triggerAIForEvent(ctx context.Context, event *model.MessageEvent) {
	// SageX 通知上报默认不触发 AI 自动回复：通知来源是个人 QQ/微信，
	// 群聊/私聊自动回复风险高，且个人微信出站没有可靠投递通道。
	// 如需开启，应由显式配置/绑定控制，而不是默认放行。
	if event.Extra != nil {
		if _, ok := event.Extra["sagex"]; ok {
			logger.Ctx(ctx).Info().
				Str("channel", event.Channel).
				Str("event_id", event.EventID).
				Msg("[Inbox] SageX notification event: AI auto-reply disabled by default")
			s.recordAITriggerDecision(ctx, event, "skipped", "sagex_notification")
			return
		}
	}
	// account_id 必须由链路显式给出；缺了就用空串，让下游 eval 闸门 fail-closed，
	// **不能用 "default" 冒充**——那会让「查不到账号」被当成「模块关闭」，
	// 把「链路漏填」伪装成一个确定的业务判断。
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
			Msg("[Inbox] 缺 account_id：跳过自动回复触发（禁止回落 default）")
		s.recordAITriggerDecision(ctx, event, "skipped", "missing_account_id")
		return
	}
	// T048：自动回复模块独立启停闸门。按 channel_account.auto_reply_agent_id 判定；
	// 关闭时只跳过自动回复触发，不影响落库与线索发现腿。
	if s.autoReplySvc != nil && !s.autoReplySvc.Enabled(ctx, event.Channel, accountID, messagePolicyScope(event.Channel, accountID, event.IsGroup, event.Extra)) {
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
			Str("account_id", accountID).
			Str("conv_id", event.ConversationID).
			Msg("[Inbox] auto reply module disabled for channel account — skip AI trigger")
		s.recordAITriggerDecision(ctx, event, "skipped", "auto_reply_disabled")
		return
	}
	// A1：gateway 上报的群消息没有官方「仅 @」语义，必须显式 mention/opt-in 才触发 AI。
	if !gatewayGroupAIAllowed(event.Channel, event.IsGroup, event.Extra) {
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
			Str("conv_id", event.ConversationID).
			Str("group_id", event.GroupID).
			Msg("[Inbox] gateway group message without mention/opt-in — skip AI trigger")
		s.recordAITriggerDecision(ctx, event, "skipped", "gateway_group_requires_mention")
		return
	}
	// T051：自动回复侧写/读交叉引用备注（共享 ConversationContext，不直调线索发现）。
	// best-effort，失败只记 warn，不影响自动回复主链。
	if s.autoReplySvc != nil && (event.ConversationID != "" || (event.IsGroup && event.GroupID != "")) {
		sharedHub := &model.MessageHub{Platform: event.Channel, AccountID: accountID, ConversationID: event.ConversationID, IsGroup: event.IsGroup, GroupID: event.GroupID}
		if account, err := (&Service{}).historyScope(ctx, sharedHub); err == nil && account.accountID > 0 {
			scope := ConversationContextScope{Platform: event.Channel, IsGroup: event.IsGroup, GroupID: event.GroupID}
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
			Str("channel", event.Channel).
			Str("account_id", accountID).
			Str("session_id", event.SessionID).
			Msg("[Inbox] aiTrigger 未配置 — 桥接入站消息不会创建 customer_sessions / 不会生成 AI 回复。请检查 router.Setup() 中 bridgeIngressSvc.SetAITrigger(webhookSvc) 是否在 bridge WS 注册前调用。")
		s.recordAITriggerDecision(ctx, event, "skipped", "ai_trigger_unconfigured")
		return
	}
	opts := make([]TriggerInboundOption, 0, 9)
	if event.SenderName != "" {
		opts = append(opts, WithSenderName(event.SenderName))
	}
	if event.IsGroup {
		opts = append(opts, WithGroup(event.GroupID, groupNameOf(event)))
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
	func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Ctx(ctx).Error().
					Interface("panic", r).
					Str("channel", event.Channel).
					Str("account_id", accountID).
					Str("conv_id", event.ConversationID).
					Str("event_id", event.EventID).
					Str("sender", event.SenderID).
					Msg("[Inbox] aiTrigger.TriggerInboundAI panic recovered — AI 链路已断开，请查 root cause")
			}
		}()
		// FR5.3（002-multi-type-messages）：非文本消息的 AI 上下文必须携带媒体 URL。
		// event.MsgType 已被上游（InboundHubMsgType/桥端词表）归一为中台词表类型；
		// 文本消息此调用逐字节等价于旧口径 event.Content。
		aiContent := AppendMediaContextToContent(event.Content, event.MsgType, event.MediaURL)
		// H4：另一智能体写入的标签/备注/摘要只能作为结构化事实进入统一 ContextView，
		// 不得拼进 TriggerInboundAI 的 content——那是“用户本轮原话”，混入会让模型把
		// 别的智能体的判断当成客户刚说的话。这里只消费数量与摘要指纹，不记原文。
		if s.sharedBusinessForEvent != nil {
			if shared := s.sharedBusinessForEvent(ctx, event); !shared.empty() {
				noteCount := len(shared.Notes) + len(shared.Tags)
				if strings.TrimSpace(shared.Summary) != "" {
					noteCount++
				}
				logger.Ctx(ctx).Debug().
					Str("channel", event.Channel).
					Str("conv_id", event.ConversationID).
					Int("shared_business_count", noteCount).
					Str("shared_business_digest", fmt.Sprintf("%x", sha256.Sum256([]byte(shared.PromptBlock())))[:12]).
					Msg("[Inbox] 共享业务信息仅作结构化事实出口，不进入用户当前消息")
			}
		}
		logger.Ctx(ctx).Info().
			Str("channel", event.Channel).
			Str("account_id", accountID).
			Str("conv_id", event.ConversationID).
			Str("event_id", event.EventID).
			Str("sender", event.SenderID).
			Int("content_len", len(aiContent)).
			Msg("[Inbox] aiTrigger.TriggerInboundAI start")

		if !s.markAIProcessing(ctx, event.ConversationID, inboxScopeForEvent(event)) {
			s.recordAITriggerDecision(ctx, event, "skipped", "ai_processing_locked")
			return
		}
		s.aiTrigger.TriggerInboundAI(ctx, event.Channel, accountID, event.ConversationID, event.SenderID, aiContent, event.EventID, opts...)
		s.recordAITriggerDecision(ctx, event, "queued", "ok")
	}()
}

// markAIProcessing 给会话打「AI 正在处理」排他标记（TTL 内自动过期），返回是否新获取成功。
// 读该标记的一方是 RecheckUnrepliedAndTrigger 与 triggerAIForEvent 自身的排他检查：
// 推理期间到达的消息不该被补触发第二次。
func inboxScopeForEvent(event *model.MessageEvent) repository.MessageHubConversationScope {
	return repository.MessageHubConversationScope{Platform: event.Channel, AccountID: strings.TrimSpace(resolveAccountID(event))}
}

func inboxConversationKey(ctx context.Context, prefix, conversationID string, scopes ...repository.MessageHubConversationScope) string {
	if len(scopes) == 0 {
		return tenant.RedisKey(ctx, prefix+conversationID)
	}
	scope := scopes[0]
	identity := fmt.Sprintf("%d:%d:%s%d:%s%s", tenant.WriteTenantID(ctx), len(scope.Platform), scope.Platform, len(scope.AccountID), scope.AccountID, conversationID)
	return tenant.RedisKey(ctx, fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(identity))))
}

func (s *InboxIngressService) markAIProcessing(ctx context.Context, conversationID string, scopes ...repository.MessageHubConversationScope) bool {
	if len(scopes) > 0 && (scopes[0].Platform == "" || scopes[0].AccountID == "") {
		return false
	}
	if s.cache == nil || conversationID == "" {
		return true
	}
	aiKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scopes...)
	acquired, lerr := s.cache.SetNX(ctx, aiKey, "1", aiProcessingTTL())
	if lerr != nil {
		logger.Ctx(ctx).Warn().Err(lerr).
			Str("conv_id", conversationID).
			Msg("[Inbox] 设置 AI 处理中标记失败（放行本次触发，但可能重复触发）")
		return true
	}
	if !acquired {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Msg("[Inbox] AI 已在进行中（分布式排他命中），跳过本次触发避免重复回复")
	}
	return acquired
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

	// 队列里已有一条待投的回复（免打扰首发或投递重试）＝这条回复本身正在路上，
	// 再生成一份会让客户在恢复后收到两条。放在预算计数之前：压制不该消耗配额。
	if s.pendingOutbound != nil {
		var pending bool
		var perr error
		if len(scopes) > 0 {
			pending, perr = s.pendingOutbound.HasPendingInConversation(ctx, scopes[0].Platform, scopes[0].AccountID, conversationID)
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

	var last *model.MessageHub
	if len(scopes) > 0 {
		last, err = s.hubRepo.GetLastInboundInScope(ctx, scopes[0].Platform, scopes[0].AccountID, conversationID)
	} else {
		last, err = s.hubRepo.GetLastInboundByConversation(ctx, conversationID)
	}
	if err != nil || last == nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("conv_id", conversationID).
			Msg("[Inbox][Recheck] 获取最后一条客户消息失败，跳过补触发")
		return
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

	// TG 群里的「没回」通常是主路径的判定结果，不是遗漏：这条漏斗把「会话里最后一条
	// 非系统入站行」直接灌给 AI，于是主路径判为闲聊/图片/表情的行会在下一次出站收尾时
	// 被回锅，内容闸等于白装（真商机与 @机器人 都在这条漏斗之前就已经判过了）。
	// 只挡 TG 群：私聊客户的未回复补触发不受影响。@机器人 但出站失败的情形走
	// enqueueSendRetry 重投同一份内容，不依赖这里。
	if last.Platform == string(ChannelTelegram) && last.IsGroup &&
		!tgVerifiedSpeechWorthReply(last.MsgType, last.Content) {
		logger.Ctx(ctx).Info().
			Str("conv_id", conversationID).
			Str("msg_type", last.MsgType).Uint("hub_id", last.ID).
			Msg("[Inbox][Recheck] TG 群待补触发的正文未过内容闸（非文本/不像问话），跳过")
		return
	}

	if s.cache != nil && last.ID != 0 {
		budgetKey := inboxConversationKey(ctx, InboxRecheckBudgetKey, conversationID, repository.MessageHubConversationScope{Platform: last.Platform, AccountID: last.AccountID}) + ":" + strconv.FormatUint(uint64(last.ID), 10)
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

	ev := &model.MessageEvent{
		EventID:        uuid.NewString(),
		Channel:        last.Platform,
		ConversationID: conversationID,
		SessionID:      sessionID,
		SenderID:       last.SenderID,
		SenderName:     last.SenderName,
		Content:        last.Content,
		MsgType:        last.MsgType,
		// 002-multi-type-messages（FR5.3 对抗性复核补）：GetLastInboundByConversation
		// 取的是整行（含 media_url），重建 ev 时必须带上——否则补触发路径的媒体消息
		// 丢失 URL，AI 上下文退回一行占位符（与主路径口径分叉）。
		MediaURL:  last.MediaURL,
		IsGroup:   last.IsGroup,
		GroupID:   last.GroupID,
		Timestamp: last.SentAt,
		Extra:     map[string]any{"account_id": last.AccountID},
	}
	logger.Ctx(ctx).Info().
		Str("conv_id", conversationID).
		Str("event_id", ev.EventID).
		Str("sender", last.SenderID).
		Msg("[Inbox][Recheck] 检测到 AI 推理期间遗漏的未回复客户消息，补触发 AI")
	s.triggerAIForEvent(ctx, ev)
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
		if len(newInboundContents) > 1 {
			mergedEvent.Content = strings.Join(newInboundContents, "\n")
			mergedEvent.EventID = uuid.NewString()
			logger.Ctx(ctx).Info().
				Str("channel", mergedEvent.Channel).
				Str("conv_id", convID).
				Int("merged_count", len(newInboundContents)).
				Int("merged_content_len", len(mergedEvent.Content)).
				Msg("[Inbox][Batch] 合并多条 inbound 消息触发一次 AI")
		}
		s.triggerAIForEvent(ctx, &mergedEvent)
		batchResult.TriggeredAI = true
		batchResult.Reason = fmt.Sprintf("batch: %d messages merged, 1 AI trigger", len(newInboundContents))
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
			// 剥离 #N 发生次数后缀后比对 base hash：bridge 采集把 AI 出站回复从 DOM 抓回时，
			// 若同内容已在可见列表出现过，_canonicalMsgId 会追加 #N 后缀（channel-adapter.js L191-194），
			// 导致 event_id 与出站 msg_id 字节不等。剥离后命中则判定为出站回声，幂等跳过。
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
		// M-6：批次路径同钩子（幂等，见单条路径注释）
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
		// 与单条路径同一条规则：dup 判定要落库留痕、只压 AI；什么都不落的只有自己的出站回声。
		if !decision.IsSelfEcho {
			if err := s.persistMessage(ctx, event); err != nil {
				return result, fmt.Errorf("持久化消息失败: %w", err)
			}
			// M-6：批次路径同钩子（幂等）
			s.maybeRegisterNewUserUnfollowed(ctx, event)
		}
		return result, nil
	}

	if err := s.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
		// 与单条路径同一条补偿（§8.3-9(c)）：批次里失败的那一条如果不退坑，
		// 同一会话后面每一条同内容重投都会被它毒掉。
		s.releaseInboundDedup(ctx, decision)
		return result, fmt.Errorf("持久化消息失败: %w", err)
	}
	result.Accepted = true

	// M-6：批次主落库后同钩子（幂等；system 消息同样登记，AI 触发现状不变）
	s.maybeRegisterNewUserUnfollowed(ctx, event)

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

	result.QueuedForAI = true
	result.Reason = "batched; will be merged and triggered at batch end"
	return result, nil
}
