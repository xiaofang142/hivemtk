package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type ModelDispatchMeta struct {
	AccountID, AgentID               uint
	Module, TaskID, Stage, RequestID string
	PolicyVersion                    uint64
	AllowedFallbacks                 map[string]uint64
}

type ModelDispatchOutcomeService struct {
	repo *repository.ModelDispatchOutcomeRepository
}

func NewModelDispatchOutcomeService(repo *repository.ModelDispatchOutcomeRepository) *ModelDispatchOutcomeService {
	return &ModelDispatchOutcomeService{repo: repo}
}

func (s *ModelDispatchOutcomeService) Ready(ctx context.Context) bool {
	return s != nil && s.repo != nil && s.repo.Ready(ctx)
}

func (meta ModelDispatchMeta) authorizedFallbacks() []string {
	var names []string
	for name, version := range meta.AllowedFallbacks {
		if version != 0 && version == meta.PolicyVersion && strings.TrimSpace(name) != "" {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names
}

func (s *ModelDispatchOutcomeService) Dispatch(ctx context.Context, meta ModelDispatchMeta, req llm.DispatchRequest,
	invoke func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error), validate func(*llm.DispatchResult) error) (*llm.DispatchResult, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("模型调度记录仓储不可用")
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || meta.AccountID == 0 || meta.AgentID == 0 ||
		(meta.Module != "profile" && meta.Module != "lead" && meta.Module != "reply") ||
		strings.TrimSpace(meta.TaskID) == "" || strings.TrimSpace(meta.Stage) == "" || invoke == nil || validate == nil {
		return nil, errors.New("模型调度上下文、任务或校验器缺失")
	}
	meta.RequestID = strings.TrimSpace(meta.RequestID)
	if meta.RequestID == "" {
		meta.RequestID = uuid.NewString()
	}
	req.Model = strings.TrimSpace(req.Model)
	req.Trace = &llm.ModelDispatchTrace{
		AllowedFallbacks:    meta.authorizedFallbacks(),
		AllowRouteFallbacks: len(meta.AllowedFallbacks) == 0,
		PolicyVersion:       meta.PolicyVersion,
	}
	outcome := model.ModelDispatchOutcome{TenantID: tenantID, RequestID: meta.RequestID, AccountID: meta.AccountID,
		AgentID: meta.AgentID, Module: meta.Module, TaskID: meta.TaskID, Stage: meta.Stage, PolicyVersion: meta.PolicyVersion,
		RequestedModel: req.Model, StartedAt: time.Now()}
	if err := s.repo.Start(ctx, &outcome); err != nil {
		return nil, err
	}
	result, callErr := invoke(ctx, req)
	if callErr == nil {
		callErr = ctx.Err()
	}
	decisionErr := evaluateModelResponse(&outcome, req.Trace, result, callErr, validate)
	finished := time.Now()
	outcome.FinishedAt = &finished
	outcome.DurationMS = finished.Sub(outcome.StartedAt).Milliseconds()
	if outcome.Failure == "invalid_response" && len(req.Trace.Attempts) > 0 {
		last := &req.Trace.Attempts[len(req.Trace.Attempts)-1]
		if last.Failure == "" {
			last.Failure = outcome.Failure
			last.FailureEvidence = req.Trace.FinalFailure
		}
	}
	attempts := modelAttempts(&outcome, req.Trace.Attempts)
	evidence, encodeErr := json.Marshal(req.Trace.Evidence(outcome.RequestID))
	if encodeErr != nil {
		return nil, errors.New("模型调度证据无法编码")
	}
	outcome.EvidenceJSON = string(evidence)
	settleCtx, cancel := context.WithTimeout(tenant.BackgroundWithTenant(ctx), 5*time.Second)
	defer cancel()
	if outcome.SelectionReason == "unregistered" || outcome.SelectionReason == "disabled" || (outcome.SelectionReason == "unselectable" && len(attempts) == 0) {
		if registered, err := s.repo.VisibleProviders(settleCtx, req.Model); err == nil && len(registered) > 0 {
			if !hasEnabledModel(registered) {
				outcome.SelectionReason = "disabled"
			} else if outcome.SelectionReason != "unselectable" {
				outcome.SelectionReason = "not_loaded"
			}
			if result != nil {
				result.ModelSelectionReason = outcome.SelectionReason
			}
		}
	}
	if errors.Is(callErr, llm.ErrModelUnavailable) && outcome.SelectionReason != "" {
		outcome.Failure = outcome.SelectionReason
	}
	if err := s.repo.Finish(settleCtx, &outcome, attempts); err != nil {
		return nil, llm.RedactModelDispatchError(errors.Join(err, decisionErr))
	}
	if decisionErr != nil {
		return nil, llm.RedactModelDispatchError(decisionErr)
	}
	return result, nil
}

func evaluateModelResponse(outcome *model.ModelDispatchOutcome, trace *llm.ModelDispatchTrace, result *llm.DispatchResult, callErr error, validate func(*llm.DispatchResult) error) (decisionErr error) {
	trace.FinalFailure = llm.ModelFailureEvidence{}
	defer func() {
		if trace.FinalFailure.Category == "" {
			trace.FinalFailure = llm.DispatchFailureEvidence(decisionErr)
		}
	}()
	outcome.SelectionReason = trace.SelectionReason
	outcome.Overridden = trace.Overridden
	outcome.NoResponse = result == nil
	if outcome.NoResponse && trace != nil {
		for _, attempt := range trace.Attempts {
			if attempt.Failure == "invalid_response" {
				outcome.NoResponse = false
				break
			}
		}
	}
	if result != nil {
		outcome.ActualModel = strings.TrimSpace(result.Model)
		if result.ModelSelectionReason != "" {
			outcome.SelectionReason = result.ModelSelectionReason
		}
		outcome.Overridden = outcome.Overridden || result.ModelFallbackReason == "global_override" || outcome.SelectionReason == "global_override"
		outcome.IsFallback = result.IsFallback || result.ModelFallbackReason != "" || (outcome.RequestedModel != "" && outcome.ActualModel != outcome.RequestedModel)
	} else if len(trace.Attempts) > 0 {
		last := trace.Attempts[len(trace.Attempts)-1]
		outcome.ActualModel, outcome.IsFallback = last.Model, last.Fallback
	}
	if outcome.Overridden {
		outcome.ModelFallbackReason = "global_override"
		outcome.SelectionReason = "global_override"
		outcome.IsFallback = true
	} else if outcome.IsFallback && outcome.RequestedModel != "" {
		outcome.ModelFallbackReason = "requested_model_unavailable"
	}
	if callErr != nil {
		outcome.Failure = llm.ModelDispatchFailure(callErr)
		return callErr
	}
	if result == nil || outcome.ActualModel == "" || result.FromCache || result.FinishReason == "degraded" || result.Provider == "degraded" {
		outcome.Failure = "invalid_response"
		trace.FinalFailure = llm.ModelFailureEvidence{Category: "response_unusable", Source: "local_outcome_validator", Stage: "outcome_validation"}
		return llm.ErrLLMOutputInvalid
	}
	if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {
		if _, err := llm.CheckGenerateResult(llm.GenerateResult{Content: result.Content, FinishReason: result.FinishReason}); err != nil {
			outcome.Failure = "invalid_response"
			return err
		}
	}
	if outcome.Overridden {
		outcome.Failure = "global_override"
		return llm.ErrModelUnavailable
	}
	if outcome.IsFallback && !trace.AllowRouteFallbacks && !slices.Contains(trace.AllowedFallbacks, outcome.ActualModel) {
		outcome.Failure = "unauthorized_fallback"
		return llm.ErrModelUnavailable
	}
	if err := validate(result); err != nil {
		outcome.Failure = "invalid_response"
		trace.FinalFailure = llm.ModelFailureEvidence{Category: "response_validation_failed", Source: "local_business_validator", Stage: "business_validation"}
		return err
	}
	outcome.StructureValid = true
	outcome.Effective = true
	outcome.RequestedSuccess = outcome.RequestedModel != "" && outcome.RequestedModel == outcome.ActualModel && !outcome.IsFallback && !outcome.Overridden
	return nil
}

func modelAttempts(outcome *model.ModelDispatchOutcome, trace []llm.ModelAttempt) []model.ModelDispatchAttempt {
	attempts := make([]model.ModelDispatchAttempt, len(trace))
	for i, call := range trace {
		attempts[i] = model.ModelDispatchAttempt{TenantID: outcome.TenantID, RequestID: outcome.RequestID, Sequence: i + 1,
			Provider: call.Provider, Model: call.Model, StartedAt: call.StartedAt, DurationMS: call.DurationMS,
			Failure: call.Failure, IsFallback: call.Fallback, Overridden: call.Overridden, Cost: call.Cost}
		outcome.Cost += call.Cost
	}
	if len(attempts) > 0 && outcome.Failure == "invalid_response" {
		attempts[len(attempts)-1].Failure = outcome.Failure
	}
	outcome.AttemptCount = len(attempts)
	return attempts
}

var ErrAgentModelStatusDenied = errors.New("账号或智能体不可访问")

type AgentModelStatusQuery struct {
	AccountID, AgentID, UserID uint
	Module, Role               string
}

type AgentModelStatus struct {
	repository.ModelDispatchSummary
	RequestedModel string   `json:"requested_model"`
	InstanceID     string   `json:"instance_id"`
	LoadVersion    string   `json:"load_version"`
	LoadConsistent bool     `json:"load_consistent"`
	Registered     int      `json:"registered"`
	Enabled        int      `json:"enabled"`
	Loaded         int      `json:"loaded"`
	Matching       int      `json:"matching"`
	GlobalOverride bool     `json:"global_override"`
	Reason         string   `json:"reason"`
	RatePct        *float64 `json:"rate_pct"`
}

type AgentModelStatusService struct {
	repo       *repository.ModelDispatchOutcomeRepository
	dispatcher *llm.Dispatcher
	resolve    func(context.Context, uint) (CustomerDataScope, error)
}

func NewAgentModelStatusService(repo *repository.ModelDispatchOutcomeRepository, dispatcher *llm.Dispatcher, resolve func(context.Context, uint) (CustomerDataScope, error)) *AgentModelStatusService {
	return &AgentModelStatusService{repo: repo, dispatcher: dispatcher, resolve: resolve}
}

func (q AgentModelStatusQuery) boundScenario(account *model.ChannelAccount, agent *model.AIAgent) (llm.DispatchScenario, bool) {
	if account == nil || agent == nil {
		return "", false
	}
	typeOfAgent := model.AgentType(agent.AgentType)
	switch q.Module {
	case "profile":
		return llm.ScenarioLowCost, typeOfAgent == model.AgentTypeCustomerProfile && account.CustomerProfileAgentID != nil && *account.CustomerProfileAgentID == q.AgentID
	case "lead":
		return llm.ScenarioLowCost, typeOfAgent == model.AgentTypeLeadMining && account.LeadMiningAgentID != nil && *account.LeadMiningAgentID == q.AgentID
	case "reply":
		isReply := typeOfAgent == model.AgentTypeCustomerService || typeOfAgent == model.AgentTypeSales || typeOfAgent == model.AgentTypeHybrid
		return llm.ScenarioSOPReply, isReply && account.AutoReplyAgentID != nil && *account.AutoReplyAgentID == q.AgentID
	}
	return "", false
}

func hasEnabledModel(providers map[string]bool) bool {
	for _, enabled := range providers {
		if enabled {
			return true
		}
	}
	return false
}

func (s *AgentModelStatusService) Status(ctx context.Context, query AgentModelStatusQuery) (*AgentModelStatus, error) {
	if s == nil || s.repo == nil || s.dispatcher == nil || s.resolve == nil || query.Role != "admin" || query.UserID == 0 || query.AccountID == 0 || query.AgentID == 0 {
		return nil, ErrAgentModelStatusDenied
	}
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
		return nil, ErrAgentModelStatusDenied
	}
	scope, err := s.resolve(ctx, query.UserID)
	if err != nil {
		return nil, err
	}
	if !scope.AllAccounts && !slices.Contains(scope.AccountIDs, strconv.FormatUint(uint64(query.AccountID), 10)) {
		return nil, ErrAgentModelStatusDenied
	}
	account, agent, err := s.repo.AccountAgent(ctx, query.AccountID, query.AgentID)
	if err != nil {
		return nil, err
	}
	scenario, bound := query.boundScenario(account, agent)
	if !bound {
		return nil, ErrAgentModelStatusDenied
	}
	target := strings.TrimSpace(agent.LLMModel)
	registered, err := s.repo.VisibleProviders(ctx, target)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.Summary(ctx, query.AccountID, query.AgentID, query.Module, target, time.Time{})
	if err != nil {
		return nil, err
	}
	runtime := s.dispatcher.ModelRuntimeStatus(ctx, target, scenario)
	status := &AgentModelStatus{ModelDispatchSummary: counts, RequestedModel: target, InstanceID: runtime.InstanceID,
		LoadVersion: runtime.LoadVersion, LoadConsistent: maps.Equal(registered, runtime.LoadedProviders), Registered: len(registered),
		Loaded: runtime.Loaded, Matching: runtime.Matching, GlobalOverride: runtime.Overridden, Reason: runtime.Reason}
	for _, enabled := range registered {
		if enabled {
			status.Enabled++
		}
	}
	if !runtime.Overridden && runtime.Reason != "no_route" && target != "" {
		switch {
		case status.Registered > 0 && status.Enabled == 0:
			status.Reason = "disabled"
		case status.Enabled > 0 && !hasEnabledModel(runtime.LoadedProviders):
			status.Reason = "not_loaded"
		}
	}
	if status.Denominator > 0 {
		rate := 100 * float64(status.Numerator) / float64(status.Denominator)
		status.RatePct = &rate
	}
	return status, nil
}
