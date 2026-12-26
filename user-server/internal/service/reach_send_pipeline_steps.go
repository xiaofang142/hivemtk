package service

// reach_send_pipeline_steps.go 发送流水线编排与步骤实现：
// Send 主流程、permission（含 DNC 与静默时段守卫）、rate_limit、retry（指数退避）、
// fallback、audit、cost、journey、send 各步骤。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/utils/logger"
)

func (p *defaultSendPipeline) Send(ctx context.Context, req *ReachSendRequest) *SendResponse {
	if req == nil {
		return &SendResponse{Error: ErrSendPermissionDenied.Error(), DeliveryState: "rejected"}
	}
	if req.Channel == "" || req.GroupCode == "" {
		return &SendResponse{Error: "reach send request missing channel or group_code", DeliveryState: "rejected"}
	}
	// 测试模式在接触生产适配器、费用和配额之前终结。
	if req.DryRun || req.Metadata["dry_run"] == "true" {
		return &SendResponse{Success: true, DryRun: true, DeliveryState: "simulated", GroupCode: req.GroupCode, PrimaryChannel: req.Channel}
	}
	LogComplianceReminder(ctx, req.Channel, req.RecipientID)

	start := time.Now()
	resp := &SendResponse{
		PrimaryChannel: req.Channel,
		GroupCode:      req.GroupCode,
		AccountID:      req.AccountID,
		StepResults:    []SendStepLog{},
	}

	// D05：意图级配额预占。只有调用方显式给了 action_intent_id 才参与——
	// 没有幂等键就无法区分重试与新动作，预占账会失真。预占失败（超限/冲突）
	// 一律拒发并留原因；成功后按结局结算：成功 commit、确定失败 release、
	// 可重试/延后保持 reserved（重试复用同一预占）。
	intentID := ""
	quotaToken := ""
	if p.config.QuotaReserver != nil && p.config.QuotaScopesFn != nil && req != nil {
		if v, ok := req.Metadata["action_intent_id"]; ok && v != "" {
			intentID = v
			token, _, err := p.config.QuotaReserver.ReserveIntent(ctx, intentID, ReachPayloadHash(req), p.config.QuotaScopesFn(ctx, req))
			if err != nil {
				resp.Success = false
				resp.Error = fmt.Sprintf("%s: %v", ErrSendQuotaDenied.Error(), err)
				resp.DurationMs = time.Since(start).Milliseconds()
				resp.SentAt = time.Now()
				if p.config.AuditLogger != nil {
					p.config.AuditLogger.LogSend(ctx, req, resp)
				}
				return resp
			}
			quotaToken = token
			defer p.settleQuota(ctx, req, resp, intentID, quotaToken)
		}
	}

	// FA-REACH-01：统一强制闸口在配置化步骤之外恒跑一次。Steps 只配 send 也不能裁掉它。
	// 判定失败一律零外发（adapter 在后面的步骤里，此时还没走到）。
	if p.config.MandatoryGate != nil {
		if err := p.config.MandatoryGate(ctx, req); err != nil {
			resp.Success = false
			resp.Err = err
			resp.Error = err.Error()
			resp.DurationMs = time.Since(start).Milliseconds()
			resp.SentAt = time.Now()
			if p.config.AuditLogger != nil {
				p.config.AuditLogger.LogSend(ctx, req, resp)
			}
			return resp
		}
	}

	stepFuncs := map[string]func(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog{
		SendStepPermission:       p.runPermission,
		SendStepCompliancePolicy: p.runCompliancePolicy,
		SendStepRateLimit:        p.runRateLimit,
		SendStepRetry:            p.runRetry,
		SendStepFallback:         p.runFallback,
		SendStepAudit:            p.runAudit,
		SendStepCost:             p.runCost,
		SendStepJourney:          p.runJourney,
		SendStepSend:             p.runSend,
	}

	for _, step := range p.config.Steps {
		fn, ok := stepFuncs[step]
		if !ok {
			continue
		}
		log := fn(ctx, req, resp)
		resp.StepResults = append(resp.StepResults, log)

		if resp.Deferred {
			resp.Success = true
			resp.Error = ""
			resp.DurationMs = time.Since(start).Milliseconds()
			resp.SentAt = time.Now()
			return resp
		}
		if !log.Success && !log.Skipped {
			resp.Success = false
			resp.Error = log.Error
			resp.DurationMs = time.Since(start).Milliseconds()
			resp.SentAt = time.Now()
			if p.config.AuditLogger != nil {
				p.config.AuditLogger.LogSend(ctx, req, resp)
			}
			return resp
		}
	}

	resp.Success = true
	resp.DurationMs = time.Since(start).Milliseconds()
	resp.SentAt = time.Now()
	// E1：只有真正委派成功才计当日触达次数。
	// 放在这里而不是判定处：被策略拒绝的请求不能烧掉配额（否则连续几次拒发之后，
	// 该客户当天再也发不出去——拒发自己把自己锁死）。
	if p.config.CompliancePolicy != nil {
		p.config.CompliancePolicy.RecordSent(ctx, req)
	}
	if p.config.AuditLogger != nil {
		p.config.AuditLogger.LogSend(ctx, req, resp)
	}
	return resp
}

// settleQuota D05 结算：按发送结局处置预占额。
//   - Deferred（进延迟队列）：保持 reserved（FA-08：尚未发送不得提前 commit——
//     提前提交后撤回同意/确定失败都不能返额；真实发送由队列重发带同一 intent
//     走 Success 路径恰好 commit 一次）；
//   - Success：commit（幂等，重复回执不重复计数）；
//   - 失败：按渠道错误分类——可重试（network/429/5xx）保持 reserved 等重试复用；
//     不可重试（授权失效/参数错）= 确定未发送，release 返还额度。
//   - 分类不出来（unknown 类）→ MarkUnknown：额度保留待人工核对，不自动返还。
func (p *defaultSendPipeline) settleQuota(ctx context.Context, req *ReachSendRequest, resp *SendResponse, intentID, token string) {
	if intentID == "" || p.config.QuotaReserver == nil {
		return
	}
	var err error
	switch {
	case resp.Deferred:
		// FA-08：入队≠发送。保持 reserved，返额通道留给取消/撤回/耗尽失败。
		return
	case resp.OutcomeUnknown:
		err = p.config.QuotaReserver.MarkUnknownIntent(ctx, intentID, token)
	case resp.Success:
		err = p.config.QuotaReserver.CommitIntent(ctx, intentID, token)
	case resp.ActualAttempts == 0:
		err = p.config.QuotaReserver.ReleaseIntent(ctx, intentID, token)
	default:
		ce := AsChannelError(resp.sendError)
		if ce != nil && ce.Retryable {
			return // 保持 reserved：重试复用同一预占
		}
		if ce == nil {
			err = p.config.QuotaReserver.MarkUnknownIntent(ctx, intentID, token)
		} else {
			err = p.config.QuotaReserver.ReleaseIntent(ctx, intentID, token)
		}
	}
	if err != nil {
		logger.Warnf("[QUOTA] 预占结算失败 intent=%s err=%v", intentID, err)
	}
}

func (p *defaultSendPipeline) runPermission(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepPermission, StartedAt: start}
	if p.config.PermissionChecker != nil {
		if err := p.config.PermissionChecker.CheckSendPermission(ctx, req); err != nil {
			log.Success = false
			log.Error = err.Error()
			log.EndedAt = time.Now()
			log.DurationMs = time.Since(start).Milliseconds()
			return log
		}
	}

	// D04：主动外发的退订检查优先走故障显式通道——状态查不清就拒发
	//（fail-closed），留原因码；未配 strict 时退回旧 fail-open。
	if oneID := permissionOneID(req); oneID != "" && (p.config.DoNotContact != nil || p.config.DoNotContactStrict != nil) {
		blocked := false
		if p.config.DoNotContactStrict != nil {
			b, err := p.config.DoNotContactStrict.IsBlockedStrict(ctx, oneID, req.Channel)
			if err != nil {
				log.Success = false
				log.Error = ErrSendDoNotContactUnavailable.Error()
				log.Output = []any{map[string]any{"reason": "dnc_unavailable_fail_closed"}}
				logger.Warnf("[DNC] pipeline 拒发 customer=%s channel=%s（退订状态查询失败，fail-closed）: %v", oneID, req.Channel, err)
				log.EndedAt = time.Now()
				log.DurationMs = time.Since(start).Milliseconds()
				return log
			}
			blocked = b
		} else {
			blocked = p.config.DoNotContact.IsBlocked(ctx, oneID, req.Channel)
		}
		if blocked {
			log.Success = false
			log.Error = ErrSendDoNotContact.Error()
			logger.Warnf("[DNC] pipeline 跳过发送 customer=%s channel=%s（命中全局退订标志位）", oneID, req.Channel)
			log.EndedAt = time.Now()
			log.DurationMs = time.Since(start).Milliseconds()
			return log
		}
	}

	if p.config.RequireScopedConsent && permissionOneID(req) == "" {
		log.Error = ErrSendConsentRequired.Error()
		return log
	}
	// D04：同意闸（独立于 DNC 配置）。撤回即生效（含延迟队列重发前）；
	// paused 按延后处理；missing 按模式处理；查询故障始终拒发。
	if oneID := permissionOneID(req); oneID != "" {
		if terminated := p.checkSendConsent(ctx, req, resp, &log, oneID); terminated {
			log.EndedAt = time.Now()
			log.DurationMs = time.Since(start).Milliseconds()
			return log
		}
	}

	deferred, qhErr := p.checkQuietHours(ctx, req, resp)
	if qhErr != nil {
		// 命中窗口却没有可用的派发器：不许继续发送（绕过静默守卫），也不许回执「已延后」。
		log.Success = false
		log.Error = qhErr.Error()
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
		return log
	}
	if deferred {
		log.Success = true
		log.Skipped = true
		log.Output = []any{map[string]any{
			"deferred": true,
			"send_at":  resp.DeferredAt.Format(time.RFC3339),
			"reason":   ErrSendQuietHoursDeferred.Error(),
		}}
	} else {
		log.Success = true
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

// permissionOneID 发送前置检查用的客户归一键：metadata.one_id 优先，退回 CustomerID。
func permissionOneID(req *ReachSendRequest) string {
	if req == nil {
		return ""
	}
	if v, ok := req.Metadata["one_id"]; ok && v != "" {
		return v
	}
	return req.CustomerID
}

// checkSendConsent D04 同意闸。
// 返回 true 表示本次请求已被 consent 闸终结（拒绝/延后），调用方应立即返回该 step log。
func (p *defaultSendPipeline) checkSendConsent(ctx context.Context, req *ReachSendRequest, resp *SendResponse, log *SendStepLog, oneID string) bool {
	checker := p.config.ConsentChecker
	if checker == nil {
		if p.config.RequireScopedConsent {
			log.Error = ErrSendConsentUnavailable.Error()
			return true
		}
		return false
	}
	purpose := ReachSendPurpose(req)
	var dec ConsentDecision
	if p.config.RequireScopedConsent {
		scoped, ok := checker.(ScopedConsentChecker)
		if !ok {
			log.Error = ErrSendConsentUnavailable.Error()
			return true
		}
		dec = scoped.CheckScopedSendConsent(ctx, oneID, purpose, req.Channel, req.Metadata["brand"])
	} else {
		dec = checker.CheckSendConsent(ctx, oneID, purpose, req.Channel)
	}
	switch dec.Status {
	case ConsentStatusRevoked:
		// 撤回即生效：metadata 自述 consent=true 也压不过真实撤回事实。
		log.Success = false
		log.Error = ErrSendConsentRevoked.Error()
		log.Output = []any{map[string]any{"reason": ConsentReasonRevoked, "purpose": purpose}}
		logger.Warnf("[CONSENT] pipeline 拒发 customer=%s channel=%s purpose=%s（已撤回同意，metadata 自述不构成授权）", oneID, req.Channel, purpose)
		return true
	case ConsentStatusPaused:
		// 暂停 = 持久延后：恢复时刻明确则延到该点，否则顺延到静默窗口放开。
		// 与 R-4/E1 走同一个入队口径：只接受配置的或**已启动**的派发队列，
		// 入队失败（含队列未启动）一律按拒绝处理，不回执「已延后」。
		sendAt := time.Now().Add(time.Minute)
		if dec.PausedUntil != nil {
			sendAt = *dec.PausedUntil
		}
		if p.deferSend(ctx, req, resp, p.resolveQuietHoursDeferrer(), sendAt, "[D04] consent paused") {
			log.Success = true
			log.Skipped = true
			log.Output = []any{map[string]any{"deferred": true, "send_at": sendAt.Format(time.RFC3339), "reason": ConsentReasonPaused}}
			return true
		}
		// 延迟队列不可用：按拒绝处理（与 deferSend 的入队失败口径一致）
		log.Success = false
		log.Error = "consent: preference paused and defer unavailable"
		log.Output = []any{map[string]any{"reason": ConsentReasonPaused}}
		return true
	case ConsentStatusMissing:
		if p.config.ConsentMode == ConsentModeEnforce || p.config.RequireScopedConsent {
			log.Success = false
			log.Error = ErrSendConsentRequired.Error()
			log.Output = []any{map[string]any{"reason": ConsentReasonMissing, "purpose": purpose}}
			logger.Warnf("[CONSENT] pipeline 拒发 customer=%s channel=%s purpose=%s（enforce 模式无可信同意凭据）", oneID, req.Channel, purpose)
			return true
		}
		// revocation_only：无凭据放行，但 metadata 自述只能标 legacy_assertion 留痕。
		log.Success = true
		note := map[string]any{"reason": ConsentReasonMissing, "purpose": purpose}
		if metadataOptIn(req.Metadata) {
			note["metadata_opt_in"] = ConsentReasonLegacyAssertion
		}
		log.Output = []any{note}
		return false
	case ConsentStatusGranted:
		log.Success = true
		return false
	default:
		// unavailable 或未识别的判定都不能成为授权；只保留稳定原因码，避免泄露底层错误。
		reason := ConsentReasonUnavailable
		if dec.Status == ConsentStatusUnavailable {
			switch dec.Reason {
			case ConsentReasonEventUnavailable, ConsentReasonPreferenceUnavailable, ConsentReasonIdentityUnavailable:
				reason = dec.Reason
			}
		}
		log.Success = false
		log.Error = ErrSendConsentUnavailable.Error() + ": " + reason
		log.Output = []any{map[string]any{
			"status": ConsentStatusUnavailable, "reason": reason, "purpose": purpose, "retryable": true,
		}}
		return true
	}
}

// resolveQuietHoursDeferrer 返回本次可用的延迟入队器。
//
// 配置里显式给了入队器就信它（装配层负责 Start）；没有配置时只接受**已启动**的
// 全局进程内队列——未启动的队列只有 Defer 没有派发协程，收下消息再回执
// Deferred=true 就是「回执成功但永不发送」（S098 F-S098-01）。
// 两者都不可用返回 nil，调用方必须按拒发处理。
func (p *defaultSendPipeline) resolveQuietHoursDeferrer() SendQuietHoursDeferrer {
	if d := p.config.QuietHoursDeferrer; d != nil {
		return d
	}
	if gq := GetGlobalQuietHoursQueue(); gq.Running() {
		return gq
	}
	return nil
}

// checkQuietHours 返回 (是否已延后, 错误)。错误只用于「命中窗口但无可用入队器/入队失败」，
// 调用方必须据此拒发——这既不能回执成已延后，也不能当作没命中窗口直接放行。
func (p *defaultSendPipeline) checkQuietHours(ctx context.Context, req *ReachSendRequest, resp *SendResponse) (bool, error) {
	if !p.config.QuietHoursEnabled || req.Channel == "sms" {
		return false, nil
	}
	// D02：延迟队列 worker 的重发带豁免标记——这条消息已经等到窗口放开才重发，
	// 再判延会让它永远在队列里自旋。
	if quietHoursBypassed(ctx) {
		return false, nil
	}
	now := time.Now()
	if p.config.QuietHoursClock != nil {
		now = p.config.QuietHoursClock()
	}
	// J-12（选项③）：静默窗口按收件客户时区判定（metadata > 档案 > cstZone 回退）。
	zone := resolveCustomerZone(ctx, &p.config, req)
	if !inQuietHoursWindow(now, reachQuietHoursStart(ctx), reachQuietHoursEnd(ctx), zone) {
		return false, nil
	}
	deferrer := p.resolveQuietHoursDeferrer()
	sendAt := nextQuietHoursRelease(now, reachQuietHoursEnd(ctx), zone)
	if !p.deferSend(ctx, req, resp, deferrer, sendAt, "[R-4] quiet hours") {
		return false, ErrSendQuietHoursUnavailable
	}
	return true, nil
}

// deferSend 把一条消息放进延迟队列并标记 resp.Deferred。
//
// 抽成公共函数是因为现在有两个来源会延后同一条消息：全局静默时段（R-4）与
// 地区合规静默窗口（E1）。两处各写一遍入队逻辑，早晚会出现「一处失败按拒绝、
// 另一处失败按成功」的分歧——而这条分歧的后果是消息丢了却回执成功。
//
// 入队失败一律按拒绝处理：延迟队列不可用时把消息当"已延后"是静默丢消息。
func (p *defaultSendPipeline) deferSend(ctx context.Context, req *ReachSendRequest, resp *SendResponse, deferrer SendQuietHoursDeferrer, sendAt time.Time, cause string) bool {
	if deferrer == nil {
		logger.Errorf("%s 延迟入队器不可用，按拒绝处理 channel=%s recipient=%s", cause, req.Channel, req.RecipientID)
		resp.Deferred = false
		return false
	}
	if err := deferrer.Defer(ctx, req, sendAt); err != nil {
		logger.Errorf("%s 延迟入队失败，按拒绝处理 channel=%s recipient=%s: %v",
			cause, req.Channel, req.RecipientID, err)
		resp.Deferred = false
		return false
	}
	resp.Deferred = true
	resp.DeferredAt = sendAt
	return true
}

// runCompliancePolicy E1：地区×行业合规策略判定。
//
// 三种结局：
//   - 判定器未装配（nil）      ⇒ skipped，Success=true（默认路径，零行为变更）
//   - 策略判 allow            ⇒ Success=true，把 region/industry/policy_scope 打进 Output
//     （排障要能回答"这次按哪条规则放行的"，D2 可观测性的最小切片）
//   - 策略判 deny             ⇒ Success=false，Error 带原因码（终态，不重试）
//   - 策略判 defer（静默窗口）  ⇒ 复用 R-4 的延迟队列，resp.Deferred=true
func (p *defaultSendPipeline) runCompliancePolicy(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepCompliancePolicy, StartedAt: start}
	defer func() {
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
	}()

	if p.config.CompliancePolicy == nil {
		log.Skipped = true
		log.Success = true
		return log
	}

	// D02：延迟队列 worker 的重发带豁免标记，合规静默窗口同样不再判延（防自旋）。
	if quietHoursBypassed(ctx) {
		log.Skipped = true
		log.Success = true
		return log
	}

	decision := p.config.CompliancePolicy.Evaluate(ctx, req)
	recordComplianceDecision(ctx, req, decision)

	if decision.Deferred {
		// 静默窗整条管线停用（reach.quiet_hours_disabled=true）时，合规判定的
		// 「等到窗口放开」不再适用：没有可依赖的延迟派发器就不该把消息扣下。
		// 直接按放行继续走发送——绝不能塞进未启动的队列再回执 Deferred=true
		// （那是「回执成功但消息永远不发」，S098 F-S098-01）。
		if !p.config.QuietHoursEnabled {
			log.Success = true
			log.Skipped = true
			log.Output = []any{map[string]any{
				"deferred":             false,
				"sent_immediately":     true,
				"quiet_hours_disabled": true,
				"send_at":              decision.SendAt.Format(time.RFC3339),
				"reason":               decision.Reason,
				"region":               decision.Region,
				"industry":             decision.Industry,
				"policy_scope":         decision.PolicyScope,
			}}
			logger.Warnf("[E1] 静默窗已整条停用（quiet_hours_disabled=true）⇒ 合规延后判定改为立即发送 channel=%s region=%s industry=%s reason=%s",
				req.Channel, decision.Region, decision.Industry, decision.Reason)
			return log
		}
		if p.deferSend(ctx, req, resp, p.resolveQuietHoursDeferrer(), decision.SendAt, "[E1] compliance quiet hours") {
			log.Success = true
			log.Skipped = true
			log.Output = []any{map[string]any{
				"deferred":     true,
				"send_at":      decision.SendAt.Format(time.RFC3339),
				"reason":       decision.Reason,
				"region":       decision.Region,
				"industry":     decision.Industry,
				"policy_scope": decision.PolicyScope,
			}}
			return log
		}
		log.Success = false
		log.Error = fmt.Sprintf("%s: %s (defer failed)", ErrSendComplianceDenied.Error(), decision.Reason)
		return log
	}

	if !decision.Allowed {
		log.Success = false
		log.Error = fmt.Sprintf("%s: %s", ErrSendComplianceDenied.Error(), decision.Reason)
		log.Output = []any{map[string]any{
			"reason":       decision.Reason,
			"region":       decision.Region,
			"industry":     decision.Industry,
			"policy_scope": decision.PolicyScope,
		}}
		logger.Warnf("[E1] 合规策略拒绝外发 channel=%s region=%s industry=%s reason=%s scope=%s",
			req.Channel, decision.Region, decision.Industry, decision.Reason, decision.PolicyScope)
		return log
	}

	log.Success = true
	log.Output = []any{map[string]any{
		"reason":       decision.Reason,
		"region":       decision.Region,
		"industry":     decision.Industry,
		"policy_scope": decision.PolicyScope,
	}}
	return log
}

func (p *defaultSendPipeline) runRateLimit(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepRateLimit, StartedAt: start}
	if p.config.RateLimiter == nil {
		log.Skipped = true
		log.Success = true
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
		return log
	}
	key := fmt.Sprintf("%s:%s:%s", req.Channel, req.AccountID, req.CustomerID)
	spec := p.config.RateLimitSpec
	if spec.QPS <= 0 && spec.Burst <= 0 {
		spec = DefaultThirdPartyRateLimitSpec(req.Channel)
	}
	if !p.config.RateLimiter.Allow(ctx, key, spec) {
		log.Success = false
		log.Error = ErrSendRateLimited.Error()
	} else {
		log.Success = true
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

func (p *defaultSendPipeline) runRetry(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepRetry, StartedAt: start}
	policy := p.config.RetryPolicy
	if policy.MaxRetries <= 0 {
		policy = DefaultSendRetryPolicy()
	}

	var lastErr error
	for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		if attempt > 0 {
			if err := p.recheckDispatch(ctx, req); err != nil {
				lastErr = err
				break
			}
		}
		resp.RetryCount = attempt
		msgID, err := p.sendWithFallback(ctx, req, resp)
		if err == nil && msgID == "" {
			err = errors.New("provider returned no message reference")
		}
		if err == nil {
			resp.DeliveryState = "adapter_accepted"
			resp.RetryCount = attempt
			resp.MessageID = msgID
			log.Success = true
			log.Output = []any{map[string]any{
				"attempt":    attempt,
				"message_id": msgID,
			}}
			log.EndedAt = time.Now()
			log.DurationMs = time.Since(start).Milliseconds()
			return log
		}
		lastErr = err
		if !p.isRetryable(ctx, err, policy.RetryableErrors) {
			break
		}
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			resp.RetryCount = attempt
			break
		}
		if attempt < policy.MaxRetries {
			wait := p.computeBackoff(ctx, policy, attempt)
			if ce := AsChannelError(err); ce != nil && ce.RetryAfter > wait {
				wait = ce.RetryAfter
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				lastErr = ctx.Err()
			}
			if ctx.Err() != nil {
				resp.RetryCount = attempt
				break
			}
		}
	}
	resp.sendError = lastErr
	// 只有"分类不出来"才算结果未知：能按码/文案分类的失败（可重试网络错、
	// 不可重试授权错）交给 settleQuota 的 default 分支按 Retryable 处置。
	// 旧口径用 sendDefinitelyRejected 反推，把可分类错误也算成 unknown，
	// 结果是不可重试失败不返额、可重试失败被挂起等人工核对。
	ce := AsChannelError(lastErr)
	resp.OutcomeUnknown = resp.ActualAttempts > 0 && (ce == nil || ce.Category == CategoryUnknown) && !sendDefinitelyRejected(lastErr)
	if resp.OutcomeUnknown {
		resp.DeliveryState = "outcome_unknown"
	} else {
		resp.DeliveryState = "rejected"
	}
	log.Success = false
	log.Error = fmt.Sprintf("重试 %d 次后仍失败: %v", resp.RetryCount, lastErr)
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

// sendDefinitelyRejected 只接受结构化、明确未受理证据，不根据网络错误文案推断安全重发。
func sendDefinitelyRejected(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrSendChannelNotConfig) || errors.Is(err, ErrSendPermissionDenied) || errors.Is(err, ErrSendConsentRevoked) || errors.Is(err, ErrSendConsentRequired) || errors.Is(err, ErrSendConsentUnavailable) || errors.Is(err, ErrSendDoNotContact) || errors.Is(err, ErrSendDoNotContactUnavailable) || errors.Is(err, ErrSendComplianceDenied) || errors.Is(err, ErrSendRateLimited) {
		return true
	}
	var ce *ChannelError
	if !errors.As(err, &ce) {
		return false
	}
	switch ce.Category {
	case CategoryRateLimited, CategoryAuth, CategoryBadRequest, CategoryQuotaExhausted, CategoryWindowExpired:
		return true
	}
	return false
}

func (p *defaultSendPipeline) recheckDispatch(ctx context.Context, req *ReachSendRequest) error {
	check := &SendResponse{}
	permission := p.runPermission(ctx, req, check)
	if check.Deferred {
		return ErrSendQuietHoursDeferred
	}
	if !permission.Success {
		return fmt.Errorf("%w: %s", ErrSendPermissionDenied, permission.Error)
	}
	policy := p.runCompliancePolicy(ctx, req, check)
	if !policy.Success && !policy.Skipped {
		return ErrSendComplianceDenied
	}
	return ctx.Err()
}

func (p *defaultSendPipeline) sendWithFallback(ctx context.Context, req *ReachSendRequest, resp *SendResponse) (string, error) {
	if p.config.Adapter == nil {
		return "", ErrSendChannelNotConfig
	}
	resp.ActualAttempts++
	msgID, err := p.config.Adapter.Send(ctx, req)
	if err == nil {
		return msgID, nil
	}
	if !sendDefinitelyRejected(err) || req.Fallback == nil || !req.Fallback.Enabled || req.Fallback.BackupChannel == "" || req.Fallback.BackupRecipientID == "" {
		return "", err
	}
	backupAdapter := p.config.FallbackAdapters[req.Fallback.BackupChannel]
	if backupAdapter == nil {
		return "", err
	}
	backupReq := *req
	backupRaw := sourcechannel.Normalize(req.Fallback.BackupChannel)
	backupReq.Channel = backupRaw
	backupReq.GroupCode = sourcechannel.GroupCode(backupRaw)
	backupReq.AccountID = req.Fallback.BackupAccount
	backupReq.RecipientID = req.Fallback.BackupRecipientID
	backupReq.Fallback = nil
	if err := p.recheckDispatch(ctx, &backupReq); err != nil {
		return "", err
	}
	rate := p.runRateLimit(ctx, &backupReq, &SendResponse{})
	if !rate.Success && !rate.Skipped {
		return "", ErrSendRateLimited
	}
	resp.ActualAttempts++
	msgID, err = backupAdapter.Send(ctx, &backupReq)
	if err == nil {
		resp.FallbackUsed = true
		resp.GroupCode, resp.AccountID = backupReq.GroupCode, backupReq.AccountID
		resp.PrimaryChannel = backupReq.Channel
	}
	return msgID, err
}

func (p *defaultSendPipeline) isRetryable(ctx context.Context, err error, retryableErrors []string) bool {
	if ctx.Err() != nil || !sendDefinitelyRejected(err) {
		return false
	}
	var ce *ChannelError
	if !errors.As(err, &ce) || !ce.Retryable {
		return false
	}
	if len(retryableErrors) == 0 {
		return true
	}
	for _, re := range retryableErrors {
		if strings.Contains(err.Error(), re) {
			return true
		}
	}
	return false
}

func (p *defaultSendPipeline) computeBackoff(ctx context.Context, policy SendRetryPolicy, attempt int) time.Duration {
	interval := policy.IntervalMs
	if policy.Backoff == "exponential" {
		mult := 1
		for i := 0; i < attempt; i++ {
			mult *= 2
		}
		interval = policy.IntervalMs * mult
		if policy.MaxIntervalMs > 0 && interval > policy.MaxIntervalMs {
			interval = policy.MaxIntervalMs
		}
	}
	return time.Duration(interval) * time.Millisecond
}

func (p *defaultSendPipeline) runFallback(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepFallback, StartedAt: start}
	if req.Fallback != nil && req.Fallback.Enabled && req.Fallback.BackupChannel != "" {
		log.Success = true
		log.Output = []any{map[string]any{
			"backup_channel": req.Fallback.BackupChannel,
			"max_attempts":   req.Fallback.MaxAttempts,
		}}
	} else {
		log.Skipped = true
		log.Success = true
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

func (p *defaultSendPipeline) runAudit(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepAudit, StartedAt: start}
	if p.config.AuditLogger == nil {
		log.Skipped = true
		log.Success = true
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
		return log
	}
	log.Success = true
	log.Output = []any{map[string]any{
		"note": "audit log will be recorded at pipeline finalize",
	}}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

func (p *defaultSendPipeline) runCost(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepCost, StartedAt: start}
	if p.config.CostTracker == nil {
		log.Skipped = true
		log.Success = true
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
		return log
	}
	cost, err := p.config.CostTracker.Charge(ctx, req.Channel, req)
	if err != nil {
		log.Success = false
		log.Error = err.Error()
	} else {
		log.Success = true
		log.Output = []any{map[string]any{"cost": cost}}
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

func (p *defaultSendPipeline) runJourney(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepJourney, StartedAt: start}
	if p.config.JourneyTracker == nil {
		log.Skipped = true
		log.Success = true
		log.EndedAt = time.Now()
		log.DurationMs = time.Since(start).Milliseconds()
		return log
	}
	if err := p.config.JourneyTracker.RecordTouch(ctx, req.CustomerID, req.Channel, "reach_pipeline"); err != nil {
		log.Success = false
		log.Error = err.Error()
	} else {
		log.Success = true
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}

func (p *defaultSendPipeline) runSend(ctx context.Context, req *ReachSendRequest, resp *SendResponse) SendStepLog {
	start := time.Now()
	log := SendStepLog{Step: SendStepSend, StartedAt: start}
	if resp.MessageID == "" {
		log.Success = false
		log.Error = "no message_id (send may have failed in retry step)"
	} else {
		log.Success = true
		log.Output = []any{map[string]any{
			"message_id": resp.MessageID,
			"channel":    resp.GroupCode,
		}}
	}
	log.EndedAt = time.Now()
	log.DurationMs = time.Since(start).Milliseconds()
	return log
}
