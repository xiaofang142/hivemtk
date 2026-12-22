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

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrSupplyChainScopeAdminForbidden        = repository.ErrSupplyChainScopeAdminForbidden
	ErrSupplyChainScopeNotFound              = repository.ErrSupplyChainScopeNotFound
	ErrSupplyChainScopeVersionConflict       = repository.ErrSupplyChainScopeVersionConflict
	ErrSupplyChainScopeRepositoryUnavailable = repository.ErrSupplyChainScopeUnavailable
	ErrSupplyChainScopeReasonRequired        = errors.New("supply-chain scope reason required")
	ErrSupplyChainScopeGroupRequired         = errors.New("supply-chain scope group required")
	ErrSupplyChainScopeAgentRequired         = errors.New("supply-chain scope agent required")
	ErrSupplyChainScopeAgentNotFound         = errors.New("supply-chain scope agent not found")
	ErrSupplyChainScopeAgentInvalid          = errors.New("supply-chain scope agent invalid")
	ErrSupplyChainScopeAccountBindingInvalid = errors.New("supply-chain scope account binding invalid")
	ErrSupplyChainScopeExpiryInvalid         = errors.New("supply-chain scope expiry invalid")
	ErrSupplyChainScopeVersionInvalid        = errors.New("supply-chain scope version invalid")
)

type SupplyChainScopeGrantRequest struct {
	TenantID     uint       `json:"tenant_id"`
	AgentID      uint64     `json:"agent_id"`
	GroupID      string     `json:"group_id,omitempty"`
	AccountIDs   []string   `json:"account_ids"`
	Reason       string     `json:"reason"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Version      uint       `json:"version,omitempty"`
	GroupVersion uint       `json:"group_version,omitempty"`
}

type SupplyChainScopeAdminService interface {
	Grant(ctx context.Context, actorUserID uint, request SupplyChainScopeGrantRequest) (*model.SupplyChainMatchScopeAuthorization, error)
	Revoke(ctx context.Context, actorUserID uint, tenantID uint, id, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	List(ctx context.Context, actorUserID, tenantID uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error)
}

type supplyChainScopeAdminService struct {
	repository repository.SupplyChainScopeAdminRepository
	accounts   repository.ChannelAccountRepository
}

func NewSupplyChainScopeAdminService(scopeRepository repository.SupplyChainScopeAdminRepository, accounts repository.ChannelAccountRepository) SupplyChainScopeAdminService {
	return &supplyChainScopeAdminService{repository: scopeRepository, accounts: accounts}
}

func (service *supplyChainScopeAdminService) Grant(ctx context.Context, actorUserID uint, request SupplyChainScopeGrantRequest) (*model.SupplyChainMatchScopeAuthorization, error) {
	if err := service.validateScopeContext(ctx, request.TenantID, actorUserID); err != nil {
		if errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
			entityID := strings.TrimSpace(request.GroupID)
			if request.AgentID > 0 {
				entityID = strconv.FormatUint(request.AgentID, 10)
			}
			recordSupplyChainServiceRejection(service.repository, ctx, request.TenantID, "scope", entityID, actorUserID, "grant", "forbidden")
		}
		return nil, err
	}
	if request.AgentID == 0 {
		return nil, ErrSupplyChainScopeAgentRequired
	}
	if strings.TrimSpace(request.Reason) == "" {
		return nil, ErrSupplyChainScopeReasonRequired
	}
	if request.ExpiresAt != nil && !request.ExpiresAt.After(time.Now()) {
		return nil, ErrSupplyChainScopeExpiryInvalid
	}
	requestedAccountIDs, err := parseSupplyChainScopeAccountIDs(request.AccountIDs)
	if err != nil {
		return nil, err
	}
	agent, err := service.repository.FindAgent(ctx, request.TenantID, request.AgentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainScopeAgentNotFound
		}
		return nil, fmt.Errorf("load supply-chain scope agent: %w", err)
	}
	if agent == nil || agent.TenantID != request.TenantID || agent.ID != request.AgentID {
		return nil, ErrSupplyChainScopeAgentNotFound
	}
	if agent.Version == 0 || agent.Status == model.SupplyChainStatusRevoked {
		return nil, ErrSupplyChainScopeAgentInvalid
	}
	bindings, err := service.repository.ListBindings(ctx, request.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list supply-chain account bindings: %w", err)
	}
	bindingByAccount := make(map[string]model.SupplyChainAccountBinding, len(bindings))
	agentBoundAccounts := make(map[string]struct{})
	for _, binding := range bindings {
		accountID, ok := supplyChainCanonicalScopeAccountID(binding.ChannelAccountID)
		if !ok {
			continue
		}
		bindingByAccount[accountID] = binding
		if binding.Enabled && binding.AgentID == agent.ID {
			agentBoundAccounts[accountID] = struct{}{}
		}
	}
	explicitAccounts := make([]string, 0, len(requestedAccountIDs))
	for _, accountID := range requestedAccountIDs {
		if binding, exists := bindingByAccount[accountID]; exists && binding.Enabled {
			if binding.TenantID != request.TenantID {
				return nil, ErrSupplyChainScopeAccountBindingInvalid
			}
			if binding.AgentID == agent.ID {
				continue
			}
		}
		explicitAccounts = append(explicitAccounts, accountID)
	}
	explicitAccounts = uniqueSortedSupplyChainScopeAccountIDs(explicitAccounts)
	effectiveSet := make(map[string]struct{}, len(agentBoundAccounts)+len(explicitAccounts))
	for accountID := range agentBoundAccounts {
		effectiveSet[accountID] = struct{}{}
	}
	for _, accountID := range explicitAccounts {
		effectiveSet[accountID] = struct{}{}
	}
	effectiveAccounts := make([]string, 0, len(effectiveSet))
	for accountID := range effectiveSet {
		effectiveAccounts = append(effectiveAccounts, accountID)
	}
	sort.Strings(effectiveAccounts)
	if len(effectiveAccounts) == 0 {
		return nil, ErrSupplyChainMatchAccountsRequired
	}
	if service.accounts == nil || !service.accounts.Available() {
		return nil, ErrSupplyChainMatchAuthorityUnavailable
	}
	accountNumericIDs := make([]uint, 0, len(effectiveAccounts))
	for _, accountID := range effectiveAccounts {
		parsed, parseErr := strconv.ParseUint(accountID, 10, 32)
		if parseErr != nil || parsed == 0 {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		accountNumericIDs = append(accountNumericIDs, uint(parsed))
	}
	accounts, err := service.accounts.GetByIDs(ctx, request.TenantID, accountNumericIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainMatchScopeDenied, err)
	}
	if len(accounts) != len(effectiveAccounts) {
		return nil, ErrSupplyChainMatchAccountInvalid
	}
	for _, account := range accounts {
		if account.TenantID != request.TenantID || account.Status != 1 {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
	}
	group, err := service.repository.EnsureAgentNotificationGroup(ctx, request.TenantID, agent.ID, actorUserID)
	if err != nil {
		return nil, fmt.Errorf("ensure supply-chain agent notification group: %w", err)
	}
	if group == nil || group.TenantID != request.TenantID ||
		group.GroupID != repository.SupplyChainAgentAutoGroupID(request.TenantID, agent.ID) || group.Version == 0 {
		return nil, ErrSupplyChainScopeVersionInvalid
	}
	accountJSON, err := json.Marshal(effectiveAccounts)
	if err != nil {
		return nil, err
	}
	explicitJSON, err := json.Marshal(explicitAccounts)
	if err != nil {
		return nil, err
	}
	correlationID := uuid.NewString()
	now := time.Now().UTC()
	grant := model.SupplyChainMatchScopeAuthorization{
		ID: uuid.NewString(), TenantID: request.TenantID, AgentID: agent.ID,
		GrantedByUserID: actorUserID, GrantedToGroupID: group.GroupID, GroupVersion: group.Version,
		ExplicitAccountIDsJSON: string(explicitJSON), AccountIDsJSON: string(accountJSON),
		Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &now,
		ExpiresAt: request.ExpiresAt, AuditCorrelationID: correlationID,
	}
	audit := model.SupplyChainMatchScopeAuditEvent{
		ID: uuid.NewString(), TenantID: request.TenantID, AuthorizationID: grant.ID,
		AgentID: grant.AgentID, GroupID: grant.GrantedToGroupID,
		AccountIDsJSON: grant.AccountIDsJSON, ExplicitAccountIDsJSON: grant.ExplicitAccountIDsJSON,
		ActorUserID: actorUserID, Action: "grant", Reason: strings.TrimSpace(request.Reason),
		ScopeVersion: grant.Version, GroupVersion: grant.GroupVersion, AuditCorrelationID: correlationID,
	}
	return service.repository.Grant(ctx, grant, audit)
}

func (service *supplyChainScopeAdminService) Revoke(ctx context.Context, actorUserID uint, tenantID uint, id, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if err := service.validateScopeContext(ctx, tenantID, actorUserID); err != nil {
		if errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
			recordSupplyChainServiceRejection(service.repository, ctx, tenantID, "scope", strings.TrimSpace(id), actorUserID, "revoke", "forbidden")
		}
		return nil, err
	}
	if strings.TrimSpace(reason) == "" {
		return nil, ErrSupplyChainScopeReasonRequired
	}
	if strings.TrimSpace(id) == "" || version == 0 {
		return nil, ErrSupplyChainScopeVersionInvalid
	}
	return service.repository.Revoke(ctx, tenantID, strings.TrimSpace(id), actorUserID, strings.TrimSpace(reason), version)
}

func (service *supplyChainScopeAdminService) List(ctx context.Context, actorUserID, tenantID uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error) {
	if err := service.validateScopeContext(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	return service.repository.List(ctx, tenantID, agentID)
}

func (service *supplyChainScopeAdminService) validateScopeContext(ctx context.Context, tenantID, actorUserID uint) error {
	if ctx == nil {
		return ErrSupplyChainMatchTenantContextMissing
	}
	if tenant.IsSystemScope(ctx) {
		return ErrSupplyChainMatchSystemScopeForbidden
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 {
		return ErrSupplyChainMatchTenantContextMissing
	}
	if tenantID == 0 || contextTenantID != tenantID {
		return ErrSupplyChainMatchTenantScopeMismatch
	}
	if actorUserID == 0 {
		return ErrSupplyChainMatchActorRequired
	}
	if service == nil || service.repository == nil {
		return ErrSupplyChainMatchAuthorityUnavailable
	}
	isTenantAdmin, err := service.repository.IsTenantAdmin(ctx, tenantID, actorUserID)
	if err != nil {
		return fmt.Errorf("verify tenant administrator: %w", err)
	}
	if !isTenantAdmin {
		return ErrSupplyChainScopeAdminForbidden
	}
	return nil
}

type supplyChainRejectionAuditor interface {
	RecordRejectedAction(context.Context, uint, string, string, uint, string, string) error
}

func recordSupplyChainServiceRejection(target any, ctx context.Context, tenantID uint, entityType, entityID string, actorUserID uint, action, code string) {
	auditor, ok := target.(supplyChainRejectionAuditor)
	if !ok || auditor == nil {
		return
	}
	_ = auditor.RecordRejectedAction(ctx, tenantID, entityType, entityID, actorUserID, action, code)
}

func parseSupplyChainScopeAccountIDs(values []string) ([]string, error) {
	ids := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		accountID, ok := supplyChainCanonicalScopeAccountID(value)
		if !ok {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		if _, exists := seen[accountID]; exists {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		seen[accountID] = struct{}{}
		ids = append(ids, accountID)
	}
	return ids, nil
}

func supplyChainCanonicalScopeAccountID(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	parsed, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil || parsed == 0 {
		return "", false
	}
	return strconv.FormatUint(parsed, 10), true
}

func uniqueSortedSupplyChainScopeAccountIDs(values []string) []string {
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	unique := make([]string, 0, len(sorted))
	for _, value := range sorted {
		if len(unique) > 0 && unique[len(unique)-1] == value {
			continue
		}
		unique = append(unique, value)
	}
	return unique
}
