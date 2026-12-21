package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var (
	ErrSupplyChainLeadMarkScopeInvalid = errors.New("supply-chain lead mark scope invalid")
	ErrSupplyChainLeadMarkInputInvalid = errors.New("supply-chain lead mark input invalid")
	ErrSupplyChainLeadMarkUnavailable  = errors.New("supply-chain lead mark unavailable")
)

const SupplyChainLeadMarkMessageHubIDLimit = 200

type SupplyChainLeadMarkCandidateRow struct {
	MessageHubID         int64
	TaskChannelAccountID string
	ItemID               string
	ItemRole             string
	ItemCustomerID       string
	ItemSourceAccountID  string
}

type SupplyChainLeadMarkRepository struct {
	database *gorm.DB
}

func NewSupplyChainLeadMarkRepositoryWithDB(database *gorm.DB) *SupplyChainLeadMarkRepository {
	return &SupplyChainLeadMarkRepository{database: database}
}

func validSupplyChainLeadMarkScope(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	currentTenantID, ok := tenant.FromContext(ctx)
	return ok && currentTenantID != 0 && currentTenantID == tenantID
}

func validSupplyChainLeadMarkMessageHubIDs(messageHubIDs []int64) bool {
	if len(messageHubIDs) == 0 || len(messageHubIDs) > SupplyChainLeadMarkMessageHubIDLimit {
		return false
	}
	for _, messageHubID := range messageHubIDs {
		if messageHubID <= 0 {
			return false
		}
	}
	return true
}

func (repository *SupplyChainLeadMarkRepository) ListSupplyChainLeadMarkCandidates(
	ctx context.Context,
	tenantID uint,
	messageHubIDs []int64,
) ([]SupplyChainLeadMarkCandidateRow, error) {
	if repository == nil || repository.database == nil || !validSupplyChainLeadMarkScope(ctx, tenantID) {
		return nil, ErrSupplyChainLeadMarkScopeInvalid
	}
	if !validSupplyChainLeadMarkMessageHubIDs(messageHubIDs) {
		return nil, ErrSupplyChainLeadMarkInputInvalid
	}
	var rows []SupplyChainLeadMarkCandidateRow
	err := repository.database.WithContext(ctx).
		Table("supply_chain_tasks AS t").
		Select("t.system_message_id AS message_hub_id, t.channel_account_id AS task_channel_account_id, i.id AS item_id, i.role AS item_role, i.customer_id AS item_customer_id, i.source_account_id AS item_source_account_id").
		Joins("JOIN supply_chain_task_items AS ti ON ti.tenant_id = t.tenant_id AND ti.task_id = t.id").
		Joins("JOIN supply_chain_items AS i ON i.tenant_id = ti.tenant_id AND i.id = ti.item_id").
		Where("t.tenant_id = ? AND t.system_message_id IN ?", tenantID, messageHubIDs).
		Order("t.system_message_id ASC, i.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, errors.Join(ErrSupplyChainLeadMarkUnavailable, err)
	}
	return rows, nil
}

func (repository *SupplyChainLeadMarkRepository) LoadSupplyChainLeadMarkMessageHubs(
	ctx context.Context,
	tenantID uint,
	messageHubIDs []int64,
) (map[int64]model.MessageHub, error) {
	if repository == nil || repository.database == nil || !validSupplyChainLeadMarkScope(ctx, tenantID) {
		return nil, ErrSupplyChainLeadMarkScopeInvalid
	}
	if !validSupplyChainLeadMarkMessageHubIDs(messageHubIDs) {
		return nil, ErrSupplyChainLeadMarkInputInvalid
	}
	var rows []model.MessageHub
	err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND id IN ?", tenantID, messageHubIDs).
		Find(&rows).Error
	if err != nil {
		return nil, errors.Join(ErrSupplyChainLeadMarkUnavailable, err)
	}
	hubs := make(map[int64]model.MessageHub, len(rows))
	for _, row := range rows {
		hubs[int64(row.ID)] = row
	}
	return hubs, nil
}

func (repository *SupplyChainLeadMarkRepository) ResolveSupplyChainLeadMarkCustomer(
	ctx context.Context,
	tenantID uint,
	itemID string,
	customerID string,
	sourceAccountID string,
) (*model.Customer, error) {
	if repository == nil || repository.database == nil || !validSupplyChainLeadMarkScope(ctx, tenantID) {
		return nil, ErrSupplyChainLeadMarkScopeInvalid
	}
	itemID = strings.TrimSpace(itemID)
	customerID = strings.TrimSpace(customerID)
	sourceAccountID = strings.TrimSpace(sourceAccountID)
	if itemID == "" || customerID == "" {
		return nil, ErrSupplyChainLeadMarkInputInvalid
	}
	return resolveSupplyChainCustomerForItem(ctx, repository.database, tenantID, itemID, customerID, sourceAccountID)
}
