package repository

import (
	"context"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type SupplyChainAssistantDataStore interface {
	Available() bool
	ListItems(context.Context, uint) ([]model.SupplyChainItem, error)
	ListItemRevisions(context.Context, uint, []string) ([]model.SupplyChainItemRevision, error)
	ListItemEvidence(context.Context, uint, []string) ([]model.SupplyChainItemEvidence, error)
	ListMessageHubs(context.Context, uint, []uint) ([]model.MessageHub, error)
	ListMatchPairs(context.Context, uint, []string) ([]model.SupplyChainMatchPair, error)
	ListMatchScopeAuthorizations(context.Context, uint, []string) ([]model.SupplyChainMatchScopeAuthorization, error)
	ListKnowledgeFacts(context.Context, uint, []string) ([]model.SupplyChainKnowledgeFact, error)
	ListLiveScopeGroups(context.Context, uint, []model.SupplyChainMatchScopeAuthorization) (map[string]bool, error)
	ListSuppliersAfter(context.Context, uint, int64, int) ([]model.Supplier, error)
	CountSuppliersAfter(context.Context, uint, int64) (int64, error)
	ListServiceProvidersAfter(context.Context, uint, int64, int) ([]model.ServiceProvider, error)
	CountServiceProvidersAfter(context.Context, uint, int64) (int64, error)
	ResolveSupplyChainCustomer(context.Context, uint, string, string, string) (*model.Customer, error)
}

type SupplyChainAssistantStore struct {
	database *gorm.DB
}

func NewSupplyChainAssistantStoreWithDB(database *gorm.DB) *SupplyChainAssistantStore {
	return &SupplyChainAssistantStore{database: database}
}

func (store *SupplyChainAssistantStore) Available() bool {
	return store != nil && store.database != nil
}

func (store *SupplyChainAssistantStore) db(ctx context.Context) (*gorm.DB, error) {
	if !store.Available() {
		return nil, ErrSupplyChainAssistantStoreUnavailable
	}
	return store.database.WithContext(ctx), nil
}

func (store *SupplyChainAssistantStore) ListItems(ctx context.Context, tenantID uint) ([]model.SupplyChainItem, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainItem
	err = database.Where("tenant_id = ?", tenantID).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListItemsAfter(ctx context.Context, tenantID uint, afterID string, limit int) ([]model.SupplyChainItem, error) {
	if limit <= 0 {
		return []model.SupplyChainItem{}, nil
	}
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainItem
	err = database.Where("tenant_id = ? AND id > ?", tenantID, strings.TrimSpace(afterID)).
		Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListItemRevisions(ctx context.Context, tenantID uint, itemIDs []string) ([]model.SupplyChainItemRevision, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainItemRevision
	err = database.Where("tenant_id = ? AND item_id IN ?", tenantID, itemIDs).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListItemEvidence(ctx context.Context, tenantID uint, itemIDs []string) ([]model.SupplyChainItemEvidence, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainItemEvidence
	err = database.Where("tenant_id = ? AND item_id IN ?", tenantID, itemIDs).Order("occurred_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListMessageHubs(ctx context.Context, tenantID uint, ids []uint) ([]model.MessageHub, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.MessageHub
	err = database.Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListMatchPairs(ctx context.Context, tenantID uint, itemIDs []string) ([]model.SupplyChainMatchPair, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainMatchPair
	err = database.Where("tenant_id = ? AND buyer_item_id IN ? AND seller_item_id IN ? AND invalidated_at IS NULL AND status IN ?", tenantID, itemIDs, itemIDs, []string{"notified", "accepted"}).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListMatchScopeAuthorizations(ctx context.Context, tenantID uint, ids []string) ([]model.SupplyChainMatchScopeAuthorization, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainMatchScopeAuthorization
	err = database.Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListKnowledgeFacts(ctx context.Context, tenantID uint, itemIDs []string) ([]model.SupplyChainKnowledgeFact, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.SupplyChainKnowledgeFact
	err = database.Where("tenant_id = ? AND item_id IN ?", tenantID, itemIDs).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) ListLiveScopeGroups(ctx context.Context, tenantID uint, authorizations []model.SupplyChainMatchScopeAuthorization) (map[string]bool, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	type groupVersionKey struct {
		groupID  string
		groupVer uint
	}
	required := make(map[groupVersionKey]bool)
	for _, authorization := range authorizations {
		groupID := strings.TrimSpace(authorization.GrantedToGroupID)
		if groupID != "" && authorization.GroupVersion > 0 {
			required[groupVersionKey{groupID: groupID, groupVer: authorization.GroupVersion}] = true
		}
	}
	live := make(map[string]bool, len(required))
	if len(required) == 0 || tenantID == 0 {
		return live, nil
	}
	groupIDs := make([]string, 0, len(required))
	for key := range required {
		groupIDs = append(groupIDs, key.groupID)
	}
	var bindings []model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ? AND account_group_id IN ? AND enabled = ?", tenantID, groupIDs, true).Find(&bindings).Error; err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return live, nil
	}
	agentIDs := make([]uint64, 0, len(bindings))
	for _, binding := range bindings {
		agentIDs = append(agentIDs, binding.AgentID)
	}
	var agents []model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, agentIDs, model.SupplyChainStatusActive).Find(&agents).Error; err != nil {
		return nil, err
	}
	activeAgents := make(map[uint64]bool, len(agents))
	for _, agent := range agents {
		if agent.Version > 0 {
			activeAgents[agent.ID] = true
		}
	}
	channelAccountIDs := make([]uint, 0, len(bindings))
	for _, binding := range bindings {
		if activeAgents[binding.AgentID] {
			parsed, parseErr := strconv.ParseUint(strings.TrimSpace(binding.ChannelAccountID), 10, 32)
			if parseErr == nil && parsed > 0 {
				channelAccountIDs = append(channelAccountIDs, uint(parsed))
			}
		}
	}
	var accounts []model.ChannelAccount
	if len(channelAccountIDs) > 0 {
		if err := database.Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, channelAccountIDs, 1).Find(&accounts).Error; err != nil {
			return nil, err
		}
	}
	enabledAccounts := make(map[uint]bool, len(accounts))
	for _, account := range accounts {
		enabledAccounts[account.ID] = true
	}
	for _, binding := range bindings {
		if !activeAgents[binding.AgentID] || strings.TrimSpace(binding.ChannelAccountID) == "" {
			continue
		}
		parsed, parseErr := strconv.ParseUint(strings.TrimSpace(binding.ChannelAccountID), 10, 32)
		accountID := uint(parsed)
		if parseErr != nil || accountID == 0 || !enabledAccounts[accountID] {
			continue
		}
		key := groupVersionKey{groupID: strings.TrimSpace(binding.AccountGroupID), groupVer: binding.AccountGroupVersion}
		if required[key] {
			live[key.groupID] = true
		}
	}
	return live, nil
}

func (store *SupplyChainAssistantStore) ListSuppliersAfter(ctx context.Context, tenantID uint, lastID int64, limit int) ([]model.Supplier, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.Supplier
	err = database.Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", tenantID, lastID).Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) CountSuppliersAfter(ctx context.Context, tenantID uint, lastID int64) (int64, error) {
	database, err := store.db(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = database.Model(&model.Supplier{}).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", tenantID, lastID).Count(&count).Error
	return count, err
}

func (store *SupplyChainAssistantStore) ListServiceProvidersAfter(ctx context.Context, tenantID uint, lastID int64, limit int) ([]model.ServiceProvider, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.ServiceProvider
	err = database.Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", tenantID, lastID).Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (store *SupplyChainAssistantStore) CountServiceProvidersAfter(ctx context.Context, tenantID uint, lastID int64) (int64, error) {
	database, err := store.db(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = database.Model(&model.ServiceProvider{}).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", tenantID, lastID).Count(&count).Error
	return count, err
}

func (store *SupplyChainAssistantStore) ResolveSupplyChainCustomer(ctx context.Context, tenantID uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	database, err := store.db(ctx)
	if err != nil {
		return nil, err
	}
	return resolveSupplyChainCustomerForItem(ctx, database, tenantID, itemID, customerID, sourceAccountID)
}

var ErrSupplyChainAssistantStoreUnavailable = gorm.ErrInvalidDB
var ErrRepositoryRecordNotFound = gorm.ErrRecordNotFound
