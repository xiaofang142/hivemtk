package service

import (
	"context"
	"errors"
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
	if s.salesEngine == nil {
		return false
	}
	accID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accID == 0 {
		return false
	}
	switch channel {
	case ChannelWeComCS:
		account := s.wecomCSAccount(ctx, accountID)
		return account != nil && account.Status == 1 && account.AIAgentEnabled
	case ChannelWeCom:
		if s.wecomRepo == nil {
			return false
		}
		acc, err := s.wecomRepo.GetByID(ctx, uint(accID))
		return err == nil && acc != nil && acc.Status == 1 && acc.LoginState != WeComLoginBanned && acc.WebhookEnabled && acc.AIAgentEnabled
	case ChannelFeishu:
		if s.feishuRepo == nil {
			return false
		}
		acc, err := s.feishuRepo.GetByID(ctx, uint(accID))
		if err != nil {
			return false
		}
		return acc.AIAgentEnabled
	case ChannelTelegram:
		if s.telegramRepo == nil {
			return false
		}
		acc, err := s.telegramRepo.GetByID(ctx, uint(accID))
		if err != nil {
			return false
		}
		return acc.AIAgentEnabled && acc.Status == 1
	case ChannelWhatsapp:
		if s.waRepo == nil {
			return false
		}
		acc, err := s.waRepo.GetByID(ctx, uint(accID))
		if err != nil {
			return false
		}
		return acc.AIAgentEnabled
	case ChannelQQ:
		if s.qqRepo == nil {
			return false
		}
		acc, err := s.qqRepo.GetByID(ctx, uint(accID))
		if err != nil {
			return false
		}
		return acc.AIAgentEnabled && acc.Status == 1
	default:
		return true
	}
}

func (s *WebhookService) shouldTriggerAIForUnifiedIngress(ctx context.Context, channel WebhookChannel, accountID, namespace string) bool {
	if s.salesEngine == nil {
		return false
	}
	accountID = strings.TrimSpace(accountID)
	accountNumber, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accountNumber == 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(namespace)) {
	case AccountNamespaceChannel:
		return true
	case AccountNamespacePlatform:
		return s.shouldTriggerAI(ctx, channel, accountID)
	default:
		return false
	}
}

func channelHasAIAgentSwitch(ch WebhookChannel) bool {
	switch ch {
	case ChannelWeCom, ChannelWeComCS, ChannelFeishu, ChannelTelegram, ChannelWhatsapp, ChannelQQ,
		ChannelPersonalWX, ChannelDouyin, ChannelXiaohongshu:
		return true
	default:
		return false
	}
}

func (s *WebhookService) publishAuthorizedCustomerMessage(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) (context.Context, bool) {
	ctx, err := s.accountReplyContextForEntry(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if err != nil {
		return ctx, false
	}
	var authorized bool
	ctx, authorized = s.authorizeGroupReply(ctx, channel, accountID, p, hubMsg)
	if !authorized {
		return ctx, false
	}

	customerID := ""
	sessionID := ""
	if hubMsg != nil {
		customerID = hubMsg.SenderID
		if hubMsg.ConversationID != "" {
			sessionID = hubMsg.ConversationID
		}
	}
	agent_runtime.PublishCustomerMessage(ctx, string(channel), accountID, customerID, sessionID, p.Content, p.EventID)
	return ctx, true
}

func (s *WebhookService) triggerSalesEngine(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) {
	ctx, authorized := s.publishAuthorizedCustomerMessage(ctx, channel, accountID, p, hubMsg)
	if !authorized {
		return
	}

	if s.smartOrchestrator != nil {
		s.triggerSmartOrchestrator(ctx, channel, accountID, p, hubMsg)
		return
	}
	ctx, batch, err := s.ensureReplyMessageBatch(ctx, hubMsg)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("channel", string(channel)).Str("account_id", accountID).Msg("客服入站消息无法绑定回复批次")
		return
	}
	if batch != nil {
		defer func() {
			if err := batch.release(tenant.BackgroundWithTenant(ctx)); err != nil {
				logger.Ctx(ctx).Warn().Err(err).Str("channel", string(channel)).Str("account_id", accountID).Msg("release reply message batch after dispatch failure")
			}
		}()
	}

	if s.salesEngine == nil {
		return
	}

	parentCtx := context.WithoutCancel(ctx)
	if c := tracing.CarrierFromContext(ctx); c != nil {
		parentCtx = tracing.WithCarrier(parentCtx, c)
	} else if parentTraceID := trace.TraceIDFromContext(ctx); parentTraceID != "" {
		parentCtx = trace.NewContextWithTraceID(parentCtx, parentTraceID)
	}

	aiTimeout := webhookAITimeoutSeconds(ctx)
	if aiTimeout < 60 {
		aiTimeout = 60
	}
	ctx, cancel := context.WithTimeout(parentCtx, time.Duration(aiTimeout)*time.Second)
	defer cancel()
	ctx = logger.WithModule(ctx, "webhook")
	agentCtx, err := s.loadAgentForChannel(ctx, channel, accountID, p.ChatID)
	if err != nil || agentCtx == nil {
		return
	}

	accountNumber, _ := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64)
	req := &SalesRequest{
		SessionID:   p.ChatID,
		UserMessage: p.Content,
		Platform:    string(channel),
		Config:      DefaultSalesEngineConfig(),
		AccountID:   uint(accountNumber),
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
	if hubMsg.IsGroup {
		return
	}

	_, _ = s.sendOutbound(ctx, channel, accountID, p, resp.Reply, hubMsg, RichCardsFromDTO(resp.Cards))
}

func (s *WebhookService) loadAgentForChannel(ctx context.Context, channel WebhookChannel, accountID string, chatID ...string) (*AgentContext, error) {
	if policy, ok := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy); ok {
		if policy.scope.Platform != string(channel) || policy.scope.AccountID != accountID ||
			s.agentBindingSvc == nil || s.agentBindingSvc.agentSvc == nil || !policy.decision.Enabled || policy.decision.AgentID == 0 {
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
	ctx, policyErr = s.accountReplyContextForEntry(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if policyErr != nil {
		return false
	}
	var authorized bool
	ctx, authorized = s.authorizeGroupReply(ctx, channel, accountID, p, hubMsg)
	if !authorized {
		return false
	}
	if s.smartOrchestrator == nil || hubMsg == nil {
		logger.Ctx(ctx).Error().
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Str("event_id", p.EventID).
			Str("conv_id", hubMsg.ConversationID).
			Msg("[Webhook] smartOrchestrator 未注入 — 桥接入站消息不会创建 customer_sessions / 不会生成 AI 回复。请检查 router.Setup() 中 webhookCtrl.SetSmartOrchestrator(orchestrator) 是否先于 bridgeIngressSvc.SetAITrigger(webhookSvc) 执行。")
		return false
	}
	var batch *replyMessageBatchClaim
	ctx, batch, policyErr = s.ensureReplyMessageBatch(ctx, hubMsg)
	if policyErr != nil {
		logger.Ctx(ctx).Warn().Err(policyErr).Str("channel", string(channel)).Str("account_id", accountID).Msg("客服入站消息无法绑定回复批次")
		return false
	}
	dispatched := false
	if batch != nil {
		defer func() {
			if !dispatched {
				if err := batch.release(tenant.BackgroundWithTenant(ctx)); err != nil {
					logger.Ctx(ctx).Warn().Err(err).Str("channel", string(channel)).Str("account_id", accountID).Msg("release reply message batch after pre-dispatch failure")
				}
			}
		}()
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
	in.ReplyAuthorization = replyAuthorizationDecisionFromHub(hubMsg)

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

	if hubMsg != nil {
		in.Content = AppendMediaContextToContent(in.Content, hubMsg.MsgType, in.MediaURL)
	}

	if OutboundCorrelationFromContext(ctx) == "" {
		ctx = OutboundCorrelationToContext(ctx, newOutboundCorrelation(channel, accountID, convIDOrEmpty(hubMsg), p.EventID))
	}
	generationContext := context.WithoutCancel(ctx)
	dispatched = true
	dispatchAIGenerationInOrder(generationContext, hubMsg, func() {
		s.runAIGeneration(generationContext, channel, accountID, p, hubMsg, in, agentCtx)
	})
	return true
}

func (s *WebhookService) authorizeGroupReply(ctx context.Context, channel WebhookChannel, accountID string, payload *ParsedPayload, hub *model.MessageHub) (context.Context, bool) {
	if s == nil || s.replyAuthorization == nil || payload == nil || hub == nil || hub.Direction != "inbound" || hub.MsgID == "" || hub.ConversationID == "" || hub.AccountID != accountID || hub.Platform != string(channel) {
		return ctx, false
	}
	decision, err := s.replyAuthorization.AuthorizeGroupScope(ctx, webhookMessagePolicyScope(channel, accountID, payload, hub), hub.GroupID, payload.Content)
	if err != nil || decision == nil || decision.Enforced && !decision.Allowed {
		reason := "group_not_authorized"
		if decision != nil && decision.Reason != "" {
			reason = decision.Reason
		}
		logger.Ctx(ctx).Info().Str("channel", string(channel)).Str("account_id", accountID).
			Str("group_id", hub.GroupID).Str("reason", reason).
			Msg("[Webhook] reply authorization denied — skip AI trigger")
		return ctx, false
	}
	applyReplyAuthorizationMetadata(hub, decision)
	return ctx, true
}

func (s *WebhookService) ensureReplyMessageBatch(ctx context.Context, source *model.MessageHub) (context.Context, *replyMessageBatchClaim, error) {
	if existing := replyMessageBatchClaimFromContext(ctx); existing != nil {
		return ctx, existing, nil
	}
	policy, ok := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy)
	if !ok || policy.decision.Account == nil || source == nil || source.Direction != "inbound" || s == nil || s.messageHubRepo == nil {
		return ctx, nil, repository.ErrReplyMessageBatchIdentity
	}
	if source.ID == 0 {
		metadata := cloneJSONMap(source.Extra)
		probe := &model.MessageHub{TenantID: tenant.WriteTenantID(ctx), Platform: source.Platform, AccountID: source.AccountID, ConversationID: source.ConversationID, Extra: model.JSONMap{"source_message_id": source.MsgID}}
		stored, err := s.messageHubRepo.FindInboundReplySource(ctx, probe)
		if err != nil || stored == nil {
			return ctx, nil, errors.Join(repository.ErrReplyMessageBatchIdentity, err)
		}
		*source = *stored
		for key, value := range metadata {
			source.Extra[key] = value
		}
	}
	if source.ID == 0 || source.TenantID != tenant.WriteTenantID(ctx) || source.Platform != policy.scope.Platform || source.AccountID != policy.scope.AccountID || source.IsGroup != policy.scope.IsGroup {
		return ctx, nil, repository.ErrReplyMessageBatchIdentity
	}
	conversationID := source.ConversationID
	if source.IsGroup {
		conversationID = source.GroupID
	}
	identity := repository.ReplyMessageBatchIdentity{
		CanonicalAccountID: policy.decision.Account.ID,
		Platform:           source.Platform,
		Namespace:          policy.scope.Namespace,
		AccountID:          source.AccountID,
		ConversationID:     conversationID,
		IsGroup:            source.IsGroup,
	}
	batches := repository.NewReplyMessageBatchRepository()
	if err := batches.Register(ctx, identity, int64(source.ID)); err != nil {
		return ctx, nil, err
	}
	threshold := policy.decision.Threshold
	if threshold < 1 {
		threshold = 1
	}
	batch, err := batches.Claim(ctx, identity, threshold, replyMessageBatchLease(ctx))
	if err != nil {
		return ctx, nil, err
	}
	if batch == nil {
		return ctx, nil, repository.ErrReplyMessageBatchBusy
	}
	timeoutFlushed := len(batch.MessageIDs) < threshold
	if timeoutFlushed {
		logger.Ctx(ctx).Info().Str("batch_id", batch.BatchID).Int("members", len(batch.MessageIDs)).Int("threshold", threshold).Msg("[Webhook] reply threshold wait timeout flush")
	}
	claim := &replyMessageBatchClaim{repository: batches, identity: identity, batch: batch, timeoutFlushed: timeoutFlushed}
	return context.WithValue(ctx, replyMessageBatchClaimContextKey{}, claim), claim, nil
}

func (s *WebhookService) verifyReplyAgent(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub, expectedAgentID uint) (context.Context, *AgentContext, bool) {
	ctx, err := s.accountReplyContext(ctx, webhookMessagePolicyScope(channel, accountID, p, hubMsg))
	if err != nil {
		return ctx, nil, false
	}
	if expectedAgentID == 0 {
		return ctx, nil, false
	}
	agent, err := s.loadAgentForChannel(ctx, channel, accountID, p.ChatID)
	if err != nil || agent == nil || agent.AgentID != expectedAgentID {
		return ctx, nil, false
	}
	return ctx, agent, true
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

	meta := &TriggerInboundMeta{}
	for _, opt := range opts {
		if opt != nil {
			opt(meta)
		}
	}
	replyBatch := replyMessageBatchClaimFromContext(ctx)
	releaseCtx := tenant.BackgroundWithTenant(ctx)
	generationStarted := false
	defer func() {
		if generationStarted || replyBatch == nil {
			return
		}
		if err := replyBatch.release(releaseCtx); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("conv_id", conversationID).Msg("[Webhook] release reply message batch after AI generation did not start")
		}
	}()
	if meta.processingLockClaimed && conversationID != "" {
		ingress := s.ingressSvc
		if ingress == nil {
			ingress = GlobalInboxIngressService()
		}
		if ingress != nil {
			defer func() {
				if !generationStarted {
					ingress.ReleaseAIProcessingFlag(tenant.BackgroundWithTenant(ctx), conversationID, inboxScopeForChannelAccount(channel, accountID))
				}
			}()
		}
	}

	if IsPlatformSystemNotice(content) {
		logger.Ctx(ctx).Info().
			Str("channel", channel).
			Str("conv_id", conversationID).
			Str("content", content[:min(len(content), 30)]).
			Msg("[Webhook] TriggerInboundAI skipped: platform system notice (not customer speech)")
		return
	}

	if channel == model.ChannelWeCom {
		valid := meta.AccountNamespace == AccountNamespacePlatform && validWeComMember(meta.WeComMemberID) && meta.WeComMemberID == customerID
		if meta.IsGroup {
			valid = valid && strings.TrimSpace(meta.GroupID) != "" && conversationID == "wecom-group-"+accountID+"-"+meta.GroupID
		} else {
			valid = valid && meta.GroupID == "" && conversationID == "wecom-"+accountID+"-"+customerID
		}
		if !valid {
			return
		}
	}
	if channel == model.ChannelWeComCS || channel == model.ChannelWeCom {
		if meta.MessageID == "" {
			meta.MessageID = eventID
		}
		eventID = tracing.BusinessTurnID(tenant.WriteTenantID(ctx), channel, accountID, conversationID, eventID)
		if eventID == "" {
			return
		}
	}
	if eventID != "" && s.isDuplicate(ctx, eventID) {
		logger.Ctx(ctx).Debug().Str("event_id", eventID).Msg("[Webhook] TriggerInboundAI duplicate, skip")
		return
	}

	ctx, err := s.accountReplyContext(ctx, AccountMessageScope{
		Namespace: meta.AccountNamespace,
		Platform:  channel,
		AccountID: accountID,
		IsGroup:   meta.IsGroup,
	})
	if err != nil {
		return
	}
	if channel != "" && channelHasAIAgentSwitch(WebhookChannel(channel)) && !s.shouldTriggerAIForUnifiedIngress(ctx, WebhookChannel(channel), accountID, meta.AccountNamespace) {
		logger.Ctx(ctx).Info().Str("channel", channel).Str("account_id", accountID).
			Msg("[Webhook] TriggerInboundAI skipped: channel AI agent disabled")
		return
	}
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
	if meta.SenderName != "" || meta.AccountNamespace != "" {
		p.Extra = map[string]any{}
		if meta.SenderName != "" {
			p.Extra["sender_name"] = meta.SenderName
		}
		if meta.AccountNamespace != "" {
			p.Extra["account_namespace"] = meta.AccountNamespace
		}
	}
	hubMsg := newInboundHubMessage(channel, accountID, conversationID, customerID, content, eventID, meta)
	generationStarted = s.triggerSmartOrchestrator(ctx, WebhookChannel(channel), accountID, p, hubMsg)
}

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
	extra := model.JSONMap{"sender_name": meta.SenderName}
	if channel == model.ChannelWeCom && meta.WeComMemberID != "" {
		extra["wecom_member_id"] = meta.WeComMemberID
	}
	if meta.AccountNamespace != "" {
		extra["account_namespace"] = meta.AccountNamespace
	}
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
	writeReplyAuthorizationMetadata(extra, meta.ReplyAuthorization)
	visibility := model.VisibilityUnknown
	audience := model.JSONStrings{}
	if meta.IsGroup && meta.GroupID != "" {
		visibility = model.VisibilityMember
		audience = model.JSONStrings{meta.GroupID}
	}
	var clientSeq, replyToSeq *int64
	if meta.ClientSeq > 0 {
		clientSeq = &meta.ClientSeq
	}
	if meta.ReplyToSeq > 0 {
		replyToSeq = &meta.ReplyToSeq
	}
	return &model.MessageHub{
		MsgID:           msgID,
		Platform:        channel,
		AccountID:       accountID,
		ConversationID:  convID,
		SenderID:        customerID,
		SenderName:      meta.SenderName,
		Content:         content,
		Direction:       direction,
		IsGroup:         meta.IsGroup,
		GroupID:         meta.GroupID,
		PlatformMsgID:   meta.PlatformMsgID,
		IsRead:          true,
		SentAt:          meta.EffectiveSentAt(time.Now()),
		Visibility:      visibility,
		AudienceJSON:    audience,
		ClientSeq:       clientSeq,
		ConversationKey: meta.ConversationKey,
		ReplyToEventID:  meta.ReplyToEventID,
		ReplyToSeq:      replyToSeq,
		Extra:           extra,
	}
}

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
	if hubMsg.IsGroup {
		in.Visibility = agentcontext.Visibility(hubMsg.Visibility)
		in.Audience = append([]string{}, hubMsg.AudienceJSON...)
	}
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

func replyAuthorizationDecisionFromHub(hub *model.MessageHub) *ReplyAuthorizationDecision {
	if hub == nil || !replyMetadataBool(hub.Extra, "reply_authorization_checked") {
		return nil
	}
	return &ReplyAuthorizationDecision{
		Enforced: true, Allowed: true,
		AccountID:          replyMetadataUint(hub.Extra, "reply_authorization_account_id"),
		AgentID:            replyMetadataUint(hub.Extra, "reply_authorization_agent_id"),
		PolicyVersion:      replyMetadataUint(hub.Extra, "reply_authorization_policy_version"),
		GrantID:            replyMetadataUint(hub.Extra, "reply_authorization_grant_id"),
		GrantVersion:       replyMetadataUint(hub.Extra, "reply_authorization_grant_version"),
		ClarificationKey:   replyMetadataString(hub.Extra, "reply_authorization_clarification_key"),
		NeedsClarification: replyMetadataBool(hub.Extra, "reply_authorization_clarification"),
	}
}

func (s *WebhookService) acquireReplySemaphore(ctx context.Context, timeout time.Duration, replyReason string, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub) bool {
	select {
	case s.replySem <- struct{}{}:
		return true
	case <-time.After(timeout):
		logger.Ctx(ctx).Error().
			Str("channel", string(channel)).
			Str("account_id", accountID).
			Str("event_id", p.EventID).
			Dur("timeout", timeout).
			Int("sem_capacity", cap(s.replySem)).
			Str("trigger_reason", replyReason).
			Msg("[Webhook] runAIGeneration replySem 满 / 阻塞超时 — 已转持久补偿重试，避免 goroutine 堆积 OOM")
		s.scheduleAIReplyRecovery(ctx, channel, accountID, hubMsg, aiReplyRecoveryReasonSemaphore)
		return false
	case <-ctx.Done():
		logger.Ctx(ctx).Warn().
			Str("channel", string(channel)).
			Str("event_id", p.EventID).
			Msg("[Webhook] runAIGeneration ctx 取消，已转持久补偿重试")
		s.scheduleAIReplyRecovery(ctx, channel, accountID, hubMsg, aiReplyRecoveryReasonContextCancel)
		return false
	}
}

func (s *WebhookService) runAIGeneration(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, hubMsg *model.MessageHub, in *IncomingContext, agentCtx *AgentContext) {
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

	if replyBatch := replyMessageBatchClaimFromContext(ctx); replyBatch != nil {
		releaseCtx := tenant.BackgroundWithTenant(ctx)
		stopHeartbeat := replyBatch.startLeaseHeartbeat(releaseCtx)
		defer stopHeartbeat()
		defer func() {
			if err := replyBatch.release(releaseCtx); err != nil {
				logger.Ctx(ctx).Warn().Err(err).Str("event_id", p.EventID).Msg("[Webhook] release reply message batch after AI generation without canonical persistence")
			}
		}()
	}

	if hubMsg != nil && hubMsg.ConversationID != "" {
		convID := hubMsg.ConversationID
		ingress := s.ingressSvc
		defer func() {
			if ingress != nil {
				ingress.ReleaseAIProcessingFlag(tenant.BackgroundWithTenant(ctx), convID, repository.MessageHubConversationScope{Platform: string(channel), AccountID: accountID})
			}
		}()
	}
	expectedAgentID := uint(0)
	if agentCtx != nil {
		expectedAgentID = agentCtx.AgentID
	}
	ctx, agentCtx, allowed := s.verifyReplyAgent(ctx, channel, accountID, p, hubMsg, expectedAgentID)
	if !allowed {
		return
	}

	timeout := replySemTimeout()
	replyReason := "normal"
	if meta := extractTelegramReplyMetaFromCtx(ctx); meta != nil && meta.TriggerReason == "opportunity" {
		timeout = opportunityReplySemTimeout
		replyReason = "opportunity"
	}
	if !s.acquireReplySemaphore(ctx, timeout, replyReason, channel, accountID, p, hubMsg) {
		return
	}
	defer func() { <-s.replySem }()
	ctx, agentCtx, allowed = s.verifyReplyAgent(ctx, channel, accountID, p, hubMsg, agentCtx.AgentID)
	if !allowed {
		return
	}

	parentCtx := context.WithoutCancel(ctx)
	if c := tracing.CarrierFromContext(ctx); c != nil {
		parentCtx = tracing.WithCarrier(parentCtx, c)
	} else if parentTraceID := trace.TraceIDFromContext(ctx); parentTraceID != "" {
		parentCtx = trace.NewContextWithTraceID(parentCtx, parentTraceID)
	}

	aiTimeout := webhookAITimeoutSeconds(ctx)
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

	var result *HandleResult
	var err error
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
	if replyMetadataBool(hubMsg.Extra, "reply_authorization_clarification") {
		priorResult := result
		result = &HandleResult{HandlerType: model.HandlerTypeAI, AIReplied: true, Reply: replyMetadataString(hubMsg.Extra, "reply_authorization_clarification_text")}
		if priorResult != nil {
			result.SessionID = priorResult.SessionID
		}
		err = nil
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
	ctx, agentCtx, allowed = s.verifyReplyAgent(ctx, channel, accountID, p, hubMsg, agentCtx.AgentID)
	if !allowed {
		return
	}
	s.deliverAIResult(ctx, webhookReplyRequest{
		channel: channel, accountID: accountID, payload: p, hub: hubMsg,
		incoming: in, agent: agentCtx,
	}, result, s.smartOrchestrator.HandleIncomingWithAgent)
}

const defaultReplySemTimeout = 5 * time.Second

const opportunityReplySemTimeout = 30 * time.Second

var replySemTimeoutProvider = func() time.Duration { return defaultReplySemTimeout }

func SetReplySemTimeoutProvider(fn func() time.Duration) {
	if fn != nil {
		replySemTimeoutProvider = fn
	}
}

func replySemTimeout() time.Duration {
	if d := replySemTimeoutProvider(); d > 0 {
		return d
	}
	return defaultReplySemTimeout
}
