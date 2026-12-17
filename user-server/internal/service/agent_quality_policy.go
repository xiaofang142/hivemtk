package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const AgentQualityNotReadyMessage = "尚未核实旧任务停止领取及交接状态"

var (
	ErrAgentQualityConflict  = errors.New("策略版本已更新，请重新加载")
	ErrAgentQualityInvalid   = errors.New("策略参数或状态不允许")
	ErrAgentQualityForbidden = errors.New("无权访问该账号的策略")
	ErrAgentQualityNotReady  = errors.New(AgentQualityNotReadyMessage)
)

type AgentQualityPolicyBlockedError struct {
	Blockers []string
}

func (e *AgentQualityPolicyBlockedError) Error() string {
	return e.UserMessage()
}

func (e *AgentQualityPolicyBlockedError) UserMessage() string {
	if e == nil || len(e.Blockers) == 0 {
		return AgentQualityNotReadyMessage
	}
	return AgentQualityNotReadyMessage + ": " + strings.Join(e.Blockers, ", ")
}

func (e *AgentQualityPolicyBlockedError) Unwrap() error {
	return ErrAgentQualityNotReady
}

type AgentQualityPolicyService struct {
	policies        *repository.AgentQualityPolicyRepository
	resolve         func(context.Context, uint) (CustomerDataScope, error)
	readyForCutover func(context.Context, model.AgentQualityPolicy) error
}

type AgentQualityPolicyChange struct {
	Module             string `json:"module"`
	AgentID            uint   `json:"agent_id"`
	ExpectedVersion    uint   `json:"expected_version"`
	Mode               string `json:"mode"`
	MinScore           *int   `json:"min_score"`
	ValiditySeconds    *int   `json:"validity_seconds"`
	BatchWindowSeconds *int   `json:"batch_window_seconds"`
}

func NewAgentQualityPolicyService(policies *repository.AgentQualityPolicyRepository, resolve func(context.Context, uint) (CustomerDataScope, error)) *AgentQualityPolicyService {
	svc := &AgentQualityPolicyService{policies: policies, resolve: resolve}
	svc.readyForCutover = func(ctx context.Context, policy model.AgentQualityPolicy) error {
		if policy.AccountID == 0 || policy.AgentID == 0 {
			return ErrAgentQualityNotReady
		}
		blockers, err := policies.CutoverBlockers(ctx, policy.AccountID, policy.Module)
		if err != nil {
			return errors.Join(ErrAgentQualityNotReady, err)
		}
		if len(blockers) > 0 {
			return &AgentQualityPolicyBlockedError{Blockers: blockers}
		}
		return nil
	}
	return svc
}

func (s *AgentQualityPolicyService) authorize(ctx context.Context, userID, accountID uint, write bool) error {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || accountID == 0 || userID == 0 || s == nil || s.resolve == nil {
		return ErrAgentQualityForbidden
	}
	scope, err := s.resolve(ctx, userID)
	if err != nil || scope.UserID != userID {
		return ErrAgentQualityForbidden
	}
	allowed := scope.AccountIDs
	if write {
		allowed = scope.WriteAccountIDs
	}
	if !scope.AllAccounts && !slices.Contains(allowed, strconv.FormatUint(uint64(accountID), 10)) {
		return ErrAgentQualityForbidden
	}
	return nil
}

func defaultAgentQualityPolicy(account *model.ChannelAccount, platform, module string) (model.AgentQualityPolicy, error) {
	decision, err := accountMessageDecision(account, AccountMessageScope{}, AccountMessageModule(module))
	if err != nil {
		return model.AgentQualityPolicy{}, ErrAgentQualityInvalid
	}
	policy := model.AgentQualityPolicy{TenantID: account.TenantID, Platform: platform, AccountID: account.ID, Module: module, AgentID: decision.AgentID, Mode: "observe", MinScore: 50, ValiditySeconds: 86400}
	switch AccountMessageModule(module) {
	case AccountMessageLead:
		policy.BatchWindowSeconds = 180
	case AccountMessageProfile:
		policy.BatchWindowSeconds = 30
	}
	return policy, nil
}

func (s *AgentQualityPolicyService) Get(ctx context.Context, userID, accountID uint, module string) (model.AgentQualityPolicy, error) {
	if err := s.authorize(ctx, userID, accountID, false); err != nil {
		return model.AgentQualityPolicy{}, err
	}
	scope, err := s.policies.Get(ctx, accountID, module)
	if err != nil || scope.Current.ID != 0 {
		return scope.Current, err
	}
	return defaultAgentQualityPolicy(&scope.Account, scope.Channel.Code, module)
}

func (s *AgentQualityPolicyService) Update(ctx context.Context, userID, accountID uint, change AgentQualityPolicyChange) (model.AgentQualityPolicy, error) {
	if err := s.authorize(ctx, userID, accountID, true); err != nil {
		return model.AgentQualityPolicy{}, err
	}
	return s.policies.Revise(ctx, accountID, change.Module, func(scope repository.AgentQualityPolicyScope) (model.AgentQualityPolicy, bool, error) {
		policy, err := defaultAgentQualityPolicy(&scope.Account, scope.Channel.Code, change.Module)
		if err != nil || change.AgentID == 0 || change.AgentID != policy.AgentID {
			return policy, false, ErrAgentQualityInvalid
		}
		previous := scope.Current
		if previous.Version != change.ExpectedVersion {
			return policy, false, ErrAgentQualityConflict
		}
		if previous.Version > 0 {
			policy.MinScore, policy.ValiditySeconds, policy.BatchWindowSeconds = previous.MinScore, previous.ValiditySeconds, previous.BatchWindowSeconds
			policy.CutoverAt, policy.MaxHubID = previous.CutoverAt, previous.MaxHubID
		}
		policy.Version, policy.ChangedBy, policy.Mode, policy.IsCurrent = previous.Version+1, userID, change.Mode, true
		if change.MinScore != nil {
			if change.Module != "lead" || *change.MinScore < 0 || *change.MinScore > 100 {
				return policy, false, ErrAgentQualityInvalid
			}
			policy.MinScore = max(50, *change.MinScore)
		}
		if change.ValiditySeconds != nil {
			if change.Module != "lead" || *change.ValiditySeconds < 1 || *change.ValiditySeconds > 86400 {
				return policy, false, ErrAgentQualityInvalid
			}
			policy.ValiditySeconds = *change.ValiditySeconds
		}
		if change.BatchWindowSeconds != nil {
			if change.Module == "reply" || *change.BatchWindowSeconds < 1 || *change.BatchWindowSeconds > 900 {
				return policy, false, ErrAgentQualityInvalid
			}
			policy.BatchWindowSeconds = *change.BatchWindowSeconds
		}
		switch policy.Mode {
		case "observe":
			if previous.Version != 0 && previous.Mode != "observe" {
				return policy, false, ErrAgentQualityInvalid
			}
		case "paused":
		case "enforce":
			if previous.Mode != "paused" || scope.Account.Status != 1 || s.readyForCutover == nil {
				return policy, false, ErrAgentQualityNotReady
			}
			if err := s.readyForCutover(ctx, previous); err != nil {
				return policy, false, err
			}
		default:
			return policy, false, ErrAgentQualityInvalid
		}
		return policy, policy.Mode == "enforce", nil
	})
}
