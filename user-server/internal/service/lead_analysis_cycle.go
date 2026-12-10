package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

const (
	// leadCycleLease 分析周期的租约时长，必须大于单次 LLM 调用的最长等待时间，
	// 否则「一次慢调用 > 租约」会让周期在跑到一半时被判定为僵尸。
	//
	// 线上事故（2026-12-07）：租约原为 2min，而 LLM 走免费通道 maxLatency=300000
	// （5min）。心跳虽每 leadCycleLease/3≈40s 续期一次，但 LLM 调用是阻塞的，
	// 心跳 goroutine 在那段时间抢不到执行权，2 分钟一到租约即过期——于是每个
	// 慢周期都变成「僵尸」，被恢复扫描反复重领却永远跑不完，积压从 2745 涨到 3229。
	// 取 10 分钟：容得下两次 5 分钟超时调用，同时不会让真正的死周期占位过久。
	leadCycleLease             = 10 * time.Minute
	leadCycleHeartbeat         = 30 * time.Second
	leadCycleRetryDelay        = 5 * time.Minute
	leadCycleEditionRetryDelay = 30 * time.Second
	// leadCycleUpstreamRetryDelay 上游不可用时的重试间隔。外部故障往往以分钟计，
	// 与"本地证据不足"的重试节奏分开，避免限流期间把同一批消息反复打满上游。
	leadCycleUpstreamRetryDelay = 15 * time.Minute
)

var errLeadAnalysisEditionPending = errors.New("lead analysis edition type pending confirmation")

type leadCyclePolicy struct {
	AgentID      uint                      `json:"agent_id"`
	Threshold    int                       `json:"threshold"`
	WindowRounds int                       `json:"window_rounds,omitempty"`
	Config       *model.LeadMiningConfig   `json:"config"`
	Rule         *model.LeadMiningRule     `json:"rule"`
	Agent        *LeadMiningConfigSnapshot `json:"agent"`
}

type leadCycleResult struct {
	Judgement      *LeadJudgement          `json:"judgement"`
	Context        *LeadJudgeContext       `json:"context"`
	Hub            model.MessageHub        `json:"hub"`
	Config         *model.LeadMiningConfig `json:"config"`
	MinIntentScore int                     `json:"min_intent_score"`
}

func withLeadAccountDecision(ctx context.Context, hub *model.MessageHub, decision AccountMessageDecision) context.Context {
	account := decision.Account
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{
		Platform: hub.Platform, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup,
	}, tenantID: account.TenantID, accountID: account.ID, channelID: account.ChannelID,
		accountKey: fmt.Sprintf("id:%d", account.ID), sourceRef: hub.AccountID, leadMiningAgentID: decision.AgentID}
	return context.WithValue(ctx, leadHistoryScopeKey{}, scope)
}

func (s *Service) processCycle(ctx context.Context, hub *model.MessageHub) (resultErr error) {
	tid, ok := tenant.FromContext(ctx)
	if s == nil || hub == nil || !ok || tid == 0 || tenant.IsSystemScope(ctx) || hub.TenantID != tid || hub.ID == 0 {
		return repository.ErrLeadAnalysisIdentity
	}
	if hub.Direction != "inbound" || hub.IsAIReply || leadMiningSkipHub(hub) || strings.TrimSpace(hub.Content) == "" {
		return nil
	}
	if s.cycleRepo == nil || s.judge == nil || s.configResolver == nil {
		return fmt.Errorf("lead analysis dependencies unavailable")
	}
	gate := s.messageGate
	if gate == nil {
		gate = NewAccountMessageGate()
	}
	scope := messagePolicyScope(hub.Platform, hub.AccountID, hub.IsGroup, hub.Extra)
	decision, err := gate.Decide(ctx, scope, AccountMessageLead)
	if err != nil {
		if errors.Is(err, ErrChannelIdentityLegacyUnmatched) && !edition.ConfirmedContext(ctx) {
			return fmt.Errorf("%w: %v", errLeadAnalysisEditionPending, err)
		}
		return err
	}
	if !decision.Enabled {
		return nil
	}
	if decision.Account == nil {
		return repository.ErrLeadAnalysisIdentity
	}
	ctx = withLeadAccountDecision(ctx, hub, decision)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: decision.Account.ID, Platform: hub.Platform,
		Namespace: scope.Namespace, AccountID: hub.AccountID, IsGroup: hub.IsGroup, ConversationID: hub.ConversationID, Module: "lead"}
	if hub.IsGroup {
		identity.ConversationID = hub.GroupID
	}
	pending, err := s.cycleRepo.PendingEffects(ctx, identity)
	if err != nil {
		return err
	}
	for _, cycle := range pending {
		var result leadCycleResult
		if err := json.Unmarshal([]byte(cycle.ResultJSON), &result); err != nil {
			return err
		}
		if err := s.applyLeadCycleResult(ctx, identity, cycle.CycleID, result); err != nil {
			return err
		}
	}
	rule, err := s.resolveProcessRule(ctx, hub)
	if err != nil {
		return err
	}
	policy := leadCyclePolicy{AgentID: decision.AgentID, Threshold: decision.Threshold, Rule: rule}
	if s.twoLayer {
		policy.WindowRounds = leadContextWindowRounds()
	}
	policy.Agent, err = s.configResolver.Resolve(ctx, s.processRuleTarget(ctx, hub), decision.AgentID)
	if err != nil {
		return err
	}
	if policy.Agent == nil || !policy.Agent.Enabled {
		return nil
	}
	policy.Config = leadMiningConfigFromSnapshot(policy.Agent)
	encodedPolicy, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	if err := s.cycleRepo.Register(ctx, identity, int64(hub.ID)); err != nil {
		return err
	}
	cycle, err := s.cycleRepo.Claim(ctx, identity, decision.Threshold, leadCycleLease, string(encodedPolicy))
	if err != nil || cycle == nil {
		return err
	}
	completed := false
	abandonReason := ""
	defer func() {
		if completed {
			return
		}
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if abandonReason != "" {
			if abandonErr := s.cycleRepo.Abandon(settleCtx, identity, cycle.CycleID, cycle.LeaseToken, abandonReason); abandonErr != nil {
				resultErr = errors.Join(resultErr, abandonErr)
			}
			return
		}
		// 上游限流/5xx 用更长退避：5 分钟的重试节奏会把同一批消息在限流期间
		// 反复打上去，既压垮上游也让恢复扫描每轮都有活干（线上表现为每 10 秒
		// 一次 256 行的全表扫持续空转）。外部故障按 15 分钟退避，给限流窗口留恢复时间。
		// 版本未确认则相反：心跳几十秒内就到，用短退避尽快回补，不必等 5 分钟。
		retryAfter := leadCycleRetryDelay
		if errors.Is(resultErr, errLeadAnalysisEditionPending) {
			retryAfter = leadCycleEditionRetryDelay
		} else if errors.Is(resultErr, errLeadAnalysisUpstreamRetryable) {
			retryAfter = leadCycleUpstreamRetryDelay
		}
		if releaseErr := s.cycleRepo.Release(settleCtx, identity, cycle.CycleID, cycle.LeaseToken, retryAfter); releaseErr != nil {
			resultErr = errors.Join(resultErr, releaseErr)
		}
	}()
	policy = leadCyclePolicy{}
	if err := json.Unmarshal([]byte(cycle.PolicyJSON), &policy); err != nil {
		abandonReason = "frozen policy unreadable"
		return err
	}
	if policy.AgentID != decision.AgentID || policy.Config == nil || policy.Rule == nil {
		abandonReason = "frozen policy no longer matches account binding"
		return fmt.Errorf("frozen lead analysis policy no longer matches account binding")
	}
	var snapshot model.LeadAnalysisSnapshot
	if err := json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot); err != nil {
		return err
	}
	jctx, current, err := buildLeadAnalysisContext(ctx, cycle.CycleID, identity, policy, snapshot)
	if err != nil {
		return err
	}
	if err := attachLeadSharedContext(ctx, s.sharedContextReader, jctx, current, identity); err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	utils.SafeGo(runCtx, "lead-analysis-lease", func(leaseCtx context.Context) {
		defer close(done)
		// 心跳固定 30s：租约是 10min，30s 续一次留足 20 次容错。不用
		// leadCycleLease/3 是因为租约放大后那会变成 200s，单个慢调用就跨过两跳。
		ticker := time.NewTicker(leadCycleHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				if err := s.cycleRepo.Renew(leaseCtx, identity, cycle.CycleID, cycle.LeaseToken, leadCycleLease); err != nil {
					heartbeatErr <- err
					cancel()
					return
				}
			}
		}
	})
	defer func() { cancel(); <-done }()
	var judgement *LeadJudgement
	if s.twoLayer {
		judgement, err = s.judgeLeadAnalysisContextTwoLayer(runCtx, policy.Config, jctx, current, LeadAnalysisBudget{})
	} else {
		judgement, err = s.judgeLeadAnalysisContext(runCtx, policy.Config, jctx, current, LeadAnalysisBudget{})
	}
	if err != nil {
		return err
	}
	if judgement == nil || judgement.Degraded || !jctx.EvidenceComplete() || (judgement.ReactOutcome != nil && judgement.ReactOutcome.Degraded) || judgement.IntentScore < 0 || judgement.IntentScore > 100 {
		return fmt.Errorf("lead judgement is incomplete or invalid")
	}
	select {
	case err := <-heartbeatErr:
		return err
	default:
	}
	if err := runCtx.Err(); err != nil {
		return err
	}
	latest, err := gate.Decide(runCtx, scope, AccountMessageLead)
	if err != nil {
		return err
	}
	if !latest.Enabled || latest.AgentID != policy.AgentID || latest.Account == nil || latest.Account.ID != identity.CanonicalAccountID {
		return fmt.Errorf("lead account policy changed before completion")
	}
	result := leadCycleResult{Judgement: judgement, Context: jctx, Hub: *current, Config: policy.Config,
		MinIntentScore: leadMiningGateFor(policy.Config, policy.Rule, hub.Platform).minIntentScore}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		return err
	}
	record, err := leadCycleJudgementRecord(tid, current, judgement, jctx)
	if err != nil {
		return err
	}
	if err := s.cycleRepo.Complete(runCtx, identity, cycle.CycleID, cycle.LeaseToken, record, string(encodedResult)); err != nil {
		return err
	}
	completed = true
	return s.applyLeadCycleResult(ctx, identity, cycle.CycleID, result)
}

func leadCycleJudgementRecord(tid uint, hub *model.MessageHub, judgement *LeadJudgement, jctx *LeadJudgeContext) (*model.LeadMiningJudgement, error) {
	contextJSON, err := json.Marshal(jctx)
	if err != nil {
		return nil, err
	}
	resultJSON, err := json.Marshal(judgement)
	if err != nil {
		return nil, err
	}
	return &model.LeadMiningJudgement{TenantID: tid, JudgementID: jctx.JudgementID, MessageID: hub.MsgID,
		ConversationID: hub.ConversationID, Platform: hub.Platform, AccountID: hub.AccountID, ChannelAccountID: jctx.ChannelAccountID,
		IsGroup: hub.IsGroup, GroupID: hub.GroupID, SenderID: hub.SenderID, ContentHash: fmt.Sprint(hub.ID),
		ContextJSON: string(contextJSON), ResultJSON: string(resultJSON), Matched: judgement.IsLead, IsClue: judgement.IsLead,
		LeadRole: normalizeLeadRole(judgement.LeadRole), IntentScore: judgement.IntentScore, Reason: judgement.Reason,
		ClueType: judgement.ClueType, Summary: judgement.Summary, ContextMessageIDs: jctx.Evidence.RealMessageIDs(),
		SourceHitIDs: leadMiningSourceHitIDs(jctx), EvidenceComplete: jctx.EvidenceComplete(), Degraded: judgement.Degraded,
		ScoreRubricVersion: judgement.ScoreRubricVersion}, nil
}

func (s *Service) applyLeadCycleResult(ctx context.Context, identity repository.LeadAnalysisIdentity, cycleID string, result leadCycleResult) error {
	if err := validateLeadCycleResult(ctx, identity, cycleID, result); err != nil {
		return err
	}
	if !result.Judgement.IsLead {
		return nil
	}
	if !leadSideEffectsEligible(result.Judgement, result.Context.EvidenceComplete(), result.MinIntentScore) {
		if err := s.cycleRepo.ApplyEffect(ctx, identity, cycleID, "archive_candidate", func(effectCtx context.Context) error {
			return s.archiveLeadCycle(effectCtx, identity, result)
		}); err != nil {
			return err
		}
		return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"archive_candidate"})
	}
	if err := s.cycleRepo.ApplyEffect(ctx, identity, cycleID, "archive", func(effectCtx context.Context) error {
		return s.archiveLeadCycle(effectCtx, identity, result)
	}); err != nil {
		return err
	}
	if classifyLeadStatus(result.Judgement, result.Config) == "candidate" {
		return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"archive"})
	}
	if err := s.cycleRepo.ApplyEffect(ctx, identity, cycleID, "opportunity", func(effectCtx context.Context) error {
		return s.convertLeadCycleOpportunity(effectCtx, identity, result)
	}); err != nil {
		return err
	}
	return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"archive", "opportunity"})
}
