package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrSupplyChainEmployeeActionUnavailable = errors.New("supply-chain employee action unavailable")
	ErrSupplyChainEmployeeActionInvalid     = errors.New("supply-chain employee action invalid")
)

type SupplyChainEmployeeEventWrite struct {
	ActorUserID    uint
	Action         string
	CustomerID     string
	EvidenceID     string
	BeforeState    string
	AfterState     string
	Reason         string
	OccurredAt     time.Time
	IdempotencyKey string
}

type SupplyChainEmployeeActionRepository interface {
	RecordEmployeeAction(context.Context, uint, string, SupplyChainEmployeeEventWrite) (*model.SupplyChainEmployeeAction, error)
}

type supplyChainEmployeeActionRepository struct {
	database *gorm.DB
}

func NewSupplyChainEmployeeActionRepository() SupplyChainEmployeeActionRepository {
	return NewSupplyChainEmployeeActionRepositoryWithDB(db.GetDB())
}

func NewSupplyChainEmployeeActionRepositoryWithDB(database *gorm.DB) SupplyChainEmployeeActionRepository {
	return &supplyChainEmployeeActionRepository{database: database}
}

func (repository *supplyChainEmployeeActionRepository) RecordEmployeeAction(ctx context.Context, tenantID uint, notificationID string, write SupplyChainEmployeeEventWrite) (*model.SupplyChainEmployeeAction, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if repository == nil || repository.database == nil || ctx == nil || tenant.IsSystemScope(ctx) || !ok || contextTenantID == 0 || contextTenantID != tenantID || tenantID == 0 {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	notificationID = strings.TrimSpace(notificationID)
	write.CustomerID = strings.TrimSpace(write.CustomerID)
	write.EvidenceID = strings.TrimSpace(write.EvidenceID)
	write.Reason = strings.TrimSpace(write.Reason)
	write.BeforeState = strings.TrimSpace(write.BeforeState)
	write.AfterState = strings.TrimSpace(write.AfterState)
	write.IdempotencyKey = strings.TrimSpace(write.IdempotencyKey)
	if notificationID == "" || write.ActorUserID == 0 || (write.CustomerID == "" && !supplyChainEmployeeObservationActionRecord(write.Action)) || write.Action == "delivered" ||
		!validSupplyChainEmployeeAction(write.Action) || len(write.Reason) > 500 ||
		len(write.BeforeState) > 24 || len(write.AfterState) > 24 || len(write.IdempotencyKey) > 128 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if write.Action == "dismissed" && write.Reason == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if write.OccurredAt.IsZero() {
		write.OccurredAt = time.Now().UTC()
	}
	observation := supplyChainEmployeeObservationEvent(write.Action)
	if observation {
		write.BeforeState = ""
		write.AfterState = ""
		if write.Action == "evidence_accessed" && write.EvidenceID == "" {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
	} else {
		write.BeforeState = ""
		write.AfterState = ""
	}
	actionID := uuid.NewString()
	if write.IdempotencyKey != "" {
		digest := sha256.Sum256([]byte(tenantIDString(tenantID) + "|" + notificationID + "|" + tenantIDString(write.ActorUserID) + "|" + write.IdempotencyKey))
		actionID = "sca-" + hex.EncodeToString(digest[:])[:60]
		var existing model.SupplyChainEmployeeAction
		err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, actionID).First(&existing).Error
		if err == nil {
			if existing.TenantID != tenantID || existing.NotificationID != notificationID || existing.ActorUserID != write.ActorUserID ||
				existing.Action != write.Action || existing.CustomerID != write.CustomerID || existing.EvidenceID != write.EvidenceID {
				return nil, ErrSupplyChainEmployeeActionInvalid
			}
			return &existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
	}
	var notification model.SupplyChainNotificationEvent
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, notificationID).First(&notification).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if notification.TenantID != tenantID || notification.ID != notificationID || strings.TrimSpace(notification.PairID) == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	var pair model.SupplyChainMatchPair
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, notification.PairID).First(&pair).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if pair.TenantID != tenantID || pair.ID != notification.PairID || pair.InvalidatedAt != nil ||
		strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 ||
		pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	switch pair.Status {
	case "pending", "notified", "accepted":
	default:
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	var scopeAuthorization model.SupplyChainMatchScopeAuthorization
	if err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, strings.TrimSpace(*pair.MatchScopeID), *pair.MatchScopeVersion).
		First(&scopeAuthorization).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	scopeMap := map[supplyChainScopeVersionKey]model.SupplyChainMatchScopeAuthorization{
		{ID: scopeAuthorization.ID, Version: scopeAuthorization.Version}: scopeAuthorization,
	}
	liveGroups, err := supplyChainLiveScopeGroups(ctx, repository.database, tenantID, []model.SupplyChainMatchScopeAuthorization{scopeAuthorization})
	if err != nil {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if !supplyChainPairScopeActive(tenantID, pair, scopeMap, time.Now().UTC(), liveGroups) {
		if scopeAuthorization.AgentID != 0 || !IsSupplyChainAutoGroupIDForTenant(tenantID, scopeAuthorization.GrantedToGroupID) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		var pairSourceAccounts []model.SupplyChainItem
		if err := repository.database.WithContext(ctx).
			Where("tenant_id = ? AND id IN ?", tenantID, []string{pair.BuyerItemID, pair.SellerItemID}).
			Find(&pairSourceAccounts).Error; err != nil {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		if len(pairSourceAccounts) != 2 {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		legacyCurrent, legacyErr := supplyChainLegacyScopeCurrentForAccounts(
			ctx, repository.database, tenantID, scopeAuthorization,
			pairSourceAccounts[0].SourceAccountID, pairSourceAccounts[1].SourceAccountID,
		)
		if legacyErr != nil {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		if !legacyCurrent {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
	}
	buyerItemID := pair.BuyerItemID
	sellerItemID := pair.SellerItemID
	var pairItems []model.SupplyChainItem
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, []string{buyerItemID, sellerItemID}).Find(&pairItems).Error; err != nil {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if len(pairItems) < 2 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	now := time.Now().UTC()
	itemByID := make(map[string]model.SupplyChainItem, len(pairItems))
	for _, item := range pairItems {
		if item.TenantID != tenantID || item.ID == "" || strings.TrimSpace(item.CustomerID) == "" ||
			strings.TrimSpace(item.SourceAccountID) == "" || item.Status != model.SupplyChainStatusActive ||
			item.CurrentRevision == 0 || (item.ValidFrom != nil && now.Before(*item.ValidFrom)) ||
			(item.ValidUntil != nil && !now.Before(*item.ValidUntil)) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		itemByID[item.ID] = item
	}
	buyerItem, buyerExists := itemByID[buyerItemID]
	sellerItem, sellerExists := itemByID[sellerItemID]
	if !buyerExists || !sellerExists || buyerItem.Role != model.SupplyChainRoleBuyer || sellerItem.Role != model.SupplyChainRoleSeller ||
		SupplyChainItemVisibleRevision(buyerItem) != pair.BuyerRevision || SupplyChainItemVisibleRevision(sellerItem) != pair.SellerRevision {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	var recipient model.SupplyChainNotificationRecipient
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND notification_id = ? AND employee_user_id = ?", tenantID, notification.ID, write.ActorUserID).First(&recipient).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if recipient.TenantID != tenantID || recipient.NotificationID != notification.ID ||
		recipient.EmployeeUserID != write.ActorUserID || strings.TrimSpace(recipient.ChannelIdentity) == "" || recipient.IdentityVersion == 0 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	customerFound := false
	for _, item := range pairItems {
		if supplyChainEmployeeItemCustomerMatches(ctx, repository.database, tenantID, item, write.CustomerID) {
			customerFound = true
			break
		}
	}
	if !customerFound && write.CustomerID != "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if write.EvidenceID != "" {
		var evidence model.SupplyChainItemEvidence
		if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, write.EvidenceID).First(&evidence).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrSupplyChainEmployeeActionInvalid
			}
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		evidenceCustomerMatches := false
		for _, item := range pairItems {
			if item.ID == evidence.ItemID && (write.CustomerID == "" || supplyChainEmployeeItemCustomerMatches(ctx, repository.database, tenantID, item, write.CustomerID)) {
				evidenceCustomerMatches = true
				if write.CustomerID == "" {
					write.CustomerID = item.CustomerID
				}
				break
			}
		}
		if !evidenceCustomerMatches {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
	}
	if !observation {
		currentState, err := repository.currentSupplyChainEmployeeState(ctx, tenantID, notification.ID, write.CustomerID)
		if err != nil {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		afterState := supplyChainEmployeeActionState(write.Action)
		if !supplyChainEmployeeTransitionAllowed(currentState, afterState) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		write.BeforeState = currentState
		write.AfterState = afterState
	}
	action := &model.SupplyChainEmployeeAction{
		ID: actionID, TenantID: tenantID, NotificationID: notification.ID,
		ActorUserID: write.ActorUserID, Action: write.Action, PairID: pair.ID,
		CustomerID: write.CustomerID, EvidenceID: write.EvidenceID,
		BeforeState: write.BeforeState, AfterState: write.AfterState,
		Reason: write.Reason, OccurredAt: write.OccurredAt,
	}
	if err := repository.database.WithContext(ctx).Create(action).Error; err != nil {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	return action, nil
}

func tenantIDString(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}

func (repository *supplyChainEmployeeActionRepository) currentSupplyChainEmployeeState(ctx context.Context, tenantID uint, notificationID, customerID string) (string, error) {
	var latest model.SupplyChainEmployeeAction
	query := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND notification_id = ? AND customer_id = ? AND action NOT IN ?",
			tenantID, notificationID, customerID, []string{"read", "opened", "source_clicked", "evidence_accessed", "delivered"}).
		Order("occurred_at DESC, id DESC")
	err := query.First(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "unhandled", nil
	}
	if err != nil {
		return "", err
	}
	if latest.AfterState == "" {
		return "unhandled", nil
	}
	return latest.AfterState, nil
}

func supplyChainEmployeeItemCustomerMatches(ctx context.Context, database *gorm.DB, tenantID uint, item model.SupplyChainItem, customerID string) bool {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return false
	}
	if strings.TrimSpace(item.CustomerID) == customerID {
		return true
	}
	resolved, err := resolveSupplyChainCustomerForItem(ctx, database, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
	return err == nil && resolved != nil && resolved.ID == customerID
}

func supplyChainEmployeeObservationEvent(action string) bool {
	switch action {
	case "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}

func supplyChainEmployeeActionState(action string) string {
	switch action {
	case "accepted", "rejected", "interested", "dismissed", "claimed", "assigned", "qualified", "contacted", "resolved", "reopened":
		return action
	default:
		return "unhandled"
	}
}

func supplyChainEmployeeTransitionAllowed(current, next string) bool {
	switch current {
	case "", "unhandled", "reopened":
		switch next {
		case "claimed", "assigned", "qualified", "accepted", "interested", "dismissed", "rejected":
			return true
		}
	case "claimed":
		switch next {
		case "assigned", "qualified", "accepted", "interested", "contacted", "resolved", "dismissed", "rejected":
			return true
		}
	case "assigned":
		switch next {
		case "qualified", "accepted", "interested", "contacted", "resolved", "dismissed", "rejected":
			return true
		}
	case "qualified", "accepted", "interested":
		switch next {
		case "contacted", "resolved", "dismissed", "rejected":
			return true
		}
	case "contacted":
		switch next {
		case "resolved", "dismissed", "rejected":
			return true
		}
	case "dismissed", "rejected", "resolved":
		return next == "reopened"
	}
	return false
}

func validSupplyChainEmployeeAction(action string) bool {
	switch action {
	case "accepted", "rejected", "interested", "dismissed", "claimed", "assigned", "qualified", "contacted", "resolved", "reopened", "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}

func supplyChainEmployeeObservationActionRecord(action string) bool {
	switch action {
	case "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}
