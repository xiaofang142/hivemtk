package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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
	ErrSupplyChainNotificationPublicationUnavailable = errors.New("supply-chain notification publication unavailable")
	ErrSupplyChainNotificationPublicationInvalid     = errors.New("supply-chain notification publication invalid")
	ErrSupplyChainNotificationPublicationConflict    = errors.New("supply-chain notification publication conflict")
)

const (
	SupplyChainNotificationPublicationViewFull     = "full"
	SupplyChainNotificationPublicationViewSafeTask = "safe_task"
	supplyChainNotificationPublicationSafeTaskText = "有一条新的供需线索待处理"
	supplyChainNotificationPublicationMaxEvents    = 8
)

type SupplyChainNotificationPublicationWrite struct {
	TenantID          uint
	PairID            string
	BuyerItemID       string
	BuyerRevision     uint
	SellerItemID      string
	SellerRevision    uint
	MatchScopeID      string
	MatchScopeVersion uint
	MaterialEventID   string
	BuyerProof        SupplyChainNotificationSideProof
	SellerProof       SupplyChainNotificationSideProof
	Notifications     []SupplyChainNotificationEventWrite
	Now               time.Time
}

type SupplyChainNotificationSideProof struct {
	TenantID       uint
	AccountID      string
	GroupID        string
	GroupVersion   uint
	BindingVersion uint
	Current        bool
}

type SupplyChainNotificationEventWrite struct {
	NotificationID   string
	ChannelAccountID string
	GroupID          string
	GroupVersion     uint
	TemplateVersion  uint
	GroupCode        string
	Recipients       []SupplyChainNotificationRecipientWrite
}

type SupplyChainNotificationRecipientWrite struct {
	EmployeeUserID       uint
	ChannelIdentity      string
	IdentityVersion      uint
	OutboxIdempotencyKey string
	BuyerVisibility      SupplyChainNotificationVisibilityProof
	SellerVisibility     SupplyChainNotificationVisibilityProof
}

type SupplyChainNotificationVisibilityProof struct {
	TenantID uint
	Current  bool
	Proven   bool
	Customer bool
	Item     bool
	Sources  []SupplyChainNotificationSourceVisibilityProof
}

type SupplyChainNotificationSourceVisibilityProof struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
	Visible         bool
}

type SupplyChainNotificationPublicationResult struct {
	Pair          model.SupplyChainMatchPair
	Contributions []model.SupplyChainRecommendationContribution
	Notifications []SupplyChainNotificationPublicationEventResult
}

type SupplyChainNotificationPublicationEventResult struct {
	Event      model.SupplyChainNotificationEvent
	Recipients []SupplyChainNotificationPublicationRecipientResult
}

type SupplyChainNotificationPublicationRecipientResult struct {
	Recipient  model.SupplyChainNotificationRecipient
	Outbox     model.SupplyChainOutboxDelivery
	Projection SupplyChainNotificationPublicationProjection
}

type SupplyChainNotificationPublicationProjection struct {
	TenantID       uint
	NotificationID string
	RecipientID    uint64
	EmployeeUserID uint
	Kind           string
	Task           string
	Buyer          *SupplyChainNotificationPublicationSideProjection
	Seller         *SupplyChainNotificationPublicationSideProjection
}

type SupplyChainNotificationPublicationSideProjection struct {
	TenantID   uint
	CustomerID string
	ItemID     string
	Revision   uint
	Role       string
}

type SupplyChainNotificationPublicationRepository interface {
	PublishSupplyChainNotification(context.Context, SupplyChainNotificationPublicationWrite) (*SupplyChainNotificationPublicationResult, error)
}

type supplyChainNotificationPublicationRepository struct {
	db *gorm.DB
}

func NewSupplyChainNotificationPublicationRepository() SupplyChainNotificationPublicationRepository {
	return NewSupplyChainNotificationPublicationRepositoryWithDB(db.GetDB())
}

func NewSupplyChainNotificationPublicationRepositoryWithDB(database *gorm.DB) SupplyChainNotificationPublicationRepository {
	return &supplyChainNotificationPublicationRepository{db: database}
}

func (repository *supplyChainNotificationPublicationRepository) PublishSupplyChainNotification(ctx context.Context, write SupplyChainNotificationPublicationWrite) (*SupplyChainNotificationPublicationResult, error) {
	if repository == nil || repository.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || write.TenantID == 0 {
		return nil, ErrSupplyChainNotificationPublicationUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != write.TenantID {
		return nil, ErrSupplyChainNotificationPublicationUnavailable
	}
	if !validSupplyChainNotificationPublicationWrite(write) {
		return nil, ErrSupplyChainNotificationPublicationInvalid
	}
	if supplyChainPublicationPairID(write.TenantID, write.BuyerItemID, write.BuyerRevision, write.SellerItemID, write.SellerRevision) != write.PairID {
		return nil, ErrSupplyChainNotificationPublicationInvalid
	}
	write.Notifications = supplyChainPublicationOrderedNotifications(write.Notifications)
	if write.Now.IsZero() {
		write.Now = time.Now().UTC()
	} else {
		write.Now = write.Now.UTC()
	}
	result := &SupplyChainNotificationPublicationResult{}
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		buyerItem, err := loadSupplyChainPublicationItem(transaction, write.TenantID, write.BuyerItemID, write.BuyerRevision, model.SupplyChainRoleBuyer)
		if err != nil {
			return err
		}
		sellerItem, err := loadSupplyChainPublicationItem(transaction, write.TenantID, write.SellerItemID, write.SellerRevision, model.SupplyChainRoleSeller)
		if err != nil {
			return err
		}
		if err := resolveSupplyChainPublicationItemCustomer(ctx, transaction, write.TenantID, &buyerItem); err != nil {
			return err
		}
		if err := resolveSupplyChainPublicationItemCustomer(ctx, transaction, write.TenantID, &sellerItem); err != nil {
			return err
		}
		if err := validateSupplyChainNotificationSideProof(transaction, write.TenantID, buyerItem, write.BuyerProof); err != nil {
			return err
		}
		if err := validateSupplyChainNotificationSideProof(transaction, write.TenantID, sellerItem, write.SellerProof); err != nil {
			return err
		}
		if err := validateSupplyChainNotificationScope(transaction, write); err != nil {
			return err
		}
		pair, err := persistSupplyChainNotificationPair(transaction, write)
		if err != nil {
			return err
		}
		result.Pair = pair
		contributions, err := persistSupplyChainRecommendationContributions(transaction, write.TenantID, pair.ID, buyerItem.CustomerID, sellerItem.CustomerID)
		if err != nil {
			return err
		}
		result.Contributions = contributions
		for _, notificationWrite := range write.Notifications {
			eventResult, err := persistSupplyChainNotificationEvent(ctx, transaction, write, notificationWrite, pair.ID, buyerItem, sellerItem)
			if err != nil {
				return err
			}
			result.Notifications = append(result.Notifications, eventResult)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainNotificationPublicationInvalid) || errors.Is(err, ErrSupplyChainNotificationPublicationConflict) || errors.Is(err, ErrSupplyChainNotificationPublicationUnavailable) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainNotificationPublicationUnavailable, err)
	}
	return result, nil
}

func loadSupplyChainPublicationItem(transaction *gorm.DB, tenantID uint, itemID string, revision uint, role string) (model.SupplyChainItem, error) {
	var item model.SupplyChainItem
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.SupplyChainItem{}, fmt.Errorf("%w: item not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return model.SupplyChainItem{}, err
	}
	if item.Role != role || item.Status != model.SupplyChainStatusActive ||
		SupplyChainItemVisibleRevision(item) != revision ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" {
		return model.SupplyChainItem{}, fmt.Errorf("%w: item state is not current", ErrSupplyChainNotificationPublicationConflict)
	}
	var revisionRow model.SupplyChainItemRevision
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, revision).First(&revisionRow).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.SupplyChainItem{}, fmt.Errorf("%w: revision not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return model.SupplyChainItem{}, err
	}
	return item, nil
}

func resolveSupplyChainPublicationItemCustomer(ctx context.Context, transaction *gorm.DB, tenantID uint, item *model.SupplyChainItem) error {
	if item == nil || strings.TrimSpace(item.CustomerID) == "" {
		return nil
	}
	if !transaction.Migrator().HasTable(&model.Customer{}) {
		return nil
	}
	customer, err := resolveSupplyChainCustomerForItem(ctx, transaction, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
	if err == nil && customer != nil {
		item.CustomerID = customer.ID
		return nil
	}
	if err != nil {
		if errors.Is(err, ErrSupplyChainCustomerDeleted) || errors.Is(err, ErrSupplyChainCustomerResolutionInvalid) {
			return fmt.Errorf("%w: customer is not current", ErrSupplyChainNotificationPublicationConflict)
		}
		if errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return nil
}

func validateSupplyChainNotificationSideProof(transaction *gorm.DB, tenantID uint, item model.SupplyChainItem, proof SupplyChainNotificationSideProof) error {
	if proof.AccountID != item.SourceAccountID {
		return fmt.Errorf("%w: proof account does not match item source", ErrSupplyChainNotificationPublicationConflict)
	}
	var binding model.SupplyChainAccountBinding
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ?", tenantID, proof.AccountID).First(&binding).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: binding not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return err
	}
	if !binding.Enabled || binding.AccountGroupID != proof.GroupID || binding.AccountGroupVersion != proof.GroupVersion || binding.Version != proof.BindingVersion {
		return fmt.Errorf("%w: binding is not current", ErrSupplyChainNotificationPublicationConflict)
	}
	var agent model.SupplyChainAgent
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ?", tenantID, binding.AgentID).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: agent is not current", ErrSupplyChainNotificationPublicationConflict)
		}
		return err
	}
	if agent.TenantID != tenantID || agent.ID != binding.AgentID || agent.Status != model.SupplyChainStatusActive || agent.Version == 0 {
		return fmt.Errorf("%w: agent is not current", ErrSupplyChainNotificationPublicationConflict)
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND group_id = ?", tenantID, proof.GroupID).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: notification group not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return err
	}
	if group.Version != proof.GroupVersion {
		return fmt.Errorf("%w: notification group version is stale", ErrSupplyChainNotificationPublicationConflict)
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", tenantID, proof.AccountID, proof.GroupID, proof.GroupVersion).First(&assignment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: group assignment not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return err
	}
	return nil
}

func validateSupplyChainNotificationScope(transaction *gorm.DB, write SupplyChainNotificationPublicationWrite) error {
	var scope model.SupplyChainMatchScopeAuthorization
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ? AND version = ?", write.TenantID, write.MatchScopeID, write.MatchScopeVersion).First(&scope).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: match scope not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return err
	}
	if scope.Status != model.SupplyChainStatusActive ||
		scope.EffectiveAt != nil && scope.EffectiveAt.After(write.Now) ||
		scope.ExpiresAt != nil && !scope.ExpiresAt.After(write.Now) {
		return fmt.Errorf("%w: match scope is not current", ErrSupplyChainNotificationPublicationConflict)
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &accountIDs); err != nil {
		return fmt.Errorf("%w: match scope account set invalid", ErrSupplyChainNotificationPublicationConflict)
	}
	authorizedAccounts := make(map[string]bool, len(accountIDs))
	for _, accountID := range accountIDs {
		authorizedAccounts[accountID] = true
	}
	if !authorizedAccounts[write.BuyerProof.AccountID] || !authorizedAccounts[write.SellerProof.AccountID] {
		return fmt.Errorf("%w: match scope does not cover both accounts", ErrSupplyChainNotificationPublicationConflict)
	}
	if scope.AgentID > 0 {
		if scope.GrantedToGroupID != SupplyChainAgentAutoGroupID(write.TenantID, scope.AgentID) {
			return fmt.Errorf("%w: match scope agent group is invalid", ErrSupplyChainNotificationPublicationConflict)
		}
		for _, proof := range []SupplyChainNotificationSideProof{write.BuyerProof, write.SellerProof} {
			if scope.GrantedToGroupID != proof.GroupID || scope.GroupVersion != proof.GroupVersion {
				return fmt.Errorf("%w: match scope group does not match side group", ErrSupplyChainNotificationPublicationConflict)
			}
		}
	}
	return nil
}

func persistSupplyChainNotificationPair(transaction *gorm.DB, write SupplyChainNotificationPublicationWrite) (model.SupplyChainMatchPair, error) {
	scopeID := write.MatchScopeID
	scopeVersion := write.MatchScopeVersion
	pair := model.SupplyChainMatchPair{
		ID:                write.PairID,
		TenantID:          write.TenantID,
		BuyerItemID:       write.BuyerItemID,
		BuyerRevision:     write.BuyerRevision,
		SellerItemID:      write.SellerItemID,
		SellerRevision:    write.SellerRevision,
		MatchScopeID:      &scopeID,
		MatchScopeVersion: &scopeVersion,
		FitClass:          "pending",
		QualificationJSON: "{}",
		PriceReason:       "",
		Status:            "notified",
	}
	created := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&pair)
	if created.Error != nil {
		return model.SupplyChainMatchPair{}, created.Error
	}
	if created.RowsAffected == 1 {
		return pair, nil
	}
	var existing model.SupplyChainMatchPair
	if err := transaction.Where("tenant_id = ? AND buyer_item_id = ? AND buyer_revision = ? AND seller_item_id = ? AND seller_revision = ?",
		write.TenantID, write.BuyerItemID, write.BuyerRevision, write.SellerItemID, write.SellerRevision).First(&existing).Error; err != nil {
		return model.SupplyChainMatchPair{}, err
	}
	if existing.ID != write.PairID || existing.MatchScopeID == nil || existing.MatchScopeVersion == nil ||
		*existing.MatchScopeID != write.MatchScopeID || *existing.MatchScopeVersion != write.MatchScopeVersion {
		return model.SupplyChainMatchPair{}, fmt.Errorf("%w: pair conflict", ErrSupplyChainNotificationPublicationConflict)
	}
	if existing.Status == "pending" {
		updated := transaction.Model(&model.SupplyChainMatchPair{}).
			Where("tenant_id = ? AND id = ? AND status = ?", write.TenantID, existing.ID, "pending").
			Update("status", "notified")
		if updated.Error != nil {
			return model.SupplyChainMatchPair{}, updated.Error
		}
		if updated.RowsAffected != 1 {
			return model.SupplyChainMatchPair{}, fmt.Errorf("%w: pair status conflict", ErrSupplyChainNotificationPublicationConflict)
		}
		existing.Status = "notified"
		return existing, nil
	}
	if existing.Status != "notified" {
		return model.SupplyChainMatchPair{}, fmt.Errorf("%w: pair status conflict", ErrSupplyChainNotificationPublicationConflict)
	}
	return existing, nil
}

func persistSupplyChainRecommendationContributions(transaction *gorm.DB, tenantID uint, pairID, buyerCustomerID, sellerCustomerID string) ([]model.SupplyChainRecommendationContribution, error) {
	contributions := []model.SupplyChainRecommendationContribution{
		{TenantID: tenantID, PairID: pairID, CustomerID: buyerCustomerID, Role: model.SupplyChainRoleBuyer},
		{TenantID: tenantID, PairID: pairID, CustomerID: sellerCustomerID, Role: model.SupplyChainRoleSeller},
	}
	if err := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&contributions).Error; err != nil {
		return nil, err
	}
	var stored []model.SupplyChainRecommendationContribution
	if err := transaction.Where("tenant_id = ? AND pair_id = ?", tenantID, pairID).Order("id ASC").Find(&stored).Error; err != nil {
		return nil, err
	}
	if len(stored) != 2 || !supplyChainPublicationHasContribution(stored, buyerCustomerID, model.SupplyChainRoleBuyer) ||
		!supplyChainPublicationHasContribution(stored, sellerCustomerID, model.SupplyChainRoleSeller) {
		return nil, fmt.Errorf("%w: contribution identity conflict", ErrSupplyChainNotificationPublicationConflict)
	}
	return stored, nil
}

func supplyChainPublicationHasContribution(contributions []model.SupplyChainRecommendationContribution, customerID, role string) bool {
	for _, contribution := range contributions {
		if contribution.CustomerID == customerID && contribution.Role == role {
			return true
		}
	}
	return false
}

func persistSupplyChainNotificationEvent(ctx context.Context, transaction *gorm.DB, write SupplyChainNotificationPublicationWrite, notificationWrite SupplyChainNotificationEventWrite, pairID string, buyerItem, sellerItem model.SupplyChainItem) (SupplyChainNotificationPublicationEventResult, error) {
	event := model.SupplyChainNotificationEvent{
		ID:               notificationWrite.NotificationID,
		TenantID:         write.TenantID,
		PairID:           pairID,
		ChannelAccountID: notificationWrite.ChannelAccountID,
		GroupCode:        notificationWrite.GroupCode,
		GroupVersion:     notificationWrite.GroupVersion,
		ViewLevel:        SupplyChainNotificationPublicationViewSafeTask,
		TemplateVersion:  notificationWrite.TemplateVersion,
		Status:           "pending",
	}
	createdEvent := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&event)
	if createdEvent.Error != nil {
		return SupplyChainNotificationPublicationEventResult{}, createdEvent.Error
	}
	if createdEvent.RowsAffected == 0 {
		var existing model.SupplyChainNotificationEvent
		if err := transaction.Scopes(groupCodeScope(notificationWrite.GroupCode)).Where("tenant_id = ? AND pair_id = ? AND channel_account_id = ?", write.TenantID, pairID, notificationWrite.ChannelAccountID).First(&existing).Error; err != nil {
			return SupplyChainNotificationPublicationEventResult{}, err
		}
		if existing.GroupVersion != notificationWrite.GroupVersion || existing.TemplateVersion != notificationWrite.TemplateVersion ||
			existing.GroupCode != notificationWrite.GroupCode || existing.ViewLevel != SupplyChainNotificationPublicationViewSafeTask {
			return SupplyChainNotificationPublicationEventResult{}, fmt.Errorf("%w: notification event snapshot conflict", ErrSupplyChainNotificationPublicationConflict)
		}
		event = existing
	}
	eventResult := SupplyChainNotificationPublicationEventResult{Event: event}
	for _, recipientWrite := range notificationWrite.Recipients {
		recipientResult, err := persistSupplyChainNotificationRecipient(ctx, transaction, write, notificationWrite, event, recipientWrite, buyerItem, sellerItem)
		if err != nil {
			return SupplyChainNotificationPublicationEventResult{}, err
		}
		eventResult.Recipients = append(eventResult.Recipients, recipientResult)
	}
	return eventResult, nil
}

func persistSupplyChainNotificationRecipient(ctx context.Context, transaction *gorm.DB, write SupplyChainNotificationPublicationWrite, notificationWrite SupplyChainNotificationEventWrite, event model.SupplyChainNotificationEvent, recipientWrite SupplyChainNotificationRecipientWrite, buyerItem, sellerItem model.SupplyChainItem) (SupplyChainNotificationPublicationRecipientResult, error) {
	var employee model.SystemUser
	if err := transaction.Where("tenant_id = ? AND id = ? AND status = 1 AND enabled = ?", write.TenantID, recipientWrite.EmployeeUserID, true).First(&employee).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: recipient employee not found", ErrSupplyChainNotificationPublicationConflict)
		}
		return SupplyChainNotificationPublicationRecipientResult{}, err
	}
	var eventSnapshot *model.SupplyChainAccountGroupSnapshot
	if IsSupplyChainAutoGroupIDForTenant(write.TenantID, notificationWrite.GroupID) {
		binding, bindingOK, bindingErr := CurrentSupplyChainNotificationAccountBinding(ctx, transaction, write.TenantID, notificationWrite.ChannelAccountID)
		if bindingErr != nil {
			return SupplyChainNotificationPublicationRecipientResult{}, bindingErr
		}
		if !bindingOK || binding.AccountGroupID != notificationWrite.GroupID ||
			binding.AccountGroupVersion != notificationWrite.GroupVersion {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: recipient account binding is not current", ErrSupplyChainNotificationPublicationConflict)
		}
		matched, ownerErr := supplyChainOwnerSnapshotContains(ctx, transaction, write.TenantID, notificationWrite.ChannelAccountID, notificationWrite.GroupID, notificationWrite.GroupVersion, recipientWrite.EmployeeUserID, notificationWrite.GroupCode, recipientWrite.ChannelIdentity)
		if ownerErr != nil {
			return SupplyChainNotificationPublicationRecipientResult{}, ownerErr
		}
		if !matched {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: recipient is not a current account owner", ErrSupplyChainNotificationPublicationConflict)
		}
	} else {
		var snapshotErr error
		eventSnapshot, snapshotErr = loadSupplyChainPublicationGroupSnapshot(transaction, write.TenantID, notificationWrite.ChannelAccountID, notificationWrite.GroupID, notificationWrite.GroupVersion, recipientWrite.EmployeeUserID, notificationWrite.GroupCode)
		if snapshotErr != nil {
			return SupplyChainNotificationPublicationRecipientResult{}, snapshotErr
		}
		if eventSnapshot == nil || eventSnapshot.ChannelIdentity != recipientWrite.ChannelIdentity || eventSnapshot.IdentitySource != notificationWrite.GroupCode {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: recipient is not a current group snapshot member", ErrSupplyChainNotificationPublicationConflict)
		}
	}
	recipient := model.SupplyChainNotificationRecipient{
		TenantID:        write.TenantID,
		NotificationID:  event.ID,
		EmployeeUserID:  recipientWrite.EmployeeUserID,
		ChannelIdentity: recipientWrite.ChannelIdentity,
		IdentityVersion: recipientWrite.IdentityVersion,
	}
	createdRecipient := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&recipient)
	if createdRecipient.Error != nil {
		return SupplyChainNotificationPublicationRecipientResult{}, createdRecipient.Error
	}
	if createdRecipient.RowsAffected == 0 {
		var existing model.SupplyChainNotificationRecipient
		if err := transaction.Where("tenant_id = ? AND notification_id = ? AND employee_user_id = ?", write.TenantID, event.ID, recipientWrite.EmployeeUserID).First(&existing).Error; err != nil {
			return SupplyChainNotificationPublicationRecipientResult{}, err
		}
		if existing.ChannelIdentity != recipientWrite.ChannelIdentity || existing.IdentityVersion != recipientWrite.IdentityVersion {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: recipient snapshot conflict", ErrSupplyChainNotificationPublicationConflict)
		}
		recipient = existing
	}
	outboxKey := supplyChainPublicationOutboxKey(write, event, notificationWrite, recipientWrite)
	outbox := model.SupplyChainOutboxDelivery{
		TenantID:       write.TenantID,
		RecipientID:    recipient.ID,
		IdempotencyKey: outboxKey,
		Status:         "pending",
		AttemptCount:   0,
	}
	createdOutbox := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&outbox)
	if createdOutbox.Error != nil {
		return SupplyChainNotificationPublicationRecipientResult{}, createdOutbox.Error
	}
	if createdOutbox.RowsAffected == 0 {
		var existing model.SupplyChainOutboxDelivery
		err := transaction.Where("tenant_id = ? AND idempotency_key = ?", write.TenantID, outboxKey).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = transaction.Where("tenant_id = ? AND recipient_id = ? AND idempotency_key = ?", write.TenantID, recipient.ID, outboxKey).First(&existing).Error
		}
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: outbox conflict", ErrSupplyChainNotificationPublicationConflict)
			}
			return SupplyChainNotificationPublicationRecipientResult{}, err
		}
		if existing.RecipientID != recipient.ID {
			return SupplyChainNotificationPublicationRecipientResult{}, fmt.Errorf("%w: outbox idempotency key belongs to another recipient", ErrSupplyChainNotificationPublicationConflict)
		}
		outbox = existing
	}
	projection, err := buildSupplyChainNotificationPublicationProjection(ctx, transaction, write, notificationWrite, event, recipient, recipientWrite, buyerItem, sellerItem, eventSnapshot)
	if err != nil {
		return SupplyChainNotificationPublicationRecipientResult{}, err
	}
	return SupplyChainNotificationPublicationRecipientResult{
		Recipient:  recipient,
		Outbox:     outbox,
		Projection: projection,
	}, nil
}

func loadSupplyChainPublicationGroupSnapshot(transaction *gorm.DB, tenantID uint, accountID, groupID string, groupVersion uint, employeeUserID uint, channel string) (*model.SupplyChainAccountGroupSnapshot, error) {
	var snapshot model.SupplyChainAccountGroupSnapshot
	err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ? AND employee_user_id = ? AND LOWER(identity_source) = ?",
			tenantID, accountID, groupID, groupVersion, employeeUserID, strings.ToLower(strings.TrimSpace(channel))).
		First(&snapshot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func buildSupplyChainNotificationPublicationProjection(ctx context.Context, transaction *gorm.DB, write SupplyChainNotificationPublicationWrite, notificationWrite SupplyChainNotificationEventWrite, event model.SupplyChainNotificationEvent, recipient model.SupplyChainNotificationRecipient, recipientWrite SupplyChainNotificationRecipientWrite, buyerItem, sellerItem model.SupplyChainItem, eventSnapshot *model.SupplyChainAccountGroupSnapshot) (SupplyChainNotificationPublicationProjection, error) {
	buyerMember, err := supplyChainPublicationRecipientIsMember(ctx, transaction, write, write.BuyerProof, notificationWrite, recipientWrite, eventSnapshot)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	sellerMember, err := supplyChainPublicationRecipientIsMember(ctx, transaction, write, write.SellerProof, notificationWrite, recipientWrite, eventSnapshot)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	buyerSources, err := loadSupplyChainPublicationSources(transaction, write.TenantID, buyerItem.ID, write.BuyerRevision, buyerItem.SourceAccountID)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	sellerSources, err := loadSupplyChainPublicationSources(transaction, write.TenantID, sellerItem.ID, write.SellerRevision, sellerItem.SourceAccountID)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	buyerSourcesCurrent, err := supplyChainPublicationSourcesCurrent(ctx, transaction, write.TenantID, buyerItem, write.BuyerRevision, buyerSources)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	sellerSourcesCurrent, err := supplyChainPublicationSourcesCurrent(ctx, transaction, write.TenantID, sellerItem, write.SellerRevision, sellerSources)
	if err != nil {
		return SupplyChainNotificationPublicationProjection{}, err
	}
	projection := SupplyChainNotificationPublicationProjection{
		TenantID:       write.TenantID,
		NotificationID: event.ID,
		RecipientID:    recipient.ID,
		EmployeeUserID: recipient.EmployeeUserID,
	}
	full := buyerMember && sellerMember && buyerSourcesCurrent && sellerSourcesCurrent &&
		supplyChainNotificationVisibilityAllows(recipientWrite.BuyerVisibility, write.TenantID, buyerSources) &&
		supplyChainNotificationVisibilityAllows(recipientWrite.SellerVisibility, write.TenantID, sellerSources)
	if !full {
		projection.Kind = SupplyChainNotificationPublicationViewSafeTask
		projection.Task = supplyChainNotificationPublicationSafeTaskText
		return projection, nil
	}
	projection.Kind = SupplyChainNotificationPublicationViewFull
	projection.Buyer = &SupplyChainNotificationPublicationSideProjection{
		TenantID: write.TenantID, CustomerID: buyerItem.CustomerID, ItemID: buyerItem.ID, Revision: write.BuyerRevision, Role: buyerItem.Role,
	}
	projection.Seller = &SupplyChainNotificationPublicationSideProjection{
		TenantID: write.TenantID, CustomerID: sellerItem.CustomerID, ItemID: sellerItem.ID, Revision: write.SellerRevision, Role: sellerItem.Role,
	}
	return projection, nil
}

func supplyChainPublicationSourcesCurrent(ctx context.Context, transaction *gorm.DB, tenantID uint, item model.SupplyChainItem, revision uint, sources []model.SupplyChainItemEvidence) (bool, error) {
	if len(sources) == 0 {
		return false, nil
	}
	for _, source := range sources {
		current, err := SupplyChainNotificationEvidenceCurrent(ctx, transaction, tenantID, item, revision, source)
		if err != nil || !current {
			return false, err
		}
	}
	return true, nil
}

func supplyChainPublicationRecipientIsMember(ctx context.Context, transaction *gorm.DB, write SupplyChainNotificationPublicationWrite, proof SupplyChainNotificationSideProof, notificationWrite SupplyChainNotificationEventWrite, recipientWrite SupplyChainNotificationRecipientWrite, eventSnapshot *model.SupplyChainAccountGroupSnapshot) (bool, error) {
	if IsSupplyChainAutoGroupIDForTenant(write.TenantID, proof.GroupID) {
		for _, accountID := range []string{strings.TrimSpace(write.BuyerProof.AccountID), strings.TrimSpace(write.SellerProof.AccountID), strings.TrimSpace(proof.AccountID)} {
			if accountID == "" {
				continue
			}
			binding, bindingOK, bindingErr := CurrentSupplyChainNotificationAccountBinding(ctx, transaction, write.TenantID, accountID)
			if bindingErr != nil {
				return false, bindingErr
			}
			if !bindingOK || binding.AccountGroupID != proof.GroupID || binding.AccountGroupVersion != proof.GroupVersion {
				continue
			}
			matched, ownerErr := supplyChainOwnerSnapshotContains(ctx, transaction, write.TenantID, accountID, proof.GroupID, proof.GroupVersion, recipientWrite.EmployeeUserID, notificationWrite.GroupCode, recipientWrite.ChannelIdentity)
			if ownerErr != nil {
				return false, ownerErr
			}
			if matched {
				return true, nil
			}
		}
		return false, nil
	}
	if proof.AccountID == notificationWrite.ChannelAccountID && proof.GroupID == notificationWrite.GroupID && proof.GroupVersion == notificationWrite.GroupVersion {
		return eventSnapshot != nil && eventSnapshot.EmployeeUserID == recipientWrite.EmployeeUserID &&
			eventSnapshot.ChannelIdentity == recipientWrite.ChannelIdentity && eventSnapshot.IdentitySource == notificationWrite.GroupCode, nil
	}
	snapshot, err := loadSupplyChainPublicationGroupSnapshot(transaction, write.TenantID, proof.AccountID, proof.GroupID, proof.GroupVersion, recipientWrite.EmployeeUserID, notificationWrite.GroupCode)
	if err != nil {
		return false, err
	}
	return snapshot != nil && snapshot.EmployeeUserID == recipientWrite.EmployeeUserID &&
		snapshot.ChannelIdentity == recipientWrite.ChannelIdentity && snapshot.IdentitySource == notificationWrite.GroupCode, nil
}

func loadSupplyChainPublicationSources(transaction *gorm.DB, tenantID uint, itemID string, revision uint, sourceAccountID string) ([]model.SupplyChainItemEvidence, error) {
	var sources []model.SupplyChainItemEvidence
	err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, itemID, revision).
		Order("id ASC").
		Find(&sources).Error
	if err != nil {
		return nil, err
	}
	for index := range sources {
		if strings.TrimSpace(sources[index].ChannelAccountID) == "" && sources[index].SourceType == "manual" {
			sources[index].ChannelAccountID = sourceAccountID
		}
	}
	return sources, nil
}

func supplyChainPublicationSourceIdentity(evidence model.SupplyChainItemEvidence) string {
	messageID := ""
	if evidence.SystemMessageID > 0 {
		messageID = strconv.FormatUint(evidence.SystemMessageID, 10)
	}
	return strings.Join([]string{
		evidence.ID, evidence.ChannelAccountID, evidence.SourceType, evidence.ConversationID,
		messageID, evidence.ExternalEventID, evidence.AuthorID,
	}, "\x00")
}

func supplyChainPublicationProofSourceIdentity(source SupplyChainNotificationSourceVisibilityProof) string {
	return strings.Join([]string{
		source.EvidenceID, source.AccountID, source.SourceType, source.SessionID,
		source.MessageID, source.ExternalEventID, source.AuthorID,
	}, "\x00")
}

func supplyChainNotificationVisibilityAllows(proof SupplyChainNotificationVisibilityProof, tenantID uint, sources []model.SupplyChainItemEvidence) bool {
	if proof.TenantID != tenantID || !proof.Current || !proof.Proven || !proof.Customer || !proof.Item ||
		len(sources) == 0 || len(proof.Sources) != len(sources) {
		return false
	}
	matched := make([]bool, len(sources))
	for _, sourceProof := range proof.Sources {
		if !sourceProof.Visible {
			return false
		}
		proofIdentity := supplyChainPublicationProofSourceIdentity(sourceProof)
		found := false
		for index, source := range sources {
			if proofIdentity == supplyChainPublicationSourceIdentity(source) {
				if matched[index] || found {
					return false
				}
				matched[index] = true
				found = true
			}
		}
		if !found {
			return false
		}
	}
	for _, wasMatched := range matched {
		if !wasMatched {
			return false
		}
	}
	return true
}

func supplyChainPublicationOutboxKey(write SupplyChainNotificationPublicationWrite, event model.SupplyChainNotificationEvent, notificationWrite SupplyChainNotificationEventWrite, recipient SupplyChainNotificationRecipientWrite) string {
	if recipient.OutboxIdempotencyKey != "" {
		return recipient.OutboxIdempotencyKey
	}
	payload := fmt.Sprintf("%d|%s|%s|%s|%d|%d|%d|%s",
		write.TenantID, write.PairID, write.MaterialEventID, event.ChannelAccountID, event.GroupVersion,
		recipient.EmployeeUserID, recipient.IdentityVersion, notificationWrite.GroupCode)
	hash := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(hash[:])
}

func validSupplyChainNotificationPublicationWrite(write SupplyChainNotificationPublicationWrite) bool {
	if write.TenantID == 0 || write.MatchScopeVersion == 0 || write.BuyerRevision == 0 || write.SellerRevision == 0 ||
		!validSupplyChainPublicationIdentifier(write.PairID, 64) || !validSupplyChainPublicationIdentifier(write.BuyerItemID, 64) ||
		!validSupplyChainPublicationIdentifier(write.SellerItemID, 64) || !validSupplyChainPublicationIdentifier(write.MatchScopeID, 64) ||
		!validSupplyChainPublicationIdentifier(write.MaterialEventID, 128) || write.BuyerItemID == write.SellerItemID {
		return false
	}
	if !validSupplyChainNotificationSideProof(write.TenantID, write.BuyerProof) || !validSupplyChainNotificationSideProof(write.TenantID, write.SellerProof) {
		return false
	}
	if len(write.Notifications) == 0 || len(write.Notifications) > supplyChainNotificationPublicationMaxEvents {
		return false
	}
	seenAccounts := make(map[string]bool, len(write.Notifications))
	seenNotificationIDs := make(map[string]bool, len(write.Notifications))
	seenOutboxKeys := make(map[string]bool)
	for _, notificationWrite := range write.Notifications {
		accountChannelKey := notificationWrite.ChannelAccountID + "\x00" + notificationWrite.GroupCode
		if !validSupplyChainPublicationIdentifier(notificationWrite.NotificationID, 64) ||
			!validSupplyChainPublicationIdentifier(notificationWrite.ChannelAccountID, 128) ||
			!validSupplyChainPublicationIdentifier(notificationWrite.GroupID, 64) || notificationWrite.GroupVersion == 0 ||
			notificationWrite.TemplateVersion == 0 || !validSupplyChainNotificationChannel(notificationWrite.GroupCode) ||
			len(notificationWrite.Recipients) == 0 ||
			seenAccounts[accountChannelKey] || seenNotificationIDs[notificationWrite.NotificationID] {
			return false
		}
		seenAccounts[accountChannelKey] = true
		seenNotificationIDs[notificationWrite.NotificationID] = true
		accountSideMatched := false
		for _, proof := range []SupplyChainNotificationSideProof{write.BuyerProof, write.SellerProof} {
			if notificationWrite.ChannelAccountID != proof.AccountID {
				continue
			}
			if notificationWrite.GroupID != proof.GroupID || notificationWrite.GroupVersion != proof.GroupVersion {
				return false
			}
			accountSideMatched = true
		}
		if !accountSideMatched {
			return false
		}
		seenEmployees := make(map[uint]bool, len(notificationWrite.Recipients))
		for _, recipientWrite := range notificationWrite.Recipients {
			if recipientWrite.EmployeeUserID == 0 || seenEmployees[recipientWrite.EmployeeUserID] ||
				!validSupplyChainPublicationIdentifier(recipientWrite.ChannelIdentity, 256) ||
				recipientWrite.IdentityVersion == 0 ||
				recipientWrite.OutboxIdempotencyKey != "" && !validSupplyChainPublicationIdentifier(recipientWrite.OutboxIdempotencyKey, 160) ||
				!validSupplyChainNotificationVisibilityProof(write.TenantID, recipientWrite.BuyerVisibility) ||
				!validSupplyChainNotificationVisibilityProof(write.TenantID, recipientWrite.SellerVisibility) {
				return false
			}
			seenEmployees[recipientWrite.EmployeeUserID] = true
			if recipientWrite.OutboxIdempotencyKey != "" {
				if seenOutboxKeys[recipientWrite.OutboxIdempotencyKey] {
					return false
				}
				seenOutboxKeys[recipientWrite.OutboxIdempotencyKey] = true
			}
		}
	}
	return true
}

func validSupplyChainNotificationSideProof(tenantID uint, proof SupplyChainNotificationSideProof) bool {
	return proof.TenantID == tenantID && proof.Current && proof.GroupVersion > 0 && proof.BindingVersion > 0 &&
		validSupplyChainPublicationIdentifier(proof.AccountID, 128) && validSupplyChainPublicationIdentifier(proof.GroupID, 64)
}

func validSupplyChainNotificationVisibilityProof(tenantID uint, proof SupplyChainNotificationVisibilityProof) bool {
	if proof.TenantID != tenantID || !proof.Current {
		return false
	}
	seen := make(map[string]bool, len(proof.Sources))
	for _, source := range proof.Sources {
		if strings.EqualFold(source.SourceType, "manual") {
			if !validSupplyChainPublicationIdentifier(source.EvidenceID, 128) || !validSupplyChainPublicationIdentifier(source.AuthorID, 128) {
				return false
			}
		} else if strings.EqualFold(source.SourceType, "external_event") {
			if !validSupplyChainPublicationIdentifier(source.ExternalEventID, 128) || !validSupplyChainPublicationIdentifier(source.EvidenceID, 128) {
				return false
			}
		} else if !validSupplyChainPublicationIdentifier(source.SessionID, 128) || !validSupplyChainPublicationIdentifier(source.MessageID, 128) {
			return false
		}
		key := supplyChainPublicationProofSourceIdentity(source)
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func validSupplyChainPublicationIdentifier(value string, maxLength int) bool {
	return value != "" && len(value) <= maxLength && value == strings.TrimSpace(value) && !strings.ContainsAny(value, "\x00\r\n")
}

func validSupplyChainNotificationChannel(channel string) bool {
	switch channel {
	case "in_app", "wecom", "feishu", "telegram":
		return true
	default:
		return false
	}
}

func supplyChainPublicationOrderedNotifications(notifications []SupplyChainNotificationEventWrite) []SupplyChainNotificationEventWrite {
	ordered := make([]SupplyChainNotificationEventWrite, len(notifications))
	for index, notification := range notifications {
		ordered[index] = notification
		ordered[index].Recipients = append([]SupplyChainNotificationRecipientWrite(nil), notification.Recipients...)
		sort.Slice(ordered[index].Recipients, func(left, right int) bool {
			return ordered[index].Recipients[left].EmployeeUserID < ordered[index].Recipients[right].EmployeeUserID
		})
	}
	sort.Slice(ordered, func(left, right int) bool {
		if ordered[left].ChannelAccountID != ordered[right].ChannelAccountID {
			return ordered[left].ChannelAccountID < ordered[right].ChannelAccountID
		}
		return ordered[left].GroupCode < ordered[right].GroupCode
	})
	return ordered
}

func supplyChainPublicationPairID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint) string {
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  uint
		SellerItemID   string
		SellerRevision uint
	}{tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision})
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:])
}
