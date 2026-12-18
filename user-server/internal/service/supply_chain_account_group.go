package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/supplychain"
	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrSupplyChainAccountGroupIdentityInvalid = errors.New("supply-chain account group identity invalid")
	ErrSupplyChainAccountGroupVersionConflict = errors.New("supply-chain account group version conflict")
	ErrSupplyChainAccountGroupEmployeeInvalid = errors.New("supply-chain account group employee invalid")
	ErrSupplyChainAccountGroupReasonRequired  = errors.New("supply-chain account group audit reason required")
	ErrSupplyChainAccountGroupNotFound        = supplychain.ErrAccountGroupNotFound
	ErrSupplyChainAccountGroupConflict        = supplychain.ErrAccountGroupConflict
	ErrSupplyChainAccountGroupAdminForbidden  = supplychain.ErrAccountGroupAdminForbidden
)

type SupplyChainAccountGroupReplaceRequest struct {
	TenantID          uint     `json:"tenant_id"`
	GroupID           string   `json:"group_id,omitempty"`
	ChannelAccountIDs []string `json:"channel_account_ids"`
	ExpectedVersion   uint     `json:"expected_version"`
	EmployeeUserIDs   []uint   `json:"employee_user_ids"`
	Reason            string   `json:"reason"`
}

type SupplyChainAccountGroupRepository interface {
	IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error)
	FindGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error)
	ListGroups(ctx context.Context, tenantID uint) ([]model.SupplyChainAccountNotificationGroup, error)
	ReplaceMembers(ctx context.Context, actorUserID uint, group model.SupplyChainAccountNotificationGroup, accountIDs []string, members []uint, reason string) (*model.SupplyChainAccountNotificationGroup, error)
}

type SupplyChainAccountGroupService interface {
	Replace(ctx context.Context, actorUserID uint, request SupplyChainAccountGroupReplaceRequest) (*model.SupplyChainAccountNotificationGroup, error)
	List(ctx context.Context, actorUserID uint, tenantID uint) ([]model.SupplyChainAccountNotificationGroup, error)
}

type supplyChainAccountGroupService struct {
	repository SupplyChainAccountGroupRepository
}

func NewSupplyChainAccountGroupService(repository SupplyChainAccountGroupRepository) SupplyChainAccountGroupService {
	return &supplyChainAccountGroupService{repository: repository}
}

func (service *supplyChainAccountGroupService) List(ctx context.Context, actorUserID uint, tenantID uint) ([]model.SupplyChainAccountNotificationGroup, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainMatchSystemScopeForbidden
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 {
		return nil, ErrSupplyChainMatchTenantContextMissing
	}
	if tenantID == 0 || tenantID != contextTenantID || actorUserID == 0 {
		return nil, ErrSupplyChainMatchTenantScopeMismatch
	}
	if service == nil || service.repository == nil {
		return nil, ErrSupplyChainMatchAuthorityUnavailable
	}
	administrator, err := service.repository.IsTenantAdmin(ctx, tenantID, actorUserID)
	if err != nil {
		return nil, err
	}
	if !administrator {
		return nil, ErrSupplyChainAccountGroupAdminForbidden
	}
	return service.repository.ListGroups(ctx, tenantID)
}

func (service *supplyChainAccountGroupService) Replace(ctx context.Context, actorUserID uint, request SupplyChainAccountGroupReplaceRequest) (*model.SupplyChainAccountNotificationGroup, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainMatchSystemScopeForbidden
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 {
		return nil, ErrSupplyChainMatchTenantContextMissing
	}
	if request.TenantID == 0 || request.TenantID != contextTenantID || actorUserID == 0 {
		return nil, ErrSupplyChainMatchTenantScopeMismatch
	}
	if service == nil || service.repository == nil {
		return nil, ErrSupplyChainMatchAuthorityUnavailable
	}
	if request.ExpectedVersion == 0 {
		return nil, ErrSupplyChainAccountGroupEmployeeInvalid
	}
	if strings.TrimSpace(request.Reason) == "" {
		return nil, ErrSupplyChainAccountGroupReasonRequired
	}
	if len(request.EmployeeUserIDs) == 0 {
		return nil, ErrSupplyChainAccountGroupEmployeeInvalid
	}
	accountIDs, err := canonicalSupplyChainGroupAccountIDs(request.ChannelAccountIDs)
	if err != nil {
		return nil, err
	}
	var group *model.SupplyChainAccountNotificationGroup
	if strings.TrimSpace(request.GroupID) != "" {
		group, err = service.repository.FindGroup(ctx, request.TenantID, strings.TrimSpace(request.GroupID))
		if err != nil {
			return nil, err
		}
	}
	if group == nil {
		if strings.TrimSpace(request.GroupID) != "" {
			return nil, ErrSupplyChainAccountGroupIdentityInvalid
		}
		if request.ExpectedVersion != 1 {
			return nil, ErrSupplyChainAccountGroupVersionConflict
		}
		group = &model.SupplyChainAccountNotificationGroup{TenantID: request.TenantID, Version: 1, CreatedBy: actorUserID}
	} else if group.Version != request.ExpectedVersion {
		return nil, ErrSupplyChainAccountGroupVersionConflict
	}
	seen := make(map[uint]struct{}, len(request.EmployeeUserIDs))
	members := make([]uint, 0, len(request.EmployeeUserIDs))
	for _, userID := range request.EmployeeUserIDs {
		if userID == 0 {
			return nil, ErrSupplyChainAccountGroupEmployeeInvalid
		}
		if _, exists := seen[userID]; exists {
			return nil, ErrSupplyChainAccountGroupEmployeeInvalid
		}
		seen[userID] = struct{}{}
		members = append(members, userID)
	}
	if group.ID != 0 {
		group.Version++
	}
	result, err := service.repository.ReplaceMembers(ctx, actorUserID, *group, accountIDs, members, strings.TrimSpace(request.Reason))
	if errors.Is(err, supplychain.ErrAccountGroupNotFound) {
		return nil, ErrSupplyChainAccountGroupNotFound
	}
	if errors.Is(err, supplychain.ErrAccountGroupConflict) {
		return nil, ErrSupplyChainAccountGroupConflict
	}
	if errors.Is(err, supplychain.ErrAccountGroupAdminForbidden) {
		return nil, ErrSupplyChainAccountGroupAdminForbidden
	}
	return result, err
}

func canonicalSupplyChainGroupAccountIDs(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrSupplyChainMatchAccountsRequired
	}
	seen := make(map[string]struct{}, len(values))
	accounts := make([]string, 0, len(values))
	for _, value := range values {
		accountID := strings.TrimSpace(value)
		parsed, err := strconv.ParseUint(accountID, 10, 32)
		if err != nil || parsed == 0 {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		accountID = strconv.FormatUint(parsed, 10)
		if _, exists := seen[accountID]; exists {
			return nil, ErrSupplyChainMatchAccountInvalid
		}
		seen[accountID] = struct{}{}
		accounts = append(accounts, accountID)
	}
	sort.Strings(accounts)
	return accounts, nil
}
