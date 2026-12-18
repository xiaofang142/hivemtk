package repository

import (
	"context"
	"errors"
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
	ActorUserID uint
	Action      string
	CustomerID  string
	EvidenceID  string
	BeforeState string
	AfterState  string
	Reason      string
	OccurredAt  time.Time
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
	if notificationID == "" || write.ActorUserID == 0 || write.CustomerID == "" || !validSupplyChainEmployeeAction(write.Action) || len(write.Reason) > 500 || len(write.BeforeState) > 24 || len(write.AfterState) > 24 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if write.Action == "dismissed" && write.Reason == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if write.OccurredAt.IsZero() {
		write.OccurredAt = time.Now().UTC()
	}
	var notification model.SupplyChainNotificationEvent
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, notificationID).First(&notification).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	var pair model.SupplyChainMatchPair
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, notification.PairID).First(&pair).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	buyerItemID := pair.BuyerItemID
	sellerItemID := pair.SellerItemID
	var pairItems []model.SupplyChainItem
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, []string{buyerItemID, sellerItemID}).Find(&pairItems).Error; err != nil {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if len(pairItems) < 2 && buyerItemID != sellerItemID {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if buyerItemID == sellerItemID && len(pairItems) != 1 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	var recipient model.SupplyChainNotificationRecipient
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND notification_id = ? AND employee_user_id = ?", tenantID, notification.ID, write.ActorUserID).First(&recipient).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	customerFound := false
	for _, item := range pairItems {
		if item.CustomerID == write.CustomerID {
			customerFound = true
			break
		}
	}
	if !customerFound {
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
			if item.ID == evidence.ItemID && item.CustomerID == write.CustomerID {
				evidenceCustomerMatches = true
				break
			}
		}
		if !evidenceCustomerMatches {
			return nil, ErrSupplyChainEmployeeActionInvalid
		}
	}
	action := &model.SupplyChainEmployeeAction{
		ID: uuid.NewString(), TenantID: tenantID, NotificationID: notification.ID,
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

func validSupplyChainEmployeeAction(action string) bool {
	switch action {
	case "accepted", "rejected", "interested", "dismissed", "claimed", "assigned", "qualified", "contacted", "resolved", "reopened", "delivered", "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}
