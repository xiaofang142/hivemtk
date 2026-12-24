package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainWorkerRuntimeUnavailable = errors.New("supply-chain worker runtime repository unavailable")
	ErrSupplyChainWorkerRuntimeNotFound    = errors.New("supply-chain worker runtime record not found")
)

type SupplyChainNotificationAccountContext struct {
	Binding         model.SupplyChainAccountBinding
	Agent           model.SupplyChainAgent
	Group           model.SupplyChainAccountNotificationGroup
	Assignment      model.SupplyChainAccountGroupAssignment
	Account         model.ChannelAccount
	ChannelCode     string
	ChannelName     string
	Snapshots       []model.SupplyChainAccountGroupSnapshot
	ActiveTemplates map[string]*model.SupplyChainNotificationTemplateRevision
}

func NewSupplyChainPersistedScopeReader() SupplyChainMatchScopeRepository {
	return &supplyChainScopeAdminRepository{db: db.GetDB()}
}

func NewSupplyChainPersistedScopeReaderWithDB(database *gorm.DB) SupplyChainMatchScopeRepository {
	return &supplyChainScopeAdminRepository{db: database}
}

type SupplyChainNotificationAccountContextRepository interface {
	LoadSupplyChainNotificationAccountContext(context.Context, uint, string) (*SupplyChainNotificationAccountContext, error)
	LoadSupplyChainNotificationTemplateRevision(context.Context, uint, string, uint) (*model.SupplyChainNotificationTemplateRevision, error)
}

type supplyChainNotificationAccountContextRepository struct {
	database *gorm.DB
}

func NewSupplyChainNotificationAccountContextRepository() SupplyChainNotificationAccountContextRepository {
	return NewSupplyChainNotificationAccountContextRepositoryWithDB(db.GetDB())
}

func NewSupplyChainNotificationAccountContextRepositoryWithDB(database *gorm.DB) SupplyChainNotificationAccountContextRepository {
	return &supplyChainNotificationAccountContextRepository{database: database}
}

func (repository *supplyChainNotificationAccountContextRepository) LoadSupplyChainNotificationAccountContext(ctx context.Context, tenantID uint, accountID string) (*SupplyChainNotificationAccountContext, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, tenantID) || strings.TrimSpace(accountID) == "" {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return loadSupplyChainNotificationAccountContext(ctx, repository.database, tenantID, strings.TrimSpace(accountID))
}

func (repository *supplyChainNotificationAccountContextRepository) LoadSupplyChainNotificationTemplateRevision(ctx context.Context, tenantID uint, templateKey string, version uint) (*model.SupplyChainNotificationTemplateRevision, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, tenantID) || !validSupplyChainNotificationTemplateKey(templateKey) || version == 0 {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	var revision model.SupplyChainNotificationTemplateRevision
	err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).
		First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainWorkerRuntimeNotFound
	}
	if err != nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return &revision, nil
}

type SupplyChainOutboxDispatchContext struct {
	Delivery           model.SupplyChainOutboxDelivery
	Recipient          model.SupplyChainNotificationRecipient
	Event              model.SupplyChainNotificationEvent
	Pair               model.SupplyChainMatchPair
	BuyerItem          model.SupplyChainItem
	BuyerRevision      model.SupplyChainItemRevision
	BuyerEvidence      []model.SupplyChainItemEvidence
	SellerItem         model.SupplyChainItem
	SellerRevision     model.SupplyChainItemRevision
	SellerEvidence     []model.SupplyChainItemEvidence
	BuyerAccount       *SupplyChainNotificationAccountContext
	SellerAccount      *SupplyChainNotificationAccountContext
	Employee           model.SystemUser
	Template           *model.SupplyChainNotificationTemplateRevision
	TemplateState      *model.SupplyChainNotificationTemplateState
	Scope              *model.SupplyChainMatchScopeAuthorization
	BuyerCustomer      *model.Customer
	SellerCustomer     *model.Customer
	BuyerTags          []SupplyChainNotificationCustomerTag
	SellerTags         []SupplyChainNotificationCustomerTag
	BuyerItems         []SupplyChainNotificationContentItem
	SellerItems        []SupplyChainNotificationContentItem
	BuyerItemsOmitted  int
	SellerItemsOmitted int
}

type SupplyChainOutboxClaimWrite struct {
	TenantID               uint
	DeliveryID             uint64
	ClaimToken             string
	ExpectedAttempts       int
	ExpectedLastAttemptKey string
	Now                    time.Time
	LeaseUntil             time.Time
}

type SupplyChainOutboxDispatchRepository interface {
	SupplyChainOutboxDeliveryRepository
	ListDueSupplyChainOutboxDeliveries(context.Context, uint, time.Time, int) ([]model.SupplyChainOutboxDelivery, error)
	LoadSupplyChainOutboxDispatchContext(context.Context, uint, uint64) (*SupplyChainOutboxDispatchContext, error)
	ClaimSupplyChainOutboxDelivery(context.Context, SupplyChainOutboxClaimWrite) (bool, error)
	ListExpiredSupplyChainOutboxClaims(context.Context, uint, time.Time, int) ([]model.SupplyChainOutboxDelivery, error)
	SupplyChainOutboxPartStore
}

type supplyChainOutboxDispatchRepository struct {
	database *gorm.DB
	outbox   SupplyChainOutboxDeliveryRepository
}

func NewSupplyChainOutboxDispatchRepository() SupplyChainOutboxDispatchRepository {
	return NewSupplyChainOutboxDispatchRepositoryWithDB(db.GetDB())
}

func NewSupplyChainOutboxDispatchRepositoryWithDB(database *gorm.DB) SupplyChainOutboxDispatchRepository {
	return &supplyChainOutboxDispatchRepository{
		database: database,
		outbox:   NewSupplyChainOutboxDeliveryRepositoryWithDB(database),
	}
}

func (repository *supplyChainOutboxDispatchRepository) GetSupplyChainOutboxDelivery(ctx context.Context, tenantID uint, deliveryID uint64) (*model.SupplyChainOutboxDelivery, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return repository.outbox.GetSupplyChainOutboxDelivery(ctx, tenantID, deliveryID)
}

func (repository *supplyChainOutboxDispatchRepository) ApplySupplyChainDeliveryTransition(ctx context.Context, write SupplyChainOutboxTransitionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return repository.outbox.ApplySupplyChainDeliveryTransition(ctx, write)
}

func (repository *supplyChainOutboxDispatchRepository) EnsureSupplyChainOutboxDeliveryParts(ctx context.Context, write SupplyChainOutboxPartEnsureWrite) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	concrete, ok := repository.outbox.(*supplyChainOutboxDeliveryRepository)
	if !ok {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return concrete.EnsureSupplyChainOutboxDeliveryParts(ctx, write)
}

func (repository *supplyChainOutboxDispatchRepository) ListSupplyChainOutboxDeliveryParts(ctx context.Context, tenantID uint, deliveryID uint64) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	concrete, ok := repository.outbox.(*supplyChainOutboxDeliveryRepository)
	if !ok {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return concrete.ListSupplyChainOutboxDeliveryParts(ctx, tenantID, deliveryID)
}

func (repository *supplyChainOutboxDispatchRepository) ClaimSupplyChainOutboxDeliveryPart(ctx context.Context, write SupplyChainOutboxPartClaimWrite) (bool, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return false, ErrSupplyChainWorkerRuntimeUnavailable
	}
	concrete, ok := repository.outbox.(*supplyChainOutboxDeliveryRepository)
	if !ok {
		return false, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return concrete.ClaimSupplyChainOutboxDeliveryPart(ctx, write)
}

func (repository *supplyChainOutboxDispatchRepository) ListExpiredSupplyChainOutboxDeliveryPartClaims(ctx context.Context, tenantID uint, now time.Time, limit int) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	concrete, ok := repository.outbox.(*supplyChainOutboxDeliveryRepository)
	if !ok {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return concrete.ListExpiredSupplyChainOutboxDeliveryPartClaims(ctx, tenantID, now, limit)
}

func (repository *supplyChainOutboxDispatchRepository) ApplySupplyChainOutboxDeliveryPartTransition(ctx context.Context, write SupplyChainOutboxPartTransitionWrite) (*model.SupplyChainOutboxDeliveryPart, *model.SupplyChainOutboxDeliveryHistory, error) {
	if repository == nil || repository.database == nil || repository.outbox == nil {
		return nil, nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	concrete, ok := repository.outbox.(*supplyChainOutboxDeliveryRepository)
	if !ok {
		return nil, nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return concrete.ApplySupplyChainOutboxDeliveryPartTransition(ctx, write)
}

func (repository *supplyChainOutboxDispatchRepository) ListDueSupplyChainOutboxDeliveries(ctx context.Context, tenantID uint, now time.Time, limit int) ([]model.SupplyChainOutboxDelivery, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, tenantID) || now.IsZero() {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var deliveries []model.SupplyChainOutboxDelivery
	query := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND claim_token = ''", tenantID, "pending").
		Where("next_attempt_at IS NULL OR next_attempt_at <= ?", now.UTC()).
		Order("id ASC").Limit(limit)
	if err := query.Find(&deliveries).Error; err != nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	return deliveries, nil
}

func (repository *supplyChainOutboxDispatchRepository) ClaimSupplyChainOutboxDelivery(ctx context.Context, write SupplyChainOutboxClaimWrite) (bool, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, write.TenantID) {
		return false, ErrSupplyChainOutboxUnavailable
	}
	if !validSupplyChainOutboxClaimWrite(write) {
		return false, ErrSupplyChainOutboxInvalid
	}
	now := write.Now.UTC()
	leaseUntil := write.LeaseUntil.UTC()
	result := repository.database.WithContext(ctx).Model(&model.SupplyChainOutboxDelivery{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ''", write.TenantID, write.DeliveryID, "pending").
		Where("(next_attempt_at IS NULL OR next_attempt_at <= ?) AND attempt_count = ? AND last_attempt_key = ?",
			now, write.ExpectedAttempts, write.ExpectedLastAttemptKey).
		Updates(map[string]any{
			"claim_token": write.ClaimToken,
			"lease_until": leaseUntil,
			"updated_at":  now,
		})
	if result.Error != nil {
		return false, fmt.Errorf("%w: %v", ErrSupplyChainOutboxUnavailable, result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (repository *supplyChainOutboxDispatchRepository) ListExpiredSupplyChainOutboxClaims(ctx context.Context, tenantID uint, now time.Time, limit int) ([]model.SupplyChainOutboxDelivery, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, tenantID) || now.IsZero() {
		return nil, ErrSupplyChainOutboxUnavailable
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var deliveries []model.SupplyChainOutboxDelivery
	query := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND claim_token <> '' AND lease_until IS NOT NULL AND lease_until <= ?", tenantID, "pending", now.UTC()).
		Order("lease_until ASC, id ASC").Limit(limit)
	if err := query.Find(&deliveries).Error; err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainOutboxUnavailable, err)
	}
	return deliveries, nil
}

func validSupplyChainOutboxClaimWrite(write SupplyChainOutboxClaimWrite) bool {
	if write.TenantID == 0 || write.DeliveryID == 0 || strings.TrimSpace(write.ClaimToken) == "" || len(write.ClaimToken) > 64 ||
		write.ExpectedAttempts < 0 || len(write.ExpectedLastAttemptKey) > 160 || write.Now.IsZero() || write.LeaseUntil.IsZero() ||
		!write.LeaseUntil.After(write.Now) {
		return false
	}
	return true
}

func (repository *supplyChainOutboxDispatchRepository) LoadSupplyChainOutboxDispatchContext(ctx context.Context, tenantID uint, deliveryID uint64) (*SupplyChainOutboxDispatchContext, error) {
	if repository == nil || repository.database == nil || !supplyChainWorkerTenantAllowed(ctx, tenantID) || deliveryID == 0 {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	contextRow := &SupplyChainOutboxDispatchContext{}
	database := repository.database.WithContext(ctx)
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, deliveryID).First(&contextRow.Delivery).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, contextRow.Delivery.RecipientID).First(&contextRow.Recipient).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, contextRow.Recipient.NotificationID).First(&contextRow.Event).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, contextRow.Event.PairID).First(&contextRow.Pair).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, contextRow.Recipient.EmployeeUserID).First(&contextRow.Employee).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if err := loadSupplyChainOutboxPairItem(database, tenantID, contextRow.Pair.BuyerItemID, contextRow.Pair.BuyerRevision, &contextRow.BuyerItem, &contextRow.BuyerRevision, &contextRow.BuyerEvidence); err != nil {
		return nil, err
	}
	if err := loadSupplyChainOutboxPairItem(database, tenantID, contextRow.Pair.SellerItemID, contextRow.Pair.SellerRevision, &contextRow.SellerItem, &contextRow.SellerRevision, &contextRow.SellerEvidence); err != nil {
		return nil, err
	}
	if strings.TrimSpace(contextRow.BuyerItem.SourceAccountID) != "" {
		accountContext, err := loadSupplyChainNotificationAccountContext(ctx, repository.database, tenantID, strings.TrimSpace(contextRow.BuyerItem.SourceAccountID))
		if err != nil && !errors.Is(err, ErrSupplyChainWorkerRuntimeNotFound) {
			return nil, err
		}
		if err == nil {
			contextRow.BuyerAccount = accountContext
		}
	}
	if strings.TrimSpace(contextRow.SellerItem.SourceAccountID) != "" {
		accountContext, err := loadSupplyChainNotificationAccountContext(ctx, repository.database, tenantID, strings.TrimSpace(contextRow.SellerItem.SourceAccountID))
		if err != nil && !errors.Is(err, ErrSupplyChainWorkerRuntimeNotFound) {
			return nil, err
		}
		if err == nil {
			contextRow.SellerAccount = accountContext
		}
	}
	if validSupplyChainNotificationTemplateKey(contextRow.Event.GroupCode) && contextRow.Event.TemplateVersion > 0 {
		var revision model.SupplyChainNotificationTemplateRevision
		err := database.Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, contextRow.Event.GroupCode, contextRow.Event.TemplateVersion).First(&revision).Error
		if err == nil {
			contextRow.Template = &revision
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	if validSupplyChainNotificationTemplateKey(contextRow.Event.GroupCode) {
		var state model.SupplyChainNotificationTemplateState
		err := database.Where("tenant_id = ? AND template_key = ?", tenantID, contextRow.Event.GroupCode).First(&state).Error
		if err == nil {
			contextRow.TemplateState = &state
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	if err := loadSupplyChainOutboxFullContent(ctx, repository.database, tenantID, contextRow); err != nil {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if contextRow.Pair.MatchScopeID != nil && contextRow.Pair.MatchScopeVersion != nil && strings.TrimSpace(*contextRow.Pair.MatchScopeID) != "" && *contextRow.Pair.MatchScopeVersion > 0 {
		var scope model.SupplyChainMatchScopeAuthorization
		err := database.Where("tenant_id = ? AND id = ? AND version = ?", tenantID, strings.TrimSpace(*contextRow.Pair.MatchScopeID), *contextRow.Pair.MatchScopeVersion).First(&scope).Error
		if err == nil {
			current := true
			if scope.TenantID == tenantID && scope.Status == model.SupplyChainStatusActive {
				var activeScopes []model.SupplyChainMatchScopeAuthorization
				activeQuery := database.Clauses(clause.Locking{Strength: "SHARE"}).
					Where("tenant_id = ? AND status = ?", tenantID, model.SupplyChainStatusActive)
				if scope.AgentID > 0 {
					activeQuery = activeQuery.Where("agent_id = ?", scope.AgentID)
				} else {
					activeQuery = activeQuery.Where("granted_to_group_id = ?", scope.GrantedToGroupID)
				}
				if err := activeQuery.Find(&activeScopes).Error; err != nil {
					return nil, ErrSupplyChainWorkerRuntimeUnavailable
				}
				current = len(activeScopes) == 1 && activeScopes[0].ID == scope.ID && activeScopes[0].Version == scope.Version
			}
			if current {
				contextRow.Scope = &scope
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	return contextRow, nil
}

func loadSupplyChainOutboxPairItem(database *gorm.DB, tenantID uint, itemID string, revision uint, item *model.SupplyChainItem, revisionRow *model.SupplyChainItemRevision, evidence *[]model.SupplyChainItemEvidence) error {
	if strings.TrimSpace(itemID) == "" || revision == 0 {
		return nil
	}
	if err := database.Where("tenant_id = ? AND id = ?", tenantID, itemID).First(item).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrSupplyChainWorkerRuntimeUnavailable
	}
	if item.ID == "" {
		return nil
	}
	if err := database.Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, revision).First(revisionRow).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrSupplyChainWorkerRuntimeUnavailable
	}
	if revisionRow.ID == 0 {
		return nil
	}
	if err := database.Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, itemID, revision).Order("id ASC").Find(evidence).Error; err != nil {
		return ErrSupplyChainWorkerRuntimeUnavailable
	}
	return nil
}

func loadSupplyChainNotificationAccountContext(ctx context.Context, database *gorm.DB, tenantID uint, accountID string) (*SupplyChainNotificationAccountContext, error) {
	database = database.WithContext(ctx)
	accountContext := &SupplyChainNotificationAccountContext{}
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&accountContext.Binding).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if strings.TrimSpace(accountContext.Binding.AccountGroupID) != "" {
		if err := database.Where("tenant_id = ? AND group_id = ?", tenantID, accountContext.Binding.AccountGroupID).First(&accountContext.Group).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	if accountContext.Binding.AgentID > 0 {
		if err := database.Where("tenant_id = ? AND id = ?", tenantID, accountContext.Binding.AgentID).First(&accountContext.Agent).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&accountContext.Assignment).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	parsedAccountID, parseErr := strconv.ParseUint(accountID, 10, 32)
	if parseErr != nil || parsedAccountID == 0 {
		return nil, ErrSupplyChainWorkerRuntimeNotFound
	}
	if err := database.Where("tenant_id = ? AND id = ? AND status = ?", tenantID, uint(parsedAccountID), 1).First(&accountContext.Account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeNotFound
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	if accountContext.Account.TenantID != tenantID || accountContext.Account.Status != 1 {
		return nil, ErrSupplyChainWorkerRuntimeNotFound
	}
	accountContext.ChannelCode = accountContext.Account.GroupCode
	accountContext.ChannelName = accountContext.Account.Name
	if groupCode := strings.TrimSpace(accountContext.Account.GroupCode); groupCode != "" {
		var channel model.Channel
		if err := database.Where("code = ? AND tenant_id IN ?", groupCode, []uint{0, tenantID}).Order("tenant_id DESC").First(&channel).Error; err == nil && channel.ID != 0 {
			accountContext.ChannelCode = channel.Code
			accountContext.ChannelName = channel.Name
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	if IsSupplyChainAutoGroupIDForTenant(tenantID, accountContext.Binding.AccountGroupID) && accountContext.Binding.AccountGroupVersion > 0 {
		snapshots, snapshotErr := loadSupplyChainOwnerSnapshots(ctx, database, tenantID, accountID, accountContext.Binding.AccountGroupID, accountContext.Binding.AccountGroupVersion)
		if snapshotErr != nil {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
		accountContext.Snapshots = snapshots
	} else if strings.TrimSpace(accountContext.Binding.AccountGroupID) != "" && accountContext.Binding.AccountGroupVersion > 0 {
		if err := database.Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", tenantID, accountID, accountContext.Binding.AccountGroupID, accountContext.Binding.AccountGroupVersion).
			Order("employee_user_id ASC").Find(&accountContext.Snapshots).Error; err != nil {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
	}
	channelSet := make(map[string]bool)
	for _, snapshot := range accountContext.Snapshots {
		channel := strings.ToLower(strings.TrimSpace(snapshot.IdentitySource))
		if channel != "" {
			channelSet[channel] = true
		}
	}
	if len(channelSet) > 0 {
		accountContext.ActiveTemplates = make(map[string]*model.SupplyChainNotificationTemplateRevision, len(channelSet))
		for channel := range channelSet {
			if !validSupplyChainNotificationTemplateKey(channel) {
				continue
			}
			var state model.SupplyChainNotificationTemplateState
			err := database.Where("tenant_id = ? AND template_key = ?", tenantID, channel).First(&state).Error
			if err == nil && !state.Disabled && state.ActiveVersion > 0 {
				var revision model.SupplyChainNotificationTemplateRevision
				revisionErr := database.Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, channel, state.ActiveVersion).First(&revision).Error
				if revisionErr == nil {
					accountContext.ActiveTemplates[channel] = &revision
				} else if !errors.Is(revisionErr, gorm.ErrRecordNotFound) {
					return nil, ErrSupplyChainWorkerRuntimeUnavailable
				}
			} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrSupplyChainWorkerRuntimeUnavailable
			}
		}
	}
	return accountContext, nil
}

func supplyChainWorkerTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	current, ok := tenant.FromContext(ctx)
	return ok && current != 0 && current == tenantID
}
