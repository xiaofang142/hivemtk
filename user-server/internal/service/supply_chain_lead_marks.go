package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const SupplyChainLeadMarkMessageIDLimit = repository.SupplyChainLeadMarkMessageHubIDLimit

var (
	ErrSupplyChainLeadMarkInputInvalid = errors.New("supply-chain lead mark input invalid")
	ErrSupplyChainLeadMarkScopeInvalid = errors.New("supply-chain lead mark scope invalid")
)

type SupplyChainLeadMarkRequest struct {
	TenantID      uint
	ViewerUserID  uint
	MessageHubIDs []int64
}

type SupplyChainLeadMark struct {
	MessageHubID int64
	IsLead       bool
	Roles        []string
	ItemCount    int64
}

type SupplyChainLeadMarkRepository interface {
	ListSupplyChainLeadMarkCandidates(context.Context, uint, []int64) ([]repository.SupplyChainLeadMarkCandidateRow, error)
	LoadSupplyChainLeadMarkMessageHubs(context.Context, uint, []int64) (map[int64]model.MessageHub, error)
	ResolveSupplyChainLeadMarkCustomer(context.Context, uint, string, string, string) (*model.Customer, error)
}

type SupplyChainLeadMarkService interface {
	ListSupplyChainLeadMarks(context.Context, SupplyChainLeadMarkRequest) ([]SupplyChainLeadMark, error)
}

type supplyChainLeadMarkService struct {
	leadMarkRepository SupplyChainLeadMarkRepository
	permission         *CustomerPermissionService
	sourceResolver     *SupplyChainQuerySourcePermissionResolver
}

func NewSupplyChainLeadMarkService(
	leadMarkRepository SupplyChainLeadMarkRepository,
	permission *CustomerPermissionService,
	sourceResolver *SupplyChainQuerySourcePermissionResolver,
) SupplyChainLeadMarkService {
	return &supplyChainLeadMarkService{
		leadMarkRepository: leadMarkRepository,
		permission:         permission,
		sourceResolver:     sourceResolver,
	}
}

func (service *supplyChainLeadMarkService) ListSupplyChainLeadMarks(
	ctx context.Context,
	request SupplyChainLeadMarkRequest,
) ([]SupplyChainLeadMark, error) {
	if service == nil || service.leadMarkRepository == nil || service.permission == nil || service.sourceResolver == nil ||
		!validSupplyChainLeadMarkRequestScope(ctx, request) {
		return nil, ErrSupplyChainLeadMarkScopeInvalid
	}
	messageHubIDs, valid := normalizeSupplyChainLeadMarkMessageHubIDs(request.MessageHubIDs)
	if !valid {
		return nil, ErrSupplyChainLeadMarkInputInvalid
	}
	scope, err := service.permission.ResolveSupplyChainObjectScope(ctx, request.ViewerUserID)
	if err != nil {
		return nil, ErrSupplyChainLeadMarkScopeInvalid
	}
	if !hasSupplyChainLeadMarkScope(scope, request.ViewerUserID) {
		return []SupplyChainLeadMark{}, nil
	}
	candidates, err := service.leadMarkRepository.ListSupplyChainLeadMarkCandidates(ctx, request.TenantID, messageHubIDs)
	if err != nil {
		return nil, mapSupplyChainLeadMarkRepositoryError(err)
	}
	if len(candidates) == 0 {
		return []SupplyChainLeadMark{}, nil
	}
	hubs, err := service.leadMarkRepository.LoadSupplyChainLeadMarkMessageHubs(ctx, request.TenantID, messageHubIDs)
	if err != nil {
		return nil, mapSupplyChainLeadMarkRepositoryError(err)
	}
	customerResolutions := make(map[supplyChainLeadMarkCustomerKey]supplyChainLeadMarkCustomerResolution)
	accumulators := make(map[int64]*supplyChainLeadMarkAccumulator)
	for _, candidate := range candidates {
		taskChannelAccountID := strings.TrimSpace(candidate.TaskChannelAccountID)
		itemID := strings.TrimSpace(candidate.ItemID)
		itemRole := strings.TrimSpace(candidate.ItemRole)
		itemCustomerID := strings.TrimSpace(candidate.ItemCustomerID)
		itemSourceAccountID := strings.TrimSpace(candidate.ItemSourceAccountID)
		if taskChannelAccountID == "" || itemSourceAccountID != taskChannelAccountID ||
			itemID == "" || itemCustomerID == "" ||
			(itemRole != model.SupplyChainRoleBuyer && itemRole != model.SupplyChainRoleSeller) {
			continue
		}
		hub, exists := hubs[candidate.MessageHubID]
		if !exists || !validSupplyChainLeadMarkMessageHub(hub, request.TenantID, candidate.MessageHubID) ||
			!supplyChainLeadMarkScopeAllowsAccount(scope, taskChannelAccountID) {
			continue
		}
		sourceAllowed, err := service.sourceResolver.AuthorizeSupplyChainQuerySource(
			ctx,
			request.TenantID,
			request.ViewerUserID,
			scope,
			repository.SupplyChainQuerySourceReference{
				AccountID: taskChannelAccountID,
				SessionID: strings.TrimSpace(hub.ConversationID),
				MessageID: strconv.FormatUint(uint64(hub.ID), 10),
				AuthorID:  strings.TrimSpace(hub.SenderID),
			},
		)
		if err != nil {
			return nil, mapSupplyChainLeadMarkRepositoryError(err)
		}
		if !sourceAllowed {
			continue
		}
		cacheKey := supplyChainLeadMarkCustomerKey{
			itemID:          itemID,
			customerID:      itemCustomerID,
			sourceAccountID: itemSourceAccountID,
		}
		resolution, cached := customerResolutions[cacheKey]
		if !cached {
			customer, resolveErr := service.leadMarkRepository.ResolveSupplyChainLeadMarkCustomer(
				ctx, request.TenantID, itemID, itemCustomerID, itemSourceAccountID,
			)
			if resolveErr != nil {
				if errors.Is(resolveErr, repository.ErrSupplyChainNotificationDetailForbidden) ||
					errors.Is(resolveErr, gorm.ErrRecordNotFound) {
					customerResolutions[cacheKey] = supplyChainLeadMarkCustomerResolution{}
					continue
				}
				return nil, mapSupplyChainLeadMarkRepositoryError(resolveErr)
			}
			allowed := validSupplyChainLeadMarkCustomer(customer, request.TenantID) &&
				service.permission.CanAccess(scope, customer)
			resolution = supplyChainLeadMarkCustomerResolution{allowed: allowed}
			customerResolutions[cacheKey] = resolution
		}
		if !resolution.allowed {
			continue
		}
		accumulator := accumulators[candidate.MessageHubID]
		if accumulator == nil {
			accumulator = &supplyChainLeadMarkAccumulator{
				roles:   make(map[string]struct{}),
				itemIDs: make(map[string]struct{}),
			}
			accumulators[candidate.MessageHubID] = accumulator
		}
		accumulator.roles[itemRole] = struct{}{}
		accumulator.itemIDs[itemID] = struct{}{}
	}
	marks := make([]SupplyChainLeadMark, 0, len(accumulators))
	for _, messageHubID := range messageHubIDs {
		accumulator, exists := accumulators[messageHubID]
		if !exists {
			continue
		}
		roles := make([]string, 0, len(accumulator.roles))
		for role := range accumulator.roles {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		marks = append(marks, SupplyChainLeadMark{
			MessageHubID: messageHubID,
			IsLead:       true,
			Roles:        roles,
			ItemCount:    int64(len(accumulator.itemIDs)),
		})
	}
	return marks, nil
}

type supplyChainLeadMarkCustomerKey struct {
	itemID          string
	customerID      string
	sourceAccountID string
}

type supplyChainLeadMarkCustomerResolution struct {
	allowed bool
}

type supplyChainLeadMarkAccumulator struct {
	roles   map[string]struct{}
	itemIDs map[string]struct{}
}

func validSupplyChainLeadMarkRequestScope(ctx context.Context, request SupplyChainLeadMarkRequest) bool {
	if ctx == nil || request.TenantID == 0 || request.ViewerUserID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == request.TenantID
}

func normalizeSupplyChainLeadMarkMessageHubIDs(messageHubIDs []int64) ([]int64, bool) {
	if len(messageHubIDs) == 0 || len(messageHubIDs) > SupplyChainLeadMarkMessageIDLimit {
		return nil, false
	}
	normalized := make([]int64, 0, len(messageHubIDs))
	seen := make(map[int64]struct{}, len(messageHubIDs))
	for _, messageHubID := range messageHubIDs {
		if messageHubID <= 0 {
			return nil, false
		}
		if _, exists := seen[messageHubID]; exists {
			continue
		}
		seen[messageHubID] = struct{}{}
		normalized = append(normalized, messageHubID)
	}
	if len(normalized) == 0 {
		return nil, false
	}
	return normalized, true
}

func hasSupplyChainLeadMarkScope(scope CustomerDataScope, viewerUserID uint) bool {
	if scope.UserID != viewerUserID {
		return false
	}
	if scope.AllAccounts {
		return true
	}
	if !scope.RestrictedAccounts && len(scope.AccountRules) == 0 {
		return false
	}
	if len(scope.AccountIDs) == 0 && len(scope.AccountRules) == 0 {
		return false
	}
	return true
}

func validSupplyChainLeadMarkMessageHub(hub model.MessageHub, tenantID uint, messageHubID int64) bool {
	if hub.TenantID != tenantID || hub.ID == 0 || int64(hub.ID) != messageHubID {
		return false
	}
	if hub.Direction != "inbound" || hub.RecalledAt != nil || hub.DeletedAt.Valid {
		return false
	}
	return strings.TrimSpace(hub.GroupCode) != "" &&
		strings.TrimSpace(hub.MsgID) != "" &&
		strings.TrimSpace(hub.AccountID) != "" &&
		strings.TrimSpace(hub.ConversationID) != "" &&
		strings.TrimSpace(hub.SenderID) != ""
}

func validSupplyChainLeadMarkCustomer(customer *model.Customer, tenantID uint) bool {
	if customer == nil || customer.TenantID != tenantID {
		return false
	}
	return strings.TrimSpace(customer.ID) != "" &&
		strings.TrimSpace(customer.MergedIntoID) == "" &&
		!customer.DeletedAt.Valid &&
		strings.TrimSpace(customer.Name) != ""
}

func supplyChainLeadMarkScopeAllowsAccount(scope CustomerDataScope, accountID string) bool {
	if scope.AllAccounts {
		return true
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false
	}
	for _, id := range scope.AccountIDs {
		if strings.TrimSpace(id) == accountID {
			return true
		}
	}
	for _, rule := range scope.AccountRules {
		if strings.TrimSpace(rule.AccountID) == accountID {
			return true
		}
		for _, sourceAccountID := range rule.SourceAccountIDs {
			if strings.TrimSpace(sourceAccountID) == accountID {
				return true
			}
		}
	}
	return false
}

func mapSupplyChainLeadMarkRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrSupplyChainLeadMarkInputInvalid):
		return ErrSupplyChainLeadMarkInputInvalid
	case errors.Is(err, repository.ErrSupplyChainLeadMarkScopeInvalid),
		errors.Is(err, repository.ErrSupplyChainQueryScopeInvalid):
		return ErrSupplyChainLeadMarkScopeInvalid
	default:
		return err
	}
}
