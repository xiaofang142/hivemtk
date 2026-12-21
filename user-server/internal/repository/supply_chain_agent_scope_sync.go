package repository

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
)

func reconcileSupplyChainAgentScopesAfterBindingChange(
	ctx context.Context,
	transaction *gorm.DB,
	tenantID uint,
	actorUserID uint,
	reason string,
) error {
	if transaction == nil || tenantID == 0 {
		return nil
	}
	var scopes []model.SupplyChainMatchScopeAuthorization
	if err := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND status = ? AND agent_id > 0", tenantID, model.SupplyChainStatusActive).
		Order("created_at ASC, id ASC").
		Find(&scopes).Error; err != nil {
		return err
	}
	if len(scopes) == 0 {
		return nil
	}
	var bindings []model.SupplyChainAccountBinding
	if err := transaction.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("id ASC").Find(&bindings).Error; err != nil {
		return err
	}
	bindingByAccount := make(map[string]model.SupplyChainAccountBinding, len(bindings))
	agentBoundAccounts := make(map[uint64]map[string]struct{})
	for _, binding := range bindings {
		accountID, ok := canonicalSupplyChainAgentScopeAccountID(binding.ChannelAccountID)
		if !ok {
			continue
		}
		bindingByAccount[accountID] = binding
		if !binding.Enabled || binding.AgentID == 0 {
			continue
		}
		if agentBoundAccounts[binding.AgentID] == nil {
			agentBoundAccounts[binding.AgentID] = make(map[string]struct{})
		}
		agentBoundAccounts[binding.AgentID][accountID] = struct{}{}
	}
	now := time.Now().UTC()
	for index := range scopes {
		scope := &scopes[index]
		explicitAccounts := parseSupplyChainAgentScopeAccountList(scope.ExplicitAccountIDsJSON)
		cleanedExplicit := make([]string, 0, len(explicitAccounts))
		for _, accountID := range explicitAccounts {
			binding, hasBinding := bindingByAccount[accountID]
			if hasBinding {
				if binding.AgentID != scope.AgentID {
					continue
				}
				if binding.Enabled {
					continue
				}
			}
			cleanedExplicit = append(cleanedExplicit, accountID)
		}
		cleanedExplicit = uniqueSortedSupplyChainAgentScopeAccounts(cleanedExplicit)
		effectiveSet := make(map[string]struct{}, len(cleanedExplicit)+len(agentBoundAccounts[scope.AgentID]))
		for accountID := range agentBoundAccounts[scope.AgentID] {
			effectiveSet[accountID] = struct{}{}
		}
		for _, accountID := range cleanedExplicit {
			effectiveSet[accountID] = struct{}{}
		}
		effectiveAccounts := make([]string, 0, len(effectiveSet))
		for accountID := range effectiveSet {
			effectiveAccounts = append(effectiveAccounts, accountID)
		}
		sort.Strings(effectiveAccounts)
		previousEffective := uniqueSortedSupplyChainAgentScopeAccounts(parseSupplyChainAgentScopeAccountList(scope.AccountIDsJSON))
		previousExplicit := uniqueSortedSupplyChainAgentScopeAccounts(parseSupplyChainAgentScopeAccountList(scope.ExplicitAccountIDsJSON))
		groupID := SupplyChainAgentAutoGroupID(tenantID, scope.AgentID)
		if sameSupplyChainAgentScopeAccounts(previousEffective, effectiveAccounts) &&
			sameSupplyChainAgentScopeAccounts(previousExplicit, cleanedExplicit) &&
			scope.GrantedToGroupID == groupID && scope.GroupVersion == 1 {
			continue
		}
		if _, err := ensureSupplyChainAgentNotificationGroup(ctx, transaction, tenantID, scope.AgentID, actorUserID); err != nil {
			return err
		}
		if len(effectiveAccounts) == 0 {
			if _, err := revokeSupplyChainScopeCascade(transaction, tenantID, scope, actorUserID, "binding_changed_scope_empty", now); err != nil {
				return err
			}
			continue
		}
		if _, err := revokeSupplyChainScopeCascade(transaction, tenantID, scope, actorUserID, "binding_changed_scope_recalculated", now); err != nil {
			return err
		}
		explicitJSON, err := json.Marshal(cleanedExplicit)
		if err != nil {
			return err
		}
		effectiveJSON, err := json.Marshal(effectiveAccounts)
		if err != nil {
			return err
		}
		nextScope := model.SupplyChainMatchScopeAuthorization{
			ID:                     uuid.NewString(),
			TenantID:               tenantID,
			AgentID:                scope.AgentID,
			GrantedByUserID:        scope.GrantedByUserID,
			GrantedToGroupID:       groupID,
			GroupVersion:           1,
			ExplicitAccountIDsJSON: string(explicitJSON),
			AccountIDsJSON:         string(effectiveJSON),
			Version:                1,
			Status:                 model.SupplyChainStatusActive,
			EffectiveAt:            &now,
			ExpiresAt:              scope.ExpiresAt,
			AuditCorrelationID:     uuid.NewString(),
		}
		if nextScope.GrantedByUserID == 0 {
			nextScope.GrantedByUserID = actorUserID
		}
		if err := transaction.WithContext(ctx).Create(&nextScope).Error; err != nil {
			return err
		}
		auditReason := strings.TrimSpace(reason)
		if auditReason == "" {
			auditReason = "binding_change_scope_recalculated"
		}
		audit := model.SupplyChainMatchScopeAuditEvent{
			ID:                     uuid.NewString(),
			TenantID:               tenantID,
			AuthorizationID:        nextScope.ID,
			AgentID:                nextScope.AgentID,
			GroupID:                nextScope.GrantedToGroupID,
			AccountIDsJSON:         nextScope.AccountIDsJSON,
			ExplicitAccountIDsJSON: nextScope.ExplicitAccountIDsJSON,
			ActorUserID:            actorUserID,
			Action:                 "grant",
			Reason:                 auditReason,
			ScopeVersion:           nextScope.Version,
			GroupVersion:           nextScope.GroupVersion,
			AuditCorrelationID:     nextScope.AuditCorrelationID,
		}
		if err := transaction.WithContext(ctx).Create(&audit).Error; err != nil {
			return err
		}
	}
	return nil
}

func canonicalSupplyChainAgentScopeAccountID(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	if parsed, err := strconv.ParseUint(trimmed, 10, 32); err == nil && parsed > 0 {
		return strconv.FormatUint(parsed, 10), true
	}
	return trimmed, true
}

func parseSupplyChainAgentScopeAccountList(rawJSON string) []string {
	var values []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawJSON)), &values); err != nil {
		return nil
	}
	accounts := make([]string, 0, len(values))
	for _, value := range values {
		if accountID, ok := canonicalSupplyChainAgentScopeAccountID(value); ok {
			accounts = append(accounts, accountID)
		}
	}
	return accounts
}

func uniqueSortedSupplyChainAgentScopeAccounts(values []string) []string {
	unique := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		accountID, ok := canonicalSupplyChainAgentScopeAccountID(value)
		if !ok {
			continue
		}
		if _, exists := seen[accountID]; exists {
			continue
		}
		seen[accountID] = struct{}{}
		unique = append(unique, accountID)
	}
	sort.Strings(unique)
	return unique
}

func sameSupplyChainAgentScopeAccounts(left, right []string) bool {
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
