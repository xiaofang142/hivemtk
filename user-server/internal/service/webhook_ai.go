package service

import (
	"context"

	"fmt"

	"strconv"

	"strings"

	"time"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/tenant"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/pkg/trace"
	"hivemtk-user/internal/pkg/tracing"
)

func (s *WebhookService) SetSalesEngine(ctx context.Context, e *SalesEngine) {
	s.salesEngine = e
}

func (s *WebhookService) SetSmartOrchestrator(ctx context.Context, o *SmartCSOrchestrator) {
	s.smartOrchestrator = o
}

func (s *WebhookService) markProcessed(ctx context.Context, evt *model.WebhookEvent) {
	now := time.Now()
	evt.Processed = true
	evt.ProcessedAt = &now
	if s.eventRepo != nil {
		_ = s.eventRepo.Update(ctx, evt)
	}
}

func (s *WebhookService) shouldTriggerAI(ctx context.Context, channel WebhookChannel, accountID string) bool {
	allowed, found := s.platformAccountAISwitch(ctx, channel, accountID)
	return found && allowed
}

func (s *WebhookService) shouldTriggerAIForUnifiedIngress(ctx context.Context, channel WebhookChannel, accountID, namespace string) bool {
	if s.salesEngine == nil {
		return false
	}
	if _, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64); err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(namespace)) {
	case AccountNamespaceChannel:
		return true
	case AccountNamespacePlatform:
		allowed, found := s.platformAccountAISwitch(ctx, channel, accountID)
		return found && allowed
	default:
		return false
	}
}

// channelAccountMatchesChannelFn 是可替换的「通道账号存在且属于该渠道」判定（测试注入）。
var channelAccountMatchesChannelFn = channelAccountMatchesChannel

// platformAccountAISwitch 返回 (是否允许 AI, 平台账号行是否存在)。
// found=false 表示该 ID 在对应平台账号表里没有行（通常是统一入站的通道账号命名空间）。
func (s *WebhookService) platformAccountAISwitch(ctx context.Context, channel WebhookChannel, accountID string) (bool, bool) {
	if s.salesEngine == nil {
		// 引擎未装配是硬失败，不因命名空间差异回落。
		return false, true
	}
	accID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accID == 0 {
		return false, true
	}
	switch channel {
	case ChannelWeCom:
		if s.wecomRepo == nil {
			return false, false
		}
		acc, err := s.wecomRepo.GetByID(ctx, uint(accID))
		if err != nil || acc == nil {
			return false, false
		}
		return acc.AIAgentEnabled, true
	case ChannelFeishu:
		if s.feishuRepo == nil {
			return false, false
		}
		acc, err := s.feishuRepo.GetByID(ctx, uint(accID))
		if err != nil || acc == nil {
			return false, false
		}
		return acc.AIAgentEnabled, true
	case ChannelTelegram:
		if s.telegramRepo == nil {
			return false, false
		}
		acc, err := s.telegramRepo.GetByID(ctx, uint(accID))
		if err != nil || acc == nil {
			return false, false
		}
		return acc.AIAgentEnabled && acc.Status == 1, true
	case ChannelWhatsapp:
		if s.waRepo == nil {
			return false, false
		}
		acc, err := s.waRepo.GetByID(ctx, uint(accID))
		if err != nil || acc == nil {
			return false, false
		}
		return acc.AIAgentEnabled, true
	case ChannelQQ:
		if s.qqRepo == nil {
			return false, false
		}
		acc, err := s.qqRepo.GetByID(ctx, uint(accID))
		if err != nil || acc == nil {
			return false, false
		}
		return acc.AIAgentEnabled && acc.Status == 1, true
	default:
		// 无账号级 AI 开关的渠道（wechat/dingtalk/桥接五端等）不在此拦截：
		// 经 TriggerInboundAI 路径的 AI 触发放行，避免误杀既有渠道。
		return true, true
	}
}

const ingressEntryGateway = "ingress_entry"

// gatewayGroupAIAllowed 决定统一入站群消息是否允许触发 AI。
//
// gateway 上报的群消息没有 QQ 官方 GROUP_AT_MESSAGE_CREATE 的「仅 @」语义；
// 若直接放行，修复 QQ 命名空间后会把所有群消息变成 AI 回复（A1，生产 QQ 两天 8,944 条群消息）。
// 官方 webhook（QQ 官方群 @）没有 ingress_entry=gateway 标记，不受影响；
// gateway 客户端可用 ctx.mentioned / ctx.at_me / ctx.group_ai_enabled=true 显式声明。
func gatewayGroupAIAllowed(channel string, isGroup bool, extra map[string]any) bool {
	if !isGroup || !channelHasAIAgentSwitch(WebhookChannel(channel)) {
		return true
	}
	if extra == nil || extra[ingressEntryGateway] != "gateway" {
		return true
	}
	for _, k := range []string{"ctx.mentioned", "ctx.at_me", "ctx.group_ai_enabled"} {
		switch v := extra[k].(type) {
		case bool:
			if v {
				return true
			}
		case string:
			if strings.EqualFold(strings.TrimSpace(v), "true") {
				return true
			}
		}
	}
	return false
}

// channelAccountMatchesChannel 判断 accountID 是否是**当前租户**的 channel_accounts 行 ID，
// 且该账号所属渠道与入站 channel 一致。只做存在性判断会把「同 ID 的另一渠道账号」
// 误当成本渠道账号；渠道匹配能在命名空间碰撞时 fail-closed 回落到平台账号判定。
func channelAccountMatchesChannel(ctx context.Context, channel, accountID string) bool {
	id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64)
	if err != nil || id == 0 {
		return false
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	repo := repository.NewChannelAccountRepository()
	if !repo.Available() {
		return false
	}
	acc, err := repo.GetByID(ctx, tid, uint(id))
	if err != nil || acc == nil {
		return false
	}
	ch, err := NewChannelResolver().ChannelForAccount(ctx, tid, acc.ChannelID)
	if err != nil || ch == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(ch.Code), strings.TrimSpace(channel))
}

// channelHasAIAgentSwitch 渠道是否有账号级 AI 开关字段。
// TriggerInboundAI 的开关守卫只对该集合内的渠道生效；
// 不在集合内的渠道（无开关概念）一律放行。
func channelHasAIAgentSwitch(ch WebhookChannel) bool {
	switch ch {
	case ChannelWeCom, ChannelFeishu, ChannelTelegram, ChannelWhatsapp, ChannelQQ,
		ChannelPersonalWX, ChannelDouyin, ChannelXiaohongshu:
		return true
	default:
		return false
	}
}

func (s *WebhookService) triggerSalesEngine(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) {
	var policyErr error
	ctx, policyErr = s.accountReplyContext(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if policyErr != nil {
		return
	}

	{
		customerID := ""
		sessionID := ""
		if hubMsg != nil {
			customerID = hubMsg.SenderID
			if hubMsg.ConversationID != "" {
				sessionID = hubMsg.ConversationID
			}
		}
		agent_runtime.PublishCustomerMessage(ctx, string(channel), accountID, customerID, sessionID, p.Content, p.EventID)
	}

	if s.smartOrchestrator != nil {
		s.triggerSmartOrchestrator(ctx, channel, accountID, p, hubMsg)
		return
	}

	if s.salesEngine == nil {
		return
	}

	// 关键：用 ctx 作为 base（保留 TelegramReplyMeta / AgentID 等 values）
	// 但要避免上游 cancel 提前终止 → 用 context.WithoutCancel
	parentCtx := context.WithoutCancel(ctx)
	if c := tracing.CarrierFromContext(ctx); c != nil {
		parentCtx = tracing.WithCarrier(parentCtx, c)
	} else if parentTraceID := trace.TraceIDFromContext(ctx); parentTraceID != "" {
		parentCtx = trace.NewContextWithTraceID(parentCtx, parentTraceID)
	}

	aiTimeout := webhookAITimeoutSeconds(ctx) // B8/B9：WEBHOOK_AI_TIMEOUT_SECONDS env 退役，入参数中心 webhook.ai_timeout_seconds
	if aiTimeout < 60 {
		aiTimeout = 60
	}
	ctx, cancel := context.WithTimeout(parentCtx, time.Duration(aiTimeout)*time.Second)
	defer cancel()
	ctx = logger.WithModule(ctx, "webhook")

	agentCtx, agentErr := s.loadAgentForChannel(ctx, channel, accountID, p.ChatID)
	if agentErr != nil || agentCtx == nil {
		return
	}

	req := &SalesRequest{
		SessionID:   p.ChatID,
		UserMessage: p.Content,
		Platform:    string(channel),
		Config:      DefaultSalesEngineConfig(),
	}

	if hubMsg != nil {
		req.CustomerID = hubMsg.SenderID
		req.OneID = hubMsg.SenderID
	}

	resp, err := s.salesEngine.HandleWithAgent(ctx, req, agentCtx)
	if err != nil {
		logger.Errorf("[Webhook] sales engine error: %v", err)
		return
	}
	if resp == nil || resp.Reply == "" {
		return
	}
	if resp.TransferredToHuman {

		logger.Infof("[Webhook] transferred to human: %s", resp.TransferReason)
		return
	}

	// 实时路径的失败在 sendOutbound 内部已收口：outboundSendFailed 落失败轨迹，
	// 可重试错误由 defer 的 enqueueSendRetry 入队改投，调用方再记一次只会重复告警。
	_, _ = s.sendOutbound(ctx, channel, accountID, p, resp.Reply, hubMsg, RichCardsFromDTO(resp.Cards))
}

func (s *WebhookService) loadAgentForChannel(ctx context.Context, channel WebhookChannel, accountID string, chatID ...string) (*AgentContext, error) {
	if policy, ok := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy); ok {
		if policy.scope.Platform != string(channel) || policy.scope.AccountID != accountID ||
			s.agentBindingSvc == nil || s.agentBindingSvc.agentSvc == nil || !policy.decision.Enabled {
			return nil, ErrChannelIdentityInvalid
		}
		return s.agentBindingSvc.agentSvc.LoadContext(ctx, policy.decision.AgentID)
	}
	if s.agentBindingSvc == nil {
		return nil, nil
	}
	channelType := NormalizeChannelType(string(channel))
	if len(chatID) > 0 && chatID[0] != "" {
		return s.agentBindingSvc.LoadAgentForChannel(ctx, channelType, accountID, chatID[0])
	}
	return s.agentBindingSvc.LoadAgentForChannel(ctx, channelType, accountID)
}

func (s *WebhookService) triggerSmartOrchestrator(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) bool {
	defer func() {
		if r := recover(); r != nil {
			logger.Ctx(ctx).Error().
				Interface("panic", r).
				Str("channel", string(channel)).
				Str("account_id", accountID).
				Str("event_id", p.EventID).
				Msg("[Webhook] triggerSmartOrchestrator panic recovered — AI 链路已断开，请查 root cause")
		}
	}()
	var policyErr error
	ctx, policyErr = s.accountReplyContext(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if policyErr != nil {
		return false
	}
	if s.smartOrchestrator == nil {
		logger.Ctx(ctx).Error().
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Str("event_id", p.EventID).
			Str("conv_id", hubMsg.ConversationID).
			Msg("[Webhook] smartOrchestrator 未注入 — 桥接入站消息不会创建 customer_sessions / 不会生成 AI 回复。请检查 router.Setup() 中 webhookCtrl.SetSmartOrchestrator(orchestrator) 是否先于 bridgeIngressSvc.SetAITrigger(webhookSvc) 执行。")
		return false
	}
	logger.Ctx(ctx).Info().
		Str("channel", string(channel)).
		Str("account_id", accountID).
		Str("event_id", p.EventID).
		Msg("[Webhook] triggerSmartOrchestrator start")

	routeCtx := context.WithoutCancel(ctx)
	if parentTraceID := trace.TraceIDFromContext(ctx); parentTraceID != "" {
		routeCtx = trace.NewContextWithTraceID(routeCtx, parentTraceID)
	}
	routeCtx = logger.WithModule(routeCtx, "webhook")
	agentCtx, agentErr := s.loadAgentForChannel(routeCtx, channel, accountID, p.ChatID)
	if agentErr != nil || agentCtx == nil {
		return false
	}

	in := newIncomingContext(channel, accountID, p, hubMsg)

	if p.Extra != nil {
		if v, ok := p.Extra["sender_name"]; ok {
			if name, _ := v.(string); name != "" {
				in.SenderName = name
			}
		}
		if v, ok := p.Extra["media_url"]; ok {
			if url, _ := v.(string); url != "" {
				in.MediaURL = url
			}
		}
	}

	// FR5.3（002-multi-type-messages）：非文本消息的 AI 上下文统一携带媒体 URL。
	// 与桥接路径（inbox_ingress.go triggerAIForEvent）共用 AppendMediaContextToContent，
	// 保证两条漏斗给 AI/坐席的正文同一口径；文本消息逐字节不变。
	if hubMsg != nil {
		in.Content = AppendMediaContextToContent(in.Content, hubMsg.MsgType, in.MediaURL)
	}

	if OutboundCorrelationFromContext(ctx) == "" {
		ctx = OutboundCorrelationToContext(ctx, newOutboundCorrelation(channel, accountID, convIDOrEmpty(hubMsg), p.EventID))
	}
	// 异步生成不能继承 HTTP 请求的取消信号：入站 handler 返回后 request ctx 立即
	// done，runAIGeneration 一进来就 `ctx.Done()` 跳过（日志「runAIGeneration ctx
	// 取消，跳过」），AI 回复永远不产生。WithoutCancel 保留 trace/租户/关联值。
	genCtx := context.WithoutCancel(ctx)
	// 有 client_seq 的消息按会话 FIFO 执行，回复顺序与客户端捕获顺序一致；
	// 旧消息保持原有并发语义。
	dispatchAIGenerationInOrder(genCtx, hubMsg, func() {
		s.runAIGeneration(genCtx, channel, accountID, p, hubMsg, in, agentCtx)
	})
	return true
}

func (s *WebhookService) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	defer func() {
		if r := recover(); r != nil {
			logger.Ctx(ctx).Error().
				Interface("panic", r).
				Str("channel", channel).
				Str("account_id", accountID).
				Str("conv_id", conversationID).
				Str("event_id", eventID).
				Str("sender", customerID).
				Msg("[Webhook] TriggerInboundAI panic recovered — AI 链路已断开，请查 root cause")
		}
	}()

	// AI 处理锁交接：triggerAIForEvent 在调用本函数前已 markAIProcessing（2 分钟 TTL），
	// 正常路径由 runAIGeneration 的 defer 释放。任何提前 return（系统公告/重复/渠道 AI
	// 关闭/绑定门/限流/门控/编排器缺失）不会进 runAIGeneration，必须在这里主动释放；
	// 否则会话被锁满 TTL，后续消息全部 ai_processing_locked。
	// 锁未释放的连锁效应。
	handedOff := false
	if conversationID != "" {
		ingress := s.ingressSvc
		if ingress == nil {
			// 兼容未显式注入 ingressSvc 的临时 WebhookService（如人工回复路径）：
			// 锁由全局 Ingress 的 cache 设置，释放也必须落到同一实例/同一 Redis。
			ingress = GlobalInboxIngressService()
		}
		if ingress != nil {
			defer func() {
				if !handedOff {
					ingress.ReleaseAIProcessingFlag(tenant.BackgroundWithTenant(ctx), conversationID, repository.MessageHubConversationScope{Platform: channel, AccountID: accountID})
				}
			}()
		}
	}

	// 回复策略（是否应答/答什么）由 LLM 基于上下文判断，此处只拦非客户发言。
	if IsPlatformSystemNotice(content) {
		logger.Ctx(ctx).Info().
			Str("channel", channel).
			Str("conv_id", conversationID).
			Str("content", content[:min(len(content), 30)]).
			Msg("[Webhook] TriggerInboundAI skipped: platform system notice (not customer speech)")
		return
	}

	if eventID != "" && s.isDuplicate(ctx, eventID) {
		logger.Ctx(ctx).Debug().Str("event_id", eventID).Msg("[Webhook] TriggerInboundAI duplicate, skip")
		return
	}

	meta := &TriggerInboundMeta{}
	for _, opt := range opts {
		if opt != nil {
			opt(meta)
		}
	}

	var policyErr error
	ctx, policyErr = s.accountReplyContext(ctx, AccountMessageScope{Namespace: meta.AccountNamespace, Platform: channel, AccountID: accountID, IsGroup: meta.IsGroup})
	if policyErr != nil {
		return
	}
	// 渠道账号 AI 开关守卫：仅对有账号级 AI 开关字段的渠道生效
	// （wechat/dingtalk/桥接五端等无开关渠道直接放行，避免误杀既有 AI 链路）
	if channel != "" && channelHasAIAgentSwitch(WebhookChannel(channel)) && !s.shouldTriggerAIForUnifiedIngress(ctx, WebhookChannel(channel), accountID, meta.AccountNamespace) {
		logger.Ctx(ctx).Info().Str("channel", channel).Str("account_id", accountID).
			Msg("[Webhook] TriggerInboundAI skipped: channel AI agent disabled")
		return
	}
	// 桥接渠道 AI 触发绑定门（bridge/ai_trigger_binding_required，默认 false=现行为）：
	// 开启后桥接渠道必须有 enabled 渠道绑定才触发 AI——租户的绑定面板即其 AI 开关面板，
	// 系统推送刷屏（6 条/5min）。绑定判定与实际回复路径同参：**不传 chatID**——
	// 桥接 DM 是 account 级绑定（chat_id NULL），传了会话 id 会走 ResolveBinding 的
	// 回归实证：douyin 有绑定被 skip，AI 触发全断）。
	if channel != "" && BridgeAITriggerBindingRequired(ctx) {
		if _, ok := bridgeChannels[channel]; ok {
			bound, berr := s.loadAgentForChannel(ctx, WebhookChannel(channel), accountID)
			if berr != nil || bound == nil {
				logger.Ctx(ctx).Info().Str("channel", channel).Str("account_id", accountID).
					Str("conv_id", conversationID).
					Err(berr).
					Msg("[Webhook] TriggerInboundAI skipped: bridge channel has no enabled agent binding (ai_trigger_binding_required=true)")
				return
			}
		}
	}
	rateKey := string(channel) + ":" + accountID
	if !s.allowRate(ctx, rateKey) {
		logger.Ctx(ctx).Warn().Str("channel", channel).Str("account_id", accountID).
			Msg("[Webhook] TriggerInboundAI rate limited, skip")
		return
	}

	// 门控互锁在本漏斗上再兜一道：入站主路径（handleJob）按 @mention/商机/已验证成员
	// 决定要不要回，但 recheck 补触发会把"主路径判定不该回"的行照样灌进来 ⇒
	// 门控群里刚被禁言的未验证成员能拿到 AI 回复，网关等于白装。
	// 判据用正面口径 MemberUnverified（无门控群/未装配门控一律放行，不影响其他渠道）。
	if channel == string(ChannelTelegram) && meta.IsGroup {
		if accID, cerr := strconv.ParseUint(accountID, 10, 64); cerr == nil && accID > 0 &&
			s.tgGate.MemberUnverified(ctx, uint(accID), conversationID, customerID) {
			logger.Ctx(ctx).Info().
				Str("account_id", accountID).
				Str("conv_id", conversationID).
				Str("sender", customerID).
				Str("event_id", eventID).
				Msg("[Webhook] TriggerInboundAI skipped: 门控群未验证成员，补触发不得绕过互锁")
			return
		}
	}

	p := &ParsedPayload{
		EventID: eventID,
		Sender:  customerID,
		Content: content,
	}
	if meta.SenderName != "" {
		p.Extra = map[string]any{"sender_name": meta.SenderName}
	}
	hubMsg := newInboundHubMessage(channel, accountID, conversationID, customerID, content, eventID, meta)
	// 只有真正把任务交给 runAIGeneration（其 defer 负责释放）才算交接；
	// false 时上面的 defer 会立即释放本会话的 AI 处理锁。
	handedOff = s.triggerSmartOrchestrator(ctx, WebhookChannel(channel), accountID, p, hubMsg)
}

// newInboundHubMessage 构造入站 hub 行时只采用服务端/消息总线的权威元数据；
// 缺少权威时间才允许兜底为处理时刻，禁止用 time.Now() 覆盖原始 sent_at。
func newInboundHubMessage(channel, accountID, conversationID, customerID, content, eventID string, meta *TriggerInboundMeta) *model.MessageHub {
	if meta == nil {
		meta = &TriggerInboundMeta{}
	}
	convID := meta.ConversationID
	if convID == "" {
		convID = conversationID
	}
	msgID := meta.MessageID
	if msgID == "" {
		msgID = eventID
	}
	direction := meta.Direction
	if direction == "" {
		direction = "inbound"
	}
	extra := model.JSONMap{"sender_name": meta.SenderName, "account_namespace": meta.AccountNamespace}
	if meta.BusLLMSessionID != "" {
		extra["llm_session_id"] = meta.BusLLMSessionID
	}
	if meta.CorrelationID != "" {
		extra["correlation_id"] = meta.CorrelationID
	}
	if meta.ClientSeq > 0 {
		extra["client_seq"] = meta.ClientSeq
	}
	if meta.ConversationKey != "" {
		extra["conversation_key"] = meta.ConversationKey
	}
	if meta.ReplyToEventID != "" {
		extra["reply_to_event_id"] = meta.ReplyToEventID
	}
	if meta.ReplyToSeq > 0 {
		extra["reply_to_seq"] = meta.ReplyToSeq
	}
	if meta.SessionWebhook != "" {
		extra["session_webhook"] = meta.SessionWebhook
		if meta.SessionWebhookExpiredAt > 0 {
			extra["session_webhook_expired_at"] = meta.SessionWebhookExpiredAt
		}
	}
	if meta.ChannelMsgID != "" {
		extra["channel_msg_id"] = meta.ChannelMsgID
	}
	if meta.IsGroup {
		extra["is_group"] = true
		if meta.GroupID != "" {
			extra["group_id"] = meta.GroupID
		}
		if meta.GroupName != "" {
			extra["group_name"] = meta.GroupName
		}
	}
	// 无序号的行必须写 NULL：部分唯一索引允许多个 NULL，但不允许同一会话多行都是 0。
	var clientSeq, replyToSeq *int64
	if meta.ClientSeq > 0 {
		v := meta.ClientSeq
		clientSeq = &v
	}
	if meta.ReplyToSeq > 0 {
		v := meta.ReplyToSeq
		replyToSeq = &v
	}
	occurredAt := meta.EffectiveSentAt(time.Now())
	visibility := model.VisibilityPublic
	var audience model.JSONStrings
	evidence := model.JSONMap{"source": "channel_ingress"}
	if meta.IsGroup {
		visibility = model.VisibilityMember
		audience = model.JSONStrings{meta.GroupID}
		evidence["is_group"] = true
		evidence["group_id"] = meta.GroupID
	}
	return &model.MessageHub{
		MsgID:              msgID,
		Platform:           channel,
		AccountID:          accountID,
		ConversationID:     convID,
		SenderID:           customerID,
		SenderName:         meta.SenderName,
		Content:            content,
		Direction:          direction,
		IsGroup:            meta.IsGroup,
		GroupID:            meta.GroupID,
		PlatformMsgID:      meta.PlatformMsgID,
		IsRead:             true,
		SentAt:             occurredAt,
		OccurredAt:         &occurredAt,
		ClientSeq:          clientSeq,
		ConversationKey:    meta.ConversationKey,
		ReplyToEventID:     meta.ReplyToEventID,
		ReplyToSeq:         replyToSeq,
		Visibility:         visibility,
		AudienceJSON:       audience,
		VisibilityEvidence: evidence,
		Extra:              extra,
	}
}

// newIncomingContext 把权威 hub 入站行映射为编排器上下文；
// 非白名单 Extra 键不能改写来源、时间或总线会话键。
func newIncomingContext(channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) *IncomingContext {
	if p == nil {
		p = &ParsedPayload{}
	}
	in := &IncomingContext{
		Platform:  model.Platform(channel),
		AccountID: accountID,
		SenderID:  p.Sender,
		Content:   p.Content,
		MessageID: p.EventID,
		Direction: "inbound",
	}
	if hubMsg == nil {
		return in
	}
	in.OneID = hubMsg.SenderID
	in.SenderName = hubMsg.SenderName
	in.MediaURL = hubMsg.MediaURL
	in.MessageID = hubMsg.MsgID
	in.ConversationID = hubMsg.ConversationID
	in.Direction = hubMsg.Direction
	in.OriginalSentAt = hubMsg.SentAt
	in.PlatformMsgID = hubMsg.PlatformMsgID
	in.IsGroup = hubMsg.IsGroup
	in.GroupID = hubMsg.GroupID
	in.GroupName = groupNameFromHub(hubMsg)
	in.Visibility = agentcontext.Visibility(hubMsg.Visibility)
	in.Audience = append([]string{}, hubMsg.AudienceJSON...)
	if hubMsg.Extra != nil {
		if v, ok := hubMsg.Extra["llm_session_id"].(string); ok {
			in.BusLLMSessionID = v
		}
		if v, ok := hubMsg.Extra["correlation_id"].(string); ok {
			in.CorrelationID = v
		}
	}
	return in
}

func (s *WebhookService) runAIGeneration(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub, in *IncomingContext, agentCtx *AgentContext) {

	var result *HandleResult
	var err error
	dispositionClosed := false
	defer func() {
		reason := aiGenerationFallbackDispositionReason(dispositionClosed, err, result)
		if reason != "" && in != nil && s.dispositionSvc != nil {
			_ = markIncomingDisposition(context.WithoutCancel(ctx), s.dispositionSvc, in, DispositionTransition{
				Status: model.ConversationDispositionSkipped, Reason: reason,
			})
		}
	}()

	defer func() {
		if r := recover(); r != nil {
			logger.Ctx(ctx).Error().
				Interface("panic", r).
				Str("channel", string(channel)).
				Str("account_id", accountID).
				Str("event_id", p.EventID).
				Str("conv_id", hubMsg.ConversationID).
				Str("sender", p.Sender).
				Msg("[Webhook] runAIGeneration panic recovered — AI 链路已断开，请查 root cause")
		}
	}()

	if hubMsg != nil && hubMsg.ConversationID != "" {
		convID := hubMsg.ConversationID
		ingress := s.ingressSvc
		defer func() {
			if ingress != nil {
				ingress.ReleaseAIProcessingFlag(tenant.BackgroundWithTenant(ctx), convID, repository.MessageHubConversationScope{Platform: string(channel), AccountID: accountID})
			}
		}()
	}

	ctx, err = s.accountReplyContext(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if err != nil {
		return
	}
	policy := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy)
	if agentCtx == nil || agentCtx.AgentID != policy.decision.AgentID {
		return
	}
	// replySem 并发限流：正常取 reply_sem_timeout（默认 5s）；商机触发放宽到 30s（高意向不能丢）
	timeout := replySemTimeout()
	replyReason := "normal"
	if meta := extractTelegramReplyMetaFromCtx(ctx); meta != nil && meta.TriggerReason == "opportunity" {
		timeout = opportunityReplySemTimeout
		replyReason = "opportunity"
	}
	select {
	case s.replySem <- struct{}{}:
		defer func() { <-s.replySem }()
	case <-time.After(timeout):
		logger.Ctx(ctx).Error().
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Str("event_id", p.EventID).
			Dur("timeout", timeout).
			Int("sem_capacity", cap(s.replySem)).
			Str("trigger_reason", replyReason).
			Msg("[Webhook] runAIGeneration replySem 满 / 阻塞超时 — 跳过本轮 AI 推理，避免 goroutine 堆积 OOM；依赖下轮 inbound 重试")
		return
	case <-ctx.Done():
		logger.Ctx(ctx).Warn().Str("channel", string(channel)).Str("event_id", p.EventID).Msg("[Webhook] runAIGeneration ctx 取消，跳过")
		return
	}

	policy.scope.CanonicalAccountID = policy.decision.Account.ID
	ctx, err = s.accountReplyContext(ctx, policy.scope)
	if err != nil {
		return
	}
	if ctx.Value(accountReplyContextKey{}).(accountReplyPolicy).decision.AgentID != agentCtx.AgentID {
		return
	}

	parentCtx := context.WithoutCancel(ctx)
	if c := tracing.CarrierFromContext(ctx); c != nil {
		parentCtx = tracing.WithCarrier(parentCtx, c)
	} else if parentTraceID := trace.TraceIDFromContext(ctx); parentTraceID != "" {
		parentCtx = trace.NewContextWithTraceID(parentCtx, parentTraceID)
	}

	aiTimeout := webhookAITimeoutSeconds(ctx) // B8/B9：WEBHOOK_AI_TIMEOUT_SECONDS env 退役，入参数中心 webhook.ai_timeout_seconds
	if aiTimeout < 60 {
		aiTimeout = 60
	}
	ctx, cancel := context.WithTimeout(parentCtx, time.Duration(aiTimeout)*time.Second)
	defer cancel()
	ctx = logger.WithModule(ctx, "webhook")

	traceID := hubMsg.TraceID
	if traceID == "" {
		traceID = tracing.LinkInboundTraceID(ctx, hubMsg.ConversationID)
	}
	traceCarrier := tracing.CarrierForHub(ctx, hubMsg).WithAnswerAttempt(1)
	traceCarrier.TraceID = traceID
	ctx = tracing.WithCarrier(ctx, traceCarrier)

	ctx = tracing.InitRecalledChunks(ctx)

	aiSpan := tracing.Start(ctx, tracing.NodeAIDispatch).
		Input(map[string]any{
			"channel":     string(channel),
			"account_id":  accountID,
			"conv_id":     hubMsg.ConversationID,
			"event_id":    p.EventID,
			"content_len": len(p.Content),
			"sender":      p.Sender,

			"message": map[string]any{"content": p.Content, "sender": p.Sender},
		}).
		Expected("AI 编排器生成回复并决策（自动回复 / 转人工 / 接管）")
	for attempt := 0; attempt <= webhookMaxRetries(ctx); attempt++ {
		result, err = s.smartOrchestrator.HandleIncomingWithAgent(ctx, in, agentCtx)
		if err == nil {
			break
		}
		logger.Ctx(ctx).Warn().
			Err(err).
			Str("event_id", p.EventID).
			Int("attempt", attempt).
			Msg("orchestrator handle retry")
	}

	aiAbnormal := ""
	aiStatus := tracing.StatusOk
	if err != nil {
		aiStatus = tracing.StatusAbnormal
		aiAbnormal = "AI 编排器在重试后仍失败：" + err.Error()
	} else if result == nil {
		aiStatus = tracing.StatusAbnormal
		aiAbnormal = "AI 编排器返回 nil 结果（无回复决策）"
	}

	recalledChunkIDs := tracing.RecalledChunksOf(ctx)
	seenChunk := make(map[string]struct{})
	uniqRecalled := make([]string, 0, len(recalledChunkIDs))
	for _, id := range recalledChunkIDs {
		if _, ok := seenChunk[id]; !ok {
			seenChunk[id] = struct{}{}
			uniqRecalled = append(uniqRecalled, id)
		}
	}
	aiOutput := map[string]any{
		"ai_failed":          aiStatus == tracing.StatusAbnormal,
		"recalled_chunk_ids": uniqRecalled,
	}
	if result != nil {
		replyText := result.Reply
		if len(replyText) > 3000 {
			replyText = replyText[:3000]
		}
		aiOutput["ai_replied"] = result.AIReplied
		aiOutput["transferred"] = result.Transferred
		aiOutput["handler_type"] = result.HandlerType
		aiOutput["confidence"] = result.Confidence
		aiOutput["reply"] = replyText
		aiOutput["reply_len"] = len(result.Reply)
		aiOutput["session_id"] = result.SessionID
	}
	var aiSpanErr error
	if aiStatus == tracing.StatusAbnormal {
		aiSpanErr = fmt.Errorf("%s", aiAbnormal)
	}
	aiSpan.End(aiOutput, aiSpanErr)
	if err != nil {
		logger.Ctx(ctx).Error().
			Err(err).
			Str("event_id", p.EventID).
			Msg("orchestrator handle failed after retries")
		return
	}
	ctx, err = s.accountReplyContext(ctx, policy.scope)
	if err != nil {
		return
	}
	if ctx.Value(accountReplyContextKey{}).(accountReplyPolicy).decision.AgentID != agentCtx.AgentID {
		return
	}
	dispositionClosed = true
	s.deliverAIResult(ctx, webhookReplyRequest{
		channel: channel, accountID: accountID, payload: p, hub: hubMsg,
		incoming: in, agent: agentCtx,
	}, result, s.smartOrchestrator.HandleIncomingWithAgent)
}

// defaultReplySemTimeout replySem 等待超时的代码兜底值，与参数中心
// `misc.reply_sem_timeout` 的 DefaultValue（5 秒）一致。
const defaultReplySemTimeout = 5 * time.Second

// opportunityReplySemTimeout 商机触发时的放宽值：宁可多等 30s 也不能把高意向线索丢掉。
const opportunityReplySemTimeout = 30 * time.Second

// replySemTimeoutProvider 由装配层注入；未注入时回落默认值。
var replySemTimeoutProvider = func() time.Duration { return defaultReplySemTimeout }

// SetReplySemTimeoutProvider 注入读取函数（装配层调用；测试可注入桩）。nil 视为不注入。
func SetReplySemTimeoutProvider(fn func() time.Duration) {
	if fn != nil {
		replySemTimeoutProvider = fn
	}
}

// replySemTimeout 取当前超时（非正数一律回落默认值）。
func replySemTimeout() time.Duration {
	if d := replySemTimeoutProvider(); d > 0 {
		return d
	}
	return defaultReplySemTimeout
}
