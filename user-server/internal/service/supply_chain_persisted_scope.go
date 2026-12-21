package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type SupplyChainPersistedScopeReader interface {
	FindScope(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error)
	FindAssignments(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountGroupAssignment, error)
	FindNotificationGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error)
	FindAgent(ctx context.Context, tenantID uint, agentID uint64) (*model.SupplyChainAgent, error)
}

type SupplyChainPersistedMatchScopeVerifier struct {
	reader SupplyChainPersistedScopeReader
	nowFn  func() time.Time
}

func NewSupplyChainPersistedMatchScopeVerifier(reader SupplyChainPersistedScopeReader, nowFn func() time.Time) *SupplyChainPersistedMatchScopeVerifier {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SupplyChainPersistedMatchScopeVerifier{reader: reader, nowFn: nowFn}
}

func (verifier *SupplyChainPersistedMatchScopeVerifier) VerifyMatchScope(ctx context.Context, request SupplyChainMatchScopeRequest) error {
	if verifier == nil || verifier.reader == nil || verifier.nowFn == nil {
		return ErrSupplyChainMatchAuthorityUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return ErrSupplyChainMatchScopeDenied
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != request.TenantID || request.ActorUserID == 0 {
		return ErrSupplyChainMatchScopeDenied
	}
	if request.AuthorizationID == "" || request.Version == 0 {
		return ErrSupplyChainMatchScopeDenied
	}

	requestedAccountIDs, err := canonicalSupplyChainAccountIDs(request.ChannelAccountIDs)
	if err != nil {
		return ErrSupplyChainMatchScopeDenied
	}
	authorization, err := verifier.reader.FindScope(ctx, request.TenantID, request.AuthorizationID, request.Version)
	if err != nil {
		return errors.Join(ErrSupplyChainMatchScopeDenied, err)
	}
	now := verifier.nowFn()
	if authorization == nil || authorization.ID != request.AuthorizationID || authorization.TenantID != request.TenantID ||
		authorization.Version != request.Version || authorization.Status != model.SupplyChainStatusActive ||
		authorization.GrantedToGroupID == "" || authorization.GroupVersion == 0 ||
		(authorization.EffectiveAt != nil && now.Before(*authorization.EffectiveAt)) ||
		(authorization.ExpiresAt != nil && !now.Before(*authorization.ExpiresAt)) {
		return ErrSupplyChainMatchScopeDenied
	}
	legacyScope := authorization.AgentID == 0
	if !legacyScope {
		if repository.SupplyChainAgentAutoGroupID(request.TenantID, authorization.AgentID) != authorization.GrantedToGroupID {
			return ErrSupplyChainMatchScopeDenied
		}
		agent, err := verifier.reader.FindAgent(ctx, request.TenantID, authorization.AgentID)
		if err != nil {
			return errors.Join(ErrSupplyChainMatchScopeDenied, err)
		}
		if agent == nil || agent.TenantID != request.TenantID || agent.ID != authorization.AgentID ||
			agent.Status != model.SupplyChainStatusActive || agent.Version == 0 {
			return ErrSupplyChainMatchScopeDenied
		}
	}
	group, err := verifier.reader.FindNotificationGroup(ctx, request.TenantID, authorization.GrantedToGroupID)
	if err != nil {
		return errors.Join(ErrSupplyChainMatchScopeDenied, err)
	}
	if group == nil || group.TenantID != request.TenantID || group.GroupID != authorization.GrantedToGroupID || group.Version != authorization.GroupVersion {
		return ErrSupplyChainMatchScopeDenied
	}

	var authorizedAccountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &authorizedAccountIDs); err != nil {
		return ErrSupplyChainMatchScopeDenied
	}
	authorizedAccounts, err := canonicalSupplyChainAccountIDs(authorizedAccountIDs)
	if err != nil || !sameSupplyChainAccountIDs(requestedAccountIDs, authorizedAccounts) {
		return ErrSupplyChainMatchScopeDenied
	}

	bindings, err := verifier.reader.FindBindings(ctx, request.TenantID, requestedAccountIDs)
	if err != nil {
		return errors.Join(ErrSupplyChainMatchScopeDenied, err)
	}
	assignments, err := verifier.reader.FindAssignments(ctx, request.TenantID, requestedAccountIDs)
	if err != nil {
		return errors.Join(ErrSupplyChainMatchScopeDenied, err)
	}
	assignmentByAccount := make(map[string]model.SupplyChainAccountGroupAssignment, len(assignments))
	for _, assignment := range assignments {
		if assignment.TenantID != request.TenantID || !containsSupplyChainAccountID(requestedAccountIDs, assignment.ChannelAccountID) {
			continue
		}
		assignmentByAccount[strings.TrimSpace(assignment.ChannelAccountID)] = assignment
	}
	activeAgentCache := make(map[uint64]bool)
	agentActive := func(agentID uint64) (bool, error) {
		if agentID == 0 {
			return false, nil
		}
		if active, exists := activeAgentCache[agentID]; exists {
			return active, nil
		}
		agent, agentErr := verifier.reader.FindAgent(ctx, request.TenantID, agentID)
		if agentErr != nil {
			return false, agentErr
		}
		active := agent != nil && agent.TenantID == request.TenantID && agent.ID == agentID &&
			agent.Status == model.SupplyChainStatusActive && agent.Version > 0
		activeAgentCache[agentID] = active
		return active, nil
	}
	for _, binding := range bindings {
		if binding.TenantID != request.TenantID || strings.TrimSpace(binding.ChannelAccountID) == "" ||
			!containsSupplyChainAccountID(requestedAccountIDs, binding.ChannelAccountID) {
			return ErrSupplyChainMatchScopeDenied
		}
		if !binding.Enabled {
			continue
		}
		if binding.Version == 0 || binding.AccountGroupID == "" || binding.AccountGroupVersion == 0 {
			return ErrSupplyChainMatchScopeDenied
		}
		if legacyScope {
			active, agentErr := agentActive(binding.AgentID)
			if agentErr != nil {
				return errors.Join(ErrSupplyChainMatchScopeDenied, agentErr)
			}
			if !active {
				return ErrSupplyChainMatchScopeDenied
			}
			assignment, ok := assignmentByAccount[strings.TrimSpace(binding.ChannelAccountID)]
			if !ok || assignment.GroupID != binding.AccountGroupID || assignment.GroupVersion != binding.AccountGroupVersion {
				return ErrSupplyChainMatchScopeDenied
			}
			continue
		}
		if binding.AgentID != authorization.AgentID ||
			binding.AccountGroupID != authorization.GrantedToGroupID ||
			binding.AccountGroupVersion != authorization.GroupVersion {
			return ErrSupplyChainMatchScopeDenied
		}
		assignment, ok := assignmentByAccount[strings.TrimSpace(binding.ChannelAccountID)]
		if !ok || assignment.GroupID != authorization.GrantedToGroupID || assignment.GroupVersion != authorization.GroupVersion {
			return ErrSupplyChainMatchScopeDenied
		}
	}
	return nil
}

func canonicalSupplyChainAccountIDs(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrSupplyChainMatchAccountsRequired
	}
	canonicalIDs := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		accountID, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
		if err != nil || accountID == 0 {
			return nil, fmt.Errorf("invalid channel account ID")
		}
		canonicalID := strconv.FormatUint(accountID, 10)
		if _, exists := seen[canonicalID]; exists {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		seen[canonicalID] = struct{}{}
		canonicalIDs = append(canonicalIDs, canonicalID)
	}
	sort.Strings(canonicalIDs)
	return canonicalIDs, nil
}

func sameSupplyChainAccountIDs(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func containsSupplyChainAccountID(accountIDs []string, target string) bool {
	index := sort.SearchStrings(accountIDs, target)
	return index < len(accountIDs) && accountIDs[index] == target
}
