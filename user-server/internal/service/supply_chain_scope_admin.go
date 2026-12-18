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
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

var (
	ErrSupplyChainScopeAdminForbidden        = repository.ErrSupplyChainScopeAdminForbidden
	ErrSupplyChainScopeNotFound              = repository.ErrSupplyChainScopeNotFound
	ErrSupplyChainScopeVersionConflict       = repository.ErrSupplyChainScopeVersionConflict
	ErrSupplyChainScopeRepositoryUnavailable = repository.ErrSupplyChainScopeUnavailable
	ErrSupplyChainScopeReasonRequired        = errors.New("supply-chain scope reason required")
	ErrSupplyChainScopeGroupRequired         = errors.New("supply-chain scope group required")
	ErrSupplyChainScopeExpiryInvalid         = errors.New("supply-chain scope expiry invalid")
	ErrSupplyChainScopeVersionInvalid        = errors.New("supply-chain scope version invalid")
)

type SupplyChainScopeGrantRequest struct {
	TenantID     uint       `json:"tenant_id"`
	GroupID      string     `json:"group_id"`
	AccountIDs   []string   `json:"account_ids"`
	Reason       string     `json:"reason"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Version      uint       `json:"version"`
	GroupVersion uint       `json:"group_version"`
}

type SupplyChainScopeAdminService interface {
	Grant(ctx context.Context, actorUserID uint, request SupplyChainScopeGrantRequest) (*model.SupplyChainMatchScopeAuthorization, error)
	Revoke(ctx context.Context, actorUserID uint, tenantID uint, id, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	List(ctx context.Context, actorUserID, tenantID uint) ([]model.SupplyChainMatchScopeAuthorization, error)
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
			recordSupplyChainServiceRejection(service.repository, ctx, request.TenantID, "scope", strings.TrimSpace(request.GroupID), actorUserID, "grant", "forbidden")
		}
		return nil, err
	}
	if strings.TrimSpace(request.GroupID) == "" {
		return nil, ErrSupplyChainScopeGroupRequired
	}
	if strings.TrimSpace(request.Reason) == "" {
		return nil, ErrSupplyChainScopeReasonRequired
	}
	if request.Version != 1 {
		return nil, ErrSupplyChainScopeVersionInvalid
	}
	if request.GroupVersion == 0 {
		return nil, ErrSupplyChainScopeVersionInvalid
	}
	if request.ExpiresAt != nil && !request.ExpiresAt.After(time.Now()) {
		return nil, ErrSupplyChainScopeExpiryInvalid
	}
	accountIDs, err := parseSupplyChainScopeAccountIDs(request.AccountIDs)
	if err != nil {
		return nil, err
	}
	if service.accounts == nil || !service.accounts.Available() {
		return nil, ErrSupplyChainMatchAuthorityUnavailable
	}
	accounts, err := service.accounts.GetByIDs(ctx, request.TenantID, accountIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainMatchScopeDenied, err)
	}
	if len(accounts) != len(accountIDs) {
		return nil, ErrSupplyChainMatchAccountInvalid
	}
	for _, account := range accounts {
		if account.TenantID != request.TenantID || account.Status != 1 {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
	}
	bindings, err := service.repository.FindBindings(ctx, request.TenantID, accountIDsAsStrings(accountIDs))
	if err != nil {
		return nil, fmt.Errorf("verify account notification groups: %w", err)
	}
	if len(bindings) != len(accountIDs) {
		return nil, ErrSupplyChainMatchAccountInvalid
	}
	for _, binding := range bindings {
		if binding.TenantID != request.TenantID || !binding.Enabled || binding.Version == 0 ||
			binding.ChannelAccountID == "" || binding.AccountGroupID != strings.TrimSpace(request.GroupID) ||
			binding.AccountGroupVersion != request.GroupVersion {
			return nil, ErrSupplyChainScopeVersionInvalid
		}
	}
	canonicalAccountIDs := make([]string, len(accountIDs))
	for index, accountID := range accountIDs {
		canonicalAccountIDs[index] = strconv.FormatUint(uint64(accountID), 10)
	}
	accountJSON, err := json.Marshal(canonicalAccountIDs)
	if err != nil {
		return nil, err
	}
	correlationID := uuid.NewString()
	now := time.Now()
	grant := model.SupplyChainMatchScopeAuthorization{
		ID: uuid.NewString(), TenantID: request.TenantID, GrantedByUserID: actorUserID,
		GrantedToGroupID: strings.TrimSpace(request.GroupID), GroupVersion: request.GroupVersion, AccountIDsJSON: string(accountJSON),
		Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &now,
		ExpiresAt: request.ExpiresAt, AuditCorrelationID: correlationID,
	}
	audit := model.SupplyChainMatchScopeAuditEvent{
		ID: uuid.NewString(), TenantID: request.TenantID, AuthorizationID: grant.ID,
		GroupID: grant.GrantedToGroupID, AccountIDsJSON: grant.AccountIDsJSON,
		ActorUserID: actorUserID, Action: "grant", Reason: strings.TrimSpace(request.Reason),
		ScopeVersion: grant.Version, GroupVersion: grant.GroupVersion, AuditCorrelationID: correlationID,
	}
	return service.repository.Grant(ctx, grant, audit)
}

func accountIDsAsStrings(accountIDs []uint) []string {
	stringIDs := make([]string, len(accountIDs))
	for index, accountID := range accountIDs {
		stringIDs[index] = strconv.FormatUint(uint64(accountID), 10)
	}
	return stringIDs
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

func (service *supplyChainScopeAdminService) List(ctx context.Context, actorUserID, tenantID uint) ([]model.SupplyChainMatchScopeAuthorization, error) {
	if err := service.validateScopeContext(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	return service.repository.List(ctx, tenantID)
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

func parseSupplyChainScopeAccountIDs(values []string) ([]uint, error) {
	if len(values) == 0 {
		return nil, ErrSupplyChainMatchAccountsRequired
	}
	ids := make([]uint, 0, len(values))
	seen := make(map[uint]struct{}, len(values))
	for _, value := range values {
		parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
		if err != nil || parsed == 0 {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		id := uint(parsed)
		if _, exists := seen[id]; exists {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}
