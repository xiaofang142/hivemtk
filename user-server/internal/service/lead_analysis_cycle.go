package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

const (
	leadCycleLease              = 10 * time.Minute
	leadCycleHeartbeat          = 30 * time.Second
	leadCycleRetryDelay         = 5 * time.Minute
	leadCycleEditionRetryDelay  = 30 * time.Second
	leadCycleUpstreamRetryDelay = 15 * time.Minute
)

var errLeadAnalysisEditionPending = errors.New("lead analysis edition type pending confirmation")

type leadCyclePolicy struct {
	AgentID      uint                             `json:"agent_id"`
	Threshold    int                              `json:"threshold"`
	WindowRounds int                              `json:"window_rounds,omitempty"`
	Config       *model.LeadMiningConfig          `json:"config"`
	Rule         *model.LeadMiningRule            `json:"rule"`
	Agent        *LeadMiningConfigSnapshot        `json:"agent"`
	Quality      *leadQualificationPolicySnapshot `json:"quality,omitempty"`
}

type leadCycleResult struct {
	Judgement        *LeadJudgement                   `json:"judgement"`
	Context          *LeadJudgeContext                `json:"context"`
	Hub              model.MessageHub                 `json:"hub"`
	Config           *model.LeadMiningConfig          `json:"config"`
	Qualification    leadQualificationDecision        `json:"qualification,omitempty"`
	Members          []model.LeadSubjectMemberOutcome `json:"members,omitempty"`
	FrozenMessageIDs model.JSONStrings                `json:"frozen_message_ids,omitempty"`
}

func withLeadAccountDecision(ctx context.Context, hub *model.MessageHub, decision AccountMessageDecision) context.Context {
	account := decision.Account
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{
		GroupCode: hub.GroupCode, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup,
	}, tenantID: account.TenantID, namespace: leadHistoryNamespace(hub.Extra), accountID: account.ID, channelID: account.ID,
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
	scope := messagePolicyScope(hub.GroupCode, hub.AccountID, hub.IsGroup, hub.Extra)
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
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: decision.Account.ID, GroupCode: hub.GroupCode,
		Namespace: scope.Namespace, AccountID: hub.AccountID, IsGroup: hub.IsGroup, ConversationID: hub.ConversationID, Module: "lead"}
	if hub.IsGroup {
		identity.ConversationID = hub.GroupID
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
	policy.Quality, err = s.resolveLeadQualificationPolicy(ctx, tid, decision.Account.ID, decision.AgentID, hub.GroupCode)
	if err != nil {
		return err
	}
	if policy.Quality != nil && policy.Quality.Mode == "paused" {
		return nil
	}
	identity = leadSubjectStreamIdentity(identity, hub, policy.Quality, decision.Threshold)
	encodedPolicy, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	if identity.SubjectStream {
		if err := s.cycleRepo.RegisterWithPolicy(ctx, identity, int64(hub.ID), string(encodedPolicy)); err != nil {
			return err
		}
	} else if err := s.cycleRepo.Register(ctx, identity, int64(hub.ID)); err != nil {
		return err
	}
	if err := s.applyPendingLeadEffects(ctx, identity); err != nil {
		return err
	}
	claimNow := time.Now()
	if s.workFailures != nil {
		claimNow = s.workFailures.now()
	}
	var cycle *model.LeadAnalysisCycle
	if identity.SubjectStream || s.workFailures == nil {
		claim, claimErr := s.claimLeadAnalysisCycle(ctx, identity, decision.Threshold, string(encodedPolicy))
		if claimErr != nil || claim == nil || claim.Cycle == nil {
			return claimErr
		}
		cycle = claim.Cycle
		identity = claim.Identity
	} else {
		var claimErr error
		cycle, claimErr = s.cycleRepo.ClaimAt(ctx, identity, decision.Threshold, leadCycleLease, string(encodedPolicy), claimNow)
		if claimErr != nil || cycle == nil {
			return claimErr
		}
	}
	if err := s.applyPendingLeadEffects(ctx, identity); err != nil {
		return err
	}
	completed := false
	abandonReason := ""
	directReviewClass := ""
	directReviewReason := ""
	defer func() {
		if completed {
			return
		}
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if s.workFailures == nil {
			if abandonReason != "" {
				if abandonErr := s.cycleRepo.Abandon(settleCtx, identity, cycle.CycleID, cycle.LeaseToken, abandonReason); abandonErr != nil {
					resultErr = errors.Join(resultErr, abandonErr)
				}
				return
			}
			retryAfter := leadCycleRetryDelay
			if errors.Is(resultErr, errLeadAnalysisEditionPending) {
				retryAfter = leadCycleEditionRetryDelay
			} else if errors.Is(resultErr, errLeadAnalysisUpstreamRetryable) {
				retryAfter = leadCycleUpstreamRetryDelay
			}
			if releaseErr := s.cycleRepo.Release(settleCtx, identity, cycle.CycleID, cycle.LeaseToken, retryAfter); releaseErr != nil {
				resultErr = errors.Join(resultErr, releaseErr)
			}
			return
		}
		if resultErr == nil || errors.Is(resultErr, repository.ErrLeadAnalysisLeaseLost) {
			return
		}
		now := s.workFailures.now()
		if isAgentWorkLockContention(resultErr) {
			if releaseErr := s.cycleRepo.ReleaseFailureAt(settleCtx, identity, cycle.CycleID, cycle.LeaseToken,
				agentWorkLockRetryDelay, nil, nil, model.AgentFailureClassLockContention, now); releaseErr != nil && !errors.Is(releaseErr, repository.ErrLeadAnalysisLeaseLost) {
				resultErr = errors.Join(resultErr, releaseErr)
			}
			return
		}
		event := repository.AgentWorkFailureEvent{TenantID: tid, WorkType: model.AgentWorkTypeLeadAnalysisCycle,
			WorkID: cycle.CycleID, MemberID: "", Stage: model.AgentWorkStageAnalyse,
			InputDigest: leadAnalysisCycleDigest(cycle), StructureVersion: leadAnalysisStructureVersion,
			SettlementID: cycle.CycleID + ":" + strconv.Itoa(cycle.Generation),
			BlockBudget:  agentWorkBlockBudget, Now: now, Reason: resultErr.Error()}
		if directReviewReason != "" {
			event.FailureClass = directReviewClass
			event.ReasonCode = directReviewReason
		} else if isLeadAnalysisParseFailure(resultErr) {
			event.FailureClass = model.AgentFailureClassParse
			event.ReasonCode = "invalid_structure"
		} else if class, reason, ok := leadAnalysisDirectReviewClass(resultErr); ok {
			event.FailureClass = class
			event.ReasonCode = reason
		} else {
			event.FailureClass = classifyAgentToolFailure(resultErr)
			event.ReasonCode = event.FailureClass
		}
		hint := extractAgentWorkRetryAfter(resultErr)
		plan, planErr := s.workFailures.planFailure(settleCtx, event, hint)
		if planErr != nil {
			resultErr = errors.Join(resultErr, planErr)
			return
		}
		if plan.Isolate {
			reasonCode := plan.ReasonCode
			if reasonCode == "" {
				reasonCode = event.ReasonCode
			}
			if _, isolateErr := s.cycleRepo.IsolateCycleByID(settleCtx, tid, cycle.CycleID, cycle.LeaseToken, "",
				reasonCode, model.AgentWorkStageAnalyse, "{}", &event, now); isolateErr != nil {
				resultErr = errors.Join(resultErr, isolateErr)
			}
			return
		}
		retryAfter := plan.NextAttemptAt.Sub(now)
		if retryAfter < 0 {
			retryAfter = 0
		}
		firstFailureAt := plan.FirstFailureAt
		blockDeadline := plan.BlockDeadline
		if releaseErr := s.cycleRepo.ReleaseFailureAt(settleCtx, identity, cycle.CycleID, cycle.LeaseToken,
			retryAfter, &firstFailureAt, &blockDeadline, event.FailureClass, now); releaseErr != nil {
			resultErr = errors.Join(resultErr, releaseErr)
			return
		}
		if _, recordErr := s.workFailures.recordFailure(settleCtx, event, plan); recordErr != nil {
			resultErr = errors.Join(resultErr, recordErr)
		}
	}()
	policy = leadCyclePolicy{}
	if err := json.Unmarshal([]byte(cycle.PolicyJSON), &policy); err != nil {
		if s.workFailures != nil {
			directReviewClass, directReviewReason = model.AgentFailureClassPolicyConflict, "policy_conflict"
		} else {
			abandonReason = "frozen policy unreadable"
		}
		return err
	}
	if policy.AgentID != decision.AgentID || policy.Config == nil || policy.Rule == nil {
		if s.workFailures != nil {
			directReviewClass, directReviewReason = model.AgentFailureClassPolicyConflict, "policy_conflict"
		} else {
			abandonReason = "frozen policy no longer matches account binding"
		}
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
		ticker := time.NewTicker(leadCycleHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				if s.workFailures != nil {
					if err := s.cycleRepo.RenewUntilAt(leaseCtx, identity, cycle.CycleID, cycle.LeaseToken, leadCycleLease, cycle.BlockDeadline, s.workFailures.now()); err != nil {
						heartbeatErr <- err
						cancel()
						return
					}
				} else if err := s.cycleRepo.Renew(leaseCtx, identity, cycle.CycleID, cycle.LeaseToken, leadCycleLease); err != nil {
					heartbeatErr <- err
					cancel()
					return
				}
			}
		}
	})
	defer func() { cancel(); <-done }()
	if s.workFailures != nil && cycle.BlockDeadline != nil && !s.workFailures.now().Before(*cycle.BlockDeadline) {
		if _, isolateErr := s.cycleRepo.IsolateCycleByID(ctx, tid, cycle.CycleID, cycle.LeaseToken, "",
			"block_budget_exceeded", model.AgentWorkStageAnalyse, "{}", nil, s.workFailures.now()); isolateErr != nil {
			return isolateErr
		}
		completed = true
		return nil
	}
	judgeCtx := runCtx
	var judgeCancel context.CancelFunc
	if s.workFailures != nil {
		timeout := leadAnalysisInferenceTimeout
		if cycle.BlockDeadline != nil {
			remaining := cycle.BlockDeadline.Sub(s.workFailures.now())
			if remaining < timeout {
				timeout = remaining
			}
		}
		if timeout <= 0 {
			timeout = time.Nanosecond
		}
		judgeCtx, judgeCancel = context.WithTimeout(runCtx, timeout)
		defer judgeCancel()
	}
	var judgement *LeadJudgement
	if s.twoLayer {
		judgement, err = s.judgeLeadAnalysisContextTwoLayer(judgeCtx, policy.Config, jctx, current, LeadAnalysisBudget{})
	} else {
		judgement, err = s.judgeLeadAnalysisContext(judgeCtx, policy.Config, jctx, current, LeadAnalysisBudget{})
	}
	if err != nil {
		return err
	}
	if leadVerdictUnavailable(judgement) {
		return errLeadAnalysisUpstreamRetryable
	}
	if !jctx.EvidenceComplete() || judgement.IntentScore < 0 || judgement.IntentScore > 100 {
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
	if policy.Quality != nil && policy.Quality.Mode == "enforce" {
		currentQuality, qualityErr := s.resolveLeadQualificationPolicy(runCtx, tid, identity.CanonicalAccountID, policy.AgentID, hub.GroupCode)
		if qualityErr != nil || currentQuality == nil || currentQuality.Version != policy.Quality.Version || currentQuality.Mode != "enforce" {
			return fmt.Errorf("lead quality policy changed before completion")
		}
	}
	quality := leadQualificationDecision{}
	if policy.Quality != nil {
		var decisionErr error
		quality, decisionErr = decideLeadQualification(leadCycleResult{Judgement: judgement, Context: jctx, Hub: *current, Config: policy.Config}, policy.Quality, currentMinScore(policy.Config), time.Now())
		if decisionErr != nil {
			return decisionErr
		}
		applyLeadQualificationDecision(judgement, quality, policy.Quality)
		judgement.AgentID = policy.AgentID
	}
	if identity.SubjectStream && identity.Partition == "history" {
		leadSubjectHistoryResult(judgement, policy.Quality)
	}
	result := leadCycleResult{Judgement: judgement, Context: jctx, Hub: *current, Config: policy.Config, Qualification: quality}
	if identity.SubjectStream {
		result.FrozenMessageIDs = leadCycleFrozenIDs(snapshot)
		result.Members = leadSubjectMemberOutcomes(result.FrozenMessageIDs, current, judgement, jctx)
		hasReview := false
		for _, member := range result.Members {
			if member.Outcome == "review" {
				hasReview = true
			}
		}
		if hasReview {
			judgement.Qualification = "review"
			judgement.EffectStatus = "none"
			judgement.QualificationPartition = identity.Partition
			if judgement.QualificationReason == "" {
				judgement.QualificationReason = "member review required"
			}
			result.Qualification.Qualification = "review"
			result.Qualification.Reason = judgement.QualificationReason
		}
	}
	if err := validateLeadCycleResult(runCtx, identity, cycle.CycleID, result); err != nil {
		return err
	}
	if leadCycleSubject(result) == nil {
		judgement.MissingInfo = dedupeStrings(append(judgement.MissingInfo, "subject"))
	}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		return err
	}
	record, err := leadCycleJudgementRecord(tid, current, judgement, jctx)
	if err != nil {
		return err
	}
	var completeErr error
	if s.workFailures != nil {
		completeErr = s.cycleRepo.CompleteAt(runCtx, identity, cycle.CycleID, cycle.LeaseToken, record, string(encodedResult), s.workFailures.now())
	} else {
		completeErr = s.cycleRepo.Complete(runCtx, identity, cycle.CycleID, cycle.LeaseToken, record, string(encodedResult))
	}
	if completeErr != nil {
		return completeErr
	}
	completed = true
	if s.workFailures != nil {
		_ = s.workFailures.resolveFailure(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	}
	return s.applyLeadCycleResult(ctx, identity, cycle.CycleID, result)
}

func (s *Service) applyPendingLeadEffects(ctx context.Context, identity repository.LeadAnalysisIdentity) error {
	if s == nil || s.cycleRepo == nil {
		return nil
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
	return nil
}

func leadCycleJudgementRecord(tid uint, hub *model.MessageHub, judgement *LeadJudgement, jctx *LeadJudgeContext) (*model.LeadMiningJudgement, error) {
	if subject := leadCycleSubject(leadCycleResult{Hub: *hub, Judgement: judgement, Context: jctx}); subject != nil {
		hub = subject
	} else {
		unattributed := *hub
		unattributed.SenderID, unattributed.SenderName = "", ""
		hub = &unattributed
	}
	contextJSON, err := json.Marshal(jctx)
	if err != nil {
		return nil, err
	}
	resultJSON, err := json.Marshal(judgement)
	if err != nil {
		return nil, err
	}
	return &model.LeadMiningJudgement{TenantID: tid, JudgementID: jctx.JudgementID, MessageID: hub.MsgID,
		ConversationID: hub.ConversationID, GroupCode: hub.GroupCode, AccountID: hub.AccountID, ChannelAccountID: jctx.ChannelAccountID,
		IsGroup: hub.IsGroup, GroupID: hub.GroupID, SenderID: hub.SenderID, ContentHash: fmt.Sprint(hub.ID),
		ContextJSON: string(contextJSON), ResultJSON: string(resultJSON), Matched: judgement.IsLead, IsClue: judgement.IsLead,
		LeadRole: normalizeLeadRole(judgement.LeadRole), IntentScore: judgement.IntentScore, Reason: judgement.Reason,
		ClueType: judgement.ClueType, Summary: judgement.Summary, ContextMessageIDs: jctx.Evidence.RealMessageIDs(),
		SourceHitIDs: leadMiningSourceHitIDs(jctx), EvidenceComplete: jctx.EvidenceComplete(), Degraded: judgement.Degraded,
		ScoreRubricVersion: judgement.ScoreRubricVersion, Qualification: judgement.Qualification,
		EffectStatus: judgement.EffectStatus, EffectiveMinScore: judgement.EffectiveMinScore,
		PolicyVersion: judgement.PolicyVersion, EarliestEvidenceHubID: judgement.EarliestEvidenceHubID,
		QualificationReason: judgement.QualificationReason, QualificationPartition: judgement.QualificationPartition,
		ExpiresAt: judgement.ExpiresAt, AgentID: judgement.AgentID}, nil
}

func (s *Service) applyLeadCycleResult(ctx context.Context, identity repository.LeadAnalysisIdentity, cycleID string, result leadCycleResult) error {
	if err := validateLeadCycleResult(ctx, identity, cycleID, result); err != nil {
		return err
	}
	if !result.Judgement.IsLead {
		return nil
	}
	if result.Judgement.Qualification != "" && result.Judgement.Qualification != "qualified" && result.Judgement.Qualification != "legacy" {
		return nil
	}
	if !leadSideEffectsEligible(result.Judgement) || leadCycleSubject(result) == nil {
		if err := s.applyLeadCycleEffect(ctx, identity, cycleID, "subject_review", func(context.Context) error { return nil }); err != nil {
			return err
		}
		return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"subject_review"})
	}
	if err := s.applyLeadCycleEffect(ctx, identity, cycleID, model.AgentWorkStageArchive, func(effectCtx context.Context) error {
		return s.archiveLeadCycle(effectCtx, identity, cycleID, result)
	}); err != nil {
		return err
	}
	if classifyLeadStatus(result.Judgement) == "" {
		return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"archive"})
	}
	if err := s.applyLeadCycleEffect(ctx, identity, cycleID, model.AgentWorkStageOpportunity, func(effectCtx context.Context) error {
		return s.convertLeadCycleOpportunity(effectCtx, identity, result)
	}); err != nil {
		return err
	}
	return s.cycleRepo.FinishEffects(ctx, identity, cycleID, []string{"archive", "opportunity"})
}

func (s *Service) applyLeadCycleEffect(ctx context.Context, identity repository.LeadAnalysisIdentity, cycleID, name string, fn func(context.Context) error) error {
	err := s.cycleRepo.ApplyEffect(ctx, identity, cycleID, name, fn)
	if err == nil {
		if s.workFailures != nil {
			_ = s.workFailures.resolveFailure(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycleID, "", name)
		}
		return nil
	}
	if s.workFailures != nil && !errors.Is(err, repository.ErrLeadAnalysisLeaseLost) {
		s.recordLeadEffectFailure(ctx, cycleID, name, err)
	}
	return err
}

func (s *Service) recordLeadEffectFailure(ctx context.Context, cycleID, stage string, cause error) {
	if s == nil || s.workFailures == nil || cause == nil {
		return
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return
	}
	now := s.workFailures.now()
	event := repository.AgentWorkFailureEvent{TenantID: tid, WorkType: model.AgentWorkTypeLeadAnalysisCycle,
		WorkID: cycleID, MemberID: "", Stage: stage, StructureVersion: leadAnalysisStructureVersion,
		BlockBudget: agentWorkBlockBudget, Now: now, Reason: cause.Error()}
	if class, reason, direct := leadAnalysisDirectReviewClass(cause); direct {
		event.FailureClass, event.ReasonCode = class, reason
	} else if errors.Is(cause, repository.ErrLeadAnalysisIdentity) {
		event.FailureClass, event.ReasonCode = model.AgentFailureClassIdentityConflict, "identity_conflict"
	} else {
		event.FailureClass = model.AgentFailureClassEffectFailed
		event.ReasonCode = model.AgentFailureClassEffectFailed
	}
	hint := extractAgentWorkRetryAfter(cause)
	plan, planErr := s.workFailures.planFailure(ctx, event, hint)
	if planErr != nil || plan.SkipRecord {
		return
	}
	if plan.Isolate {
		reasonCode := plan.ReasonCode
		if reasonCode == "" {
			reasonCode = event.ReasonCode
		}
		_, _ = s.cycleRepo.IsolateCycleByID(ctx, tid, cycleID, "", "", reasonCode, stage, "{}", &event, now)
		return
	}
	_, _ = s.workFailures.recordFailure(ctx, event, plan)
}
