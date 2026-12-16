package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
)

var leakedHubReplyPrefix = regexp.MustCompile(`^\[hub:[^\]]+\]\s*\S{1,30}\s*[：:]\s*`)
var leakedHubReplyTokenPrefix = regexp.MustCompile(`^\[hub:[^\]]+\]\s*`)
var leakedBareHubReplyPrefix = regexp.MustCompile(`^\d{5,}\]\s*\d{1,10}\s*[：:]\s*`)
var leakedDanglingHubIDPrefix = regexp.MustCompile(`^\d{5,}\]\s*`)

func sanitizeOutboundReply(reply string) string {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return reply
	}
	cleaned := leakedHubReplyPrefix.ReplaceAllString(trimmed, "")
	cleaned = leakedHubReplyTokenPrefix.ReplaceAllString(cleaned, "")
	cleaned = leakedBareHubReplyPrefix.ReplaceAllString(cleaned, "")
	cleaned = leakedDanglingHubIDPrefix.ReplaceAllString(cleaned, "")
	if cleaned == trimmed {
		return reply
	}
	return strings.TrimSpace(cleaned)
}

type webhookReplyRequest struct {
	channel   WebhookChannel
	accountID string
	payload   *ParsedPayload
	hub       *model.MessageHub
	incoming  *IncomingContext
	agent     *AgentContext
}

type terminalReplyRecoveryResolver interface {
	MarkOriginDelivered(ctx context.Context, platform, accountID, conversationID, originKey string, now time.Time) (int64, error)
}

func (s *WebhookService) resolveTerminalAIReply(ctx context.Context, req webhookReplyRequest, outcome string) {
	if claim := replyMessageBatchClaimFromContext(ctx); claim != nil {
		if err := claim.skip(tenant.BackgroundWithTenant(ctx)); err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("outcome", outcome).Msg("[Webhook] 关闭已终态回复批次失败")
		}
	}
	if s == nil || s.ingressSvc == nil {
		return
	}
	resolver, ok := s.ingressSvc.replyRecovery.(terminalReplyRecoveryResolver)
	if !ok {
		return
	}
	var platform, accountID, conversationID, originKey string
	if req.hub != nil {
		platform = req.hub.Platform
		accountID = req.hub.AccountID
		conversationID = req.hub.ConversationID
		originKey = req.hub.MsgID
	}
	if strings.TrimSpace(platform) == "" {
		platform = string(req.channel)
	}
	if strings.TrimSpace(accountID) == "" {
		accountID = req.accountID
	}
	if strings.TrimSpace(originKey) == "" && req.payload != nil {
		originKey = req.payload.EventID
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" ||
		strings.TrimSpace(conversationID) == "" || strings.TrimSpace(originKey) == "" {
		return
	}
	closed, err := resolver.MarkOriginDelivered(tenant.BackgroundWithTenant(ctx), platform, accountID, conversationID, originKey, time.Now())
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("outcome", outcome).Str("conv_id", conversationID).Msg("[Webhook] 标记回复补偿终态失败")
		return
	}
	if closed > 0 {
		logger.Ctx(ctx).Info().Str("outcome", outcome).Str("conv_id", conversationID).Int64("closed", closed).Msg("[Webhook] 回复补偿已收口")
	}
}

type webhookResultGenerator func(context.Context, *IncomingContext, *AgentContext) (*HandleResult, error)

func (s *WebhookService) deliverAIResult(
	ctx context.Context,
	req webhookReplyRequest,
	result *HandleResult,
	generate webhookResultGenerator,
) {
	for attempt := 0; attempt < 2; attempt++ {
		ctx = tracing.WithCarrier(ctx, tracing.CarrierFromContext(ctx).WithAnswerAttempt(attempt+1))
		decisionStarted := time.Now()
		var evidence outboundEvidence
		recordDecision := func(outcome, status string, accepted bool, decisionErr error) {
			completed := time.Now()
			tracing.RecordNode(ctx, tracing.NodeSpan{Node: tracing.NodeAIResult, Status: status,
				StartedAt: &decisionStarted, CompletedAt: &completed, DurationMeasured: true,
				DurationMs: completed.Sub(decisionStarted).Milliseconds(), Error: tracing.ErrStr(decisionErr),
				Output: map[string]any{"outcome": outcome, "send_accepted": accepted, "enqueued": evidence.enqueued,
					"quiet_hours_deferred": evidence.quietHoursDeferred, "platform_delivery_confirmed": false},
				Expected: "每次生成都明确安全出口；决策与平台交付分离"})
		}
		if result == nil {
			recordDecision("nil_result", tracing.StatusAbnormal, false, nil)
			logger.Ctx(ctx).Error().Int("answer_attempt", attempt+1).
				Str("event_id", req.payload.EventID).Msg("AI result exit: nil decision; no outbound")
			return
		}
		if req.agent != nil {
			policyCtx, policyErr := s.accountReplyContext(ctx, webhookMessagePolicyScope(req.channel, req.accountID, req.payload, req.hub))
			if policyErr != nil {
				recordDecision("reply_policy_blocked", tracing.StatusSkipped, false, policyErr)
				logger.Ctx(ctx).Info().Err(policyErr).Int("answer_attempt", attempt+1).
					Str("event_id", req.payload.EventID).Msg("AI result exit: reply policy no longer permits delivery")
				return
			}
			policy, policyPresent := policyCtx.Value(accountReplyContextKey{}).(accountReplyPolicy)
			if !policyPresent || !policy.decision.Enabled || policy.decision.AgentID != req.agent.AgentID {
				recordDecision("reply_policy_changed", tracing.StatusSkipped, false, ErrChannelIdentityInvalid)
				logger.Ctx(ctx).Info().Int("answer_attempt", attempt+1).
					Uint("expected_agent_id", req.agent.AgentID).Uint("current_agent_id", policy.decision.AgentID).
					Str("event_id", req.payload.EventID).Msg("AI result exit: canonical reply agent changed")
				return
			}
			ctx = policyCtx
		}
		if result.Reply != "" {
			result.Reply = sanitizeOutboundReply(result.Reply)
		}
		groupReply := (req.incoming != nil && req.incoming.IsGroup) || (req.hub != nil && req.hub.IsGroup)
		var groupView *agentcontext.AgentConversationContext
		currentSenderID := ""
		if req.incoming != nil {
			groupView, currentSenderID = req.incoming.ContextView, req.incoming.SenderID
		}
		isGroupBlocked := result.GroupReplyBlocked
		groupReasons := result.GroupReplyReasons
		if !isGroupBlocked {
			if decision := CheckGroupReplyGate(groupReply, groupView, currentSenderID, result.Reply); !decision.Allowed {
				isGroupBlocked, groupReasons = true, decision.Reasons
				result.GroupReplyBlocked, result.GroupReplyReasons = true, decision.Reasons
				result.AIReplied, result.Reply = false, ""
			}
		}
		if isGroupBlocked {
			if dErr := markIncomingDisposition(ctx, s.dispositionSvc, req.incoming, DispositionTransition{
				Status: model.ConversationDispositionSkipped, Reason: strings.Join(groupReasons, ","),
			}); dErr != nil {
				logger.Ctx(ctx).Warn().Err(dErr).Msg("群回复拦截后处置台账更新失败")
			}
			recordDecision("group_privacy_blocked", tracing.StatusSkipped, false, nil)
			s.resolveTerminalAIReply(ctx, req, "group_privacy_blocked")
			logger.Ctx(ctx).Info().Int("answer_attempt", attempt+1).
				Str("session_id", result.SessionID).
				Str("conv_id", req.hub.ConversationID).
				Strs("reasons", groupReasons).
				Msg("[Webhook] 群回复未通过 audience/隐私硬门——不发送")
			return
		}
		if s.replyAuthorization != nil && req.hub != nil && result.AIReplied {
			if err := s.replyAuthorization.ValidateReplyOutput(ctx, req.hub, result.Reply); err != nil {
				recordDecision("reply_scope_blocked", tracing.StatusSkipped, false, err)
				return
			}
		}

		outCtx := HandleResultToContext(ctx, result)
		if req.agent != nil && req.agent.AgentCode != "" {
			outCtx = AgentIDToContext(outCtx, req.agent.AgentCode)
		}
		if result.Transferred || result.HandlerType == model.HandlerTypeHuman {
			logger.Ctx(ctx).Info().Int("answer_attempt", attempt+1).
				Str("session_id", result.SessionID).Str("reason", result.TransferReason).
				Bool("has_transfer_notice", strings.TrimSpace(result.TransferNotice) != "").
				Msg("transferred to human")
			if result.Transferred && strings.TrimSpace(result.TransferNotice) != "" {
				accepted, noticeErr := s.sendOutboundWithEvidence(outCtx, req.channel, req.accountID, req.payload, result.TransferNotice, req.hub, nil, nil, &evidence)
				status := tracing.StatusOk
				if noticeErr != nil || !accepted {
					status = tracing.StatusAbnormal
				}
				recordDecision("handoff_notice", status, accepted, noticeErr)
				if accepted && noticeErr == nil {
					s.resolveTerminalAIReply(ctx, req, "handoff_notice")
				}
			} else {
				recordDecision("handoff", tracing.StatusSkipped, false, nil)
				s.resolveTerminalAIReply(ctx, req, "handoff")
			}
			return
		}
		if strings.EqualFold(strings.TrimSpace(result.Reply), "NO_REPLY") {
			_ = markIncomingDisposition(ctx, s.dispositionSvc, req.incoming, DispositionTransition{
				Status: model.ConversationDispositionSkipped, Reason: "no_reply",
			})
			recordDecision("no_reply", tracing.StatusSkipped, false, nil)
			s.resolveTerminalAIReply(ctx, req, "no_reply")
			logger.Ctx(ctx).Info().Int("answer_attempt", attempt+1).
				Str("channel", string(req.channel)).Str("conv_id", req.hub.ConversationID).
				Msg("[Webhook] LLM 判定本轮无需回复（NO_REPLY）——不发送不落库")
			return
		}
		if !result.AIReplied || (strings.TrimSpace(result.Reply) == "" && len(result.Cards) == 0) {
			_ = markIncomingDisposition(ctx, s.dispositionSvc, req.incoming, DispositionTransition{
				Status: model.ConversationDispositionSkipped, Reason: "no_answer",
			})
			recordDecision("no_answer", tracing.StatusSkipped, false, nil)
			s.resolveTerminalAIReply(ctx, req, "no_answer")
			logger.Ctx(ctx).Info().Int("answer_attempt", attempt+1).
				Str("session_id", result.SessionID).Str("handler", string(result.HandlerType)).Msg("no outbound")
			return
		}
		locked, lockErr := s.ingressSvc.ConfirmHumanLockBeforeSend(ctx, result.SessionID)
		if locked || lockErr != nil {
			outcome, status := "human_locked", tracing.StatusSkipped
			if lockErr != nil {
				outcome, status = "lock_unconfirmed", tracing.StatusAbnormal
			}
			recordDecision(outcome, status, false, lockErr)
			if locked {
				s.resolveTerminalAIReply(ctx, req, "human_locked")
			}
			logger.Ctx(ctx).Warn().Err(lockErr).Int("answer_attempt", attempt+1).
				Str("session_id", result.SessionID).Str("event_id", req.payload.EventID).
				Msg("发送前复核：会话已被人工接管或锁不可确认，AI 回复静默放弃（防抢答）")
			return
		}
		sent, sendErr := s.sendOutboundWithEvidence(outCtx, req.channel, req.accountID, req.payload, result.Reply, req.hub, result.Cards, nil, &evidence)
		isDuplicate := !sent && sendErr != nil && strings.Contains(sendErr.Error(), "duplicate reply")
		outcome, status := "answer_accepted", tracing.StatusOk
		if !sent || sendErr != nil {
			outcome, status = "send_failed", tracing.StatusAbnormal
		}
		if isDuplicate {
			outcome = "duplicate_reply"
		}
		recordDecision(outcome, status, sent, sendErr)
		if sent && sendErr == nil {
			_ = markIncomingDisposition(ctx, s.dispositionSvc, req.incoming, DispositionTransition{
				Status: model.ConversationDispositionProcessing, Reason: "delivery_accepted",
			})
			s.resolveTerminalAIReply(ctx, req, "delivery_accepted")
		}
		if !isDuplicate || attempt > 0 || generate == nil || req.incoming == nil {
			return
		}
		logger.Ctx(ctx).Info().Str("channel", string(req.channel)).Str("conv_id", req.hub.ConversationID).
			Msg("[Webhook] FAQ 答案重复——禁用 fastpath 重生成一次，仍走同一安全出口")
		in := *req.incoming
		in.NoFastpath = true
		var generateErr error
		rerunCtx := tracing.WithCarrier(ctx, tracing.CarrierFromContext(ctx).WithAnswerAttempt(attempt+2))
		rerunSpan := tracing.Start(rerunCtx, tracing.NodeAIDispatch).
			Input(map[string]any{"regenerated": true, "event_id": req.payload.EventID}).
			Expected("一次重生成后仍走相同安全结果出口")
		result, generateErr = generate(rerunCtx, &in, req.agent)
		output := map[string]any{"generated": result != nil, "ai_failed": generateErr != nil}
		if result != nil {
			output["ai_replied"], output["transferred"] = result.AIReplied, result.Transferred
			output["reply_len"], output["handler_type"] = len(result.Reply), result.HandlerType
			output["no_reply"] = strings.EqualFold(strings.TrimSpace(result.Reply), "NO_REPLY")
		}
		rerunSpan.End(output, generateErr)
		if generateErr != nil {
			failedAt := time.Now()
			tracing.RecordNode(rerunCtx, tracing.NodeSpan{Node: tracing.NodeAIResult, Status: tracing.StatusAbnormal,
				StartedAt: &failedAt, CompletedAt: &failedAt, DurationMeasured: true, Error: tracing.ErrStr(generateErr),
				Output: map[string]any{"outcome": "generation_failed", "send_accepted": false, "enqueued": false, "quiet_hours_deferred": false, "platform_delivery_confirmed": false}})
			logger.Ctx(ctx).Error().Err(generateErr).Int("answer_attempt", attempt+2).
				Str("event_id", req.payload.EventID).Msg("AI result exit: regeneration failed; duplicate audit retained")
			return
		}
	}
}
