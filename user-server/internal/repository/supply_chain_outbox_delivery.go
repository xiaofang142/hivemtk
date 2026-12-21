package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainOutboxUnavailable = errors.New("supply-chain outbox unavailable")
	ErrSupplyChainOutboxInvalid     = errors.New("supply-chain outbox invalid")
	ErrSupplyChainOutboxNotFound    = errors.New("supply-chain outbox not found")
	ErrSupplyChainOutboxConflict    = errors.New("supply-chain outbox conflict")
)

type SupplyChainOutboxTransitionWrite struct {
	TenantID               uint
	DeliveryID             uint64
	ExpectedStatus         string
	ExpectedAttempts       int
	ExpectedLastAttemptKey string
	ExpectedClaimToken     string
	NextStatus             string
	Attempts               int
	LastAttemptKey         string
	FailureCode            string
	NextAttemptAt          *time.Time
	LastAttemptAt          *time.Time
	Outcome                string
	AuditAction            string
	Reason                 string
	ActorUserID            uint
	OccurredAt             time.Time
}

type SupplyChainOutboxManualResolutionWrite struct {
	TenantID              uint
	DeliveryID            uint64
	ActorUserID           uint
	NextStatus            string
	Reason                string
	VerificationReference string
	OccurredAt            time.Time
}

type SupplyChainOutboxDeliveryRepository interface {
	GetSupplyChainOutboxDelivery(context.Context, uint, uint64) (*model.SupplyChainOutboxDelivery, error)
	ApplySupplyChainDeliveryTransition(context.Context, SupplyChainOutboxTransitionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error)
}

type SupplyChainOutboxManualResolutionRepository interface {
	SupplyChainOutboxDeliveryRepository
	ManuallyResolveUnknownSupplyChainDelivery(context.Context, SupplyChainOutboxManualResolutionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error)
}

type supplyChainOutboxDeliveryRepository struct {
	database *gorm.DB
}

func NewSupplyChainOutboxDeliveryRepository() SupplyChainOutboxManualResolutionRepository {
	return NewSupplyChainOutboxDeliveryRepositoryWithDB(db.GetDB())
}

func NewSupplyChainOutboxDeliveryRepositoryWithDB(database *gorm.DB) SupplyChainOutboxManualResolutionRepository {
	return &supplyChainOutboxDeliveryRepository{database: database}
}

func (repository *supplyChainOutboxDeliveryRepository) GetSupplyChainOutboxDelivery(ctx context.Context, tenantID uint, deliveryID uint64) (*model.SupplyChainOutboxDelivery, error) {
	if !repository.available(ctx, tenantID) || deliveryID == 0 {
		return nil, ErrSupplyChainOutboxUnavailable
	}
	var delivery model.SupplyChainOutboxDelivery
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, deliveryID).First(&delivery).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainOutboxNotFound
		}
		return nil, ErrSupplyChainOutboxUnavailable
	}
	return &delivery, nil
}

func (repository *supplyChainOutboxDeliveryRepository) ApplySupplyChainDeliveryTransition(ctx context.Context, write SupplyChainOutboxTransitionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	if !repository.available(ctx, write.TenantID) {
		return nil, nil, ErrSupplyChainOutboxUnavailable
	}
	if !validSupplyChainOutboxTransitionWrite(write) {
		return nil, nil, ErrSupplyChainOutboxInvalid
	}
	write.OccurredAt = write.OccurredAt.UTC()
	var updated model.SupplyChainOutboxDelivery
	var history model.SupplyChainOutboxDeliveryHistory
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var delivery model.SupplyChainOutboxDelivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", write.TenantID, write.DeliveryID).First(&delivery).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainOutboxNotFound
			}
			return ErrSupplyChainOutboxUnavailable
		}
		if delivery.Status != write.ExpectedStatus || int(delivery.AttemptCount) != write.ExpectedAttempts || delivery.LastAttemptKey != write.ExpectedLastAttemptKey ||
			delivery.ClaimToken != write.ExpectedClaimToken {
			return ErrSupplyChainOutboxConflict
		}
		delivery.Status = write.NextStatus
		delivery.AttemptCount = uint(write.Attempts)
		delivery.LastAttemptKey = write.LastAttemptKey
		delivery.FailureCode = write.FailureCode
		delivery.NextAttemptAt = write.NextAttemptAt
		delivery.LastAttemptAt = write.LastAttemptAt
		delivery.ClaimToken = ""
		delivery.LeaseUntil = nil
		if err := transaction.Model(&model.SupplyChainOutboxDelivery{}).
			Where("tenant_id = ? AND id = ?", write.TenantID, write.DeliveryID).Updates(map[string]any{
			"status":           delivery.Status,
			"attempt_count":    delivery.AttemptCount,
			"last_attempt_key": delivery.LastAttemptKey,
			"failure_code":     delivery.FailureCode,
			"next_attempt_at":  delivery.NextAttemptAt,
			"last_attempt_at":  delivery.LastAttemptAt,
			"claim_token":      "",
			"lease_until":      nil,
		}).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		history = model.SupplyChainOutboxDeliveryHistory{
			TenantID:       write.TenantID,
			DeliveryID:     write.DeliveryID,
			RecipientID:    delivery.RecipientID,
			AttemptKey:     write.LastAttemptKey,
			Outcome:        write.Outcome,
			PreviousStatus: write.ExpectedStatus,
			NextStatus:     write.NextStatus,
			Attempts:       uint(write.Attempts),
			FailureCode:    write.FailureCode,
			AuditAction:    write.AuditAction,
			Reason:         write.Reason,
			ActorUserID:    write.ActorUserID,
			OccurredAt:     write.OccurredAt,
		}
		if err := transaction.Create(&history).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if err := synchronizeSupplyChainNotificationEventStatus(transaction, write.TenantID, delivery.RecipientID); err != nil {
			return err
		}
		updated = delivery
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &updated, &history, nil
}

func (repository *supplyChainOutboxDeliveryRepository) ManuallyResolveUnknownSupplyChainDelivery(ctx context.Context, write SupplyChainOutboxManualResolutionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	if !repository.available(ctx, write.TenantID) || write.DeliveryID == 0 || write.ActorUserID == 0 {
		return nil, nil, ErrSupplyChainOutboxUnavailable
	}
	if (write.NextStatus != "delivered" && write.NextStatus != "failed") || strings.TrimSpace(write.Reason) == "" ||
		strings.TrimSpace(write.VerificationReference) == "" || len(write.VerificationReference) > 512 || write.OccurredAt.IsZero() {
		return nil, nil, ErrSupplyChainOutboxInvalid
	}
	write.Reason = strings.TrimSpace(write.Reason)
	write.VerificationReference = strings.TrimSpace(write.VerificationReference)
	write.OccurredAt = write.OccurredAt.UTC()
	var updated model.SupplyChainOutboxDelivery
	var history model.SupplyChainOutboxDeliveryHistory
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainTenantAdmin(transaction, ctx, write.TenantID, write.ActorUserID); err != nil {
			if errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
				return ErrSupplyChainScopeAdminForbidden
			}
			return ErrSupplyChainOutboxUnavailable
		}
		var delivery model.SupplyChainOutboxDelivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", write.TenantID, write.DeliveryID).First(&delivery).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainOutboxNotFound
			}
			return ErrSupplyChainOutboxUnavailable
		}
		if transaction.Migrator().HasTable(&model.SupplyChainOutboxDeliveryPart{}) {
			var parts []model.SupplyChainOutboxDeliveryPart
			if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("tenant_id = ? AND delivery_id = ?", write.TenantID, write.DeliveryID).
				Order("part_index ASC").Find(&parts).Error; err != nil {
				return ErrSupplyChainOutboxUnavailable
			}
			if len(parts) > 0 {
				resolvedHistory, resolveErr := resolveSupplyChainMultipartManualResolution(transaction, write, &delivery, parts)
				if resolveErr != nil {
					return resolveErr
				}
				history = *resolvedHistory
				if err := synchronizeSupplyChainNotificationEventStatus(transaction, write.TenantID, delivery.RecipientID); err != nil {
					return err
				}
				if err := transaction.Where("tenant_id = ? AND id = ?", write.TenantID, write.DeliveryID).First(&updated).Error; err != nil {
					return ErrSupplyChainOutboxUnavailable
				}
				return nil
			}
		}
		if delivery.Status != "unknown" {
			return ErrSupplyChainOutboxConflict
		}
		previousStatus := delivery.Status
		delivery.Status = write.NextStatus
		delivery.FailureCode = ""
		if write.NextStatus == "failed" {
			delivery.FailureCode = "delivery_manually_confirmed_failed"
		}
		delivery.ClaimToken = ""
		delivery.LeaseUntil = nil
		if err := transaction.Model(&model.SupplyChainOutboxDelivery{}).
			Where("tenant_id = ? AND id = ? AND status = ?", write.TenantID, write.DeliveryID, "unknown").
			Updates(map[string]any{
				"status": delivery.Status, "failure_code": delivery.FailureCode,
				"next_attempt_at": nil, "claim_token": "", "lease_until": nil,
			}).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		outcome := "manual-delivered"
		if write.NextStatus == "failed" {
			outcome = "manual-failed"
		}
		history = model.SupplyChainOutboxDeliveryHistory{
			TenantID: write.TenantID, DeliveryID: write.DeliveryID, RecipientID: delivery.RecipientID,
			AttemptKey: delivery.LastAttemptKey, Outcome: outcome, PreviousStatus: previousStatus,
			NextStatus: write.NextStatus, Attempts: delivery.AttemptCount, FailureCode: delivery.FailureCode,
			AuditAction: "delivery_manually_reconciled", Reason: write.Reason,
			VerificationReference: write.VerificationReference, ActorUserID: write.ActorUserID, OccurredAt: write.OccurredAt,
		}
		if err := transaction.Create(&history).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if err := synchronizeSupplyChainNotificationEventStatus(transaction, write.TenantID, delivery.RecipientID); err != nil {
			return err
		}
		updated = delivery
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &updated, &history, nil
}

func synchronizeSupplyChainNotificationEventStatus(transaction *gorm.DB, tenantID uint, recipientID uint64) error {
	var recipient model.SupplyChainNotificationRecipient
	if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, recipientID).First(&recipient).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	var event model.SupplyChainNotificationEvent
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenantID, recipient.NotificationID).First(&event).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	if event.Status == "failed" {
		return nil
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := transaction.Table("supply_chain_outbox_deliveries AS deliveries").
		Select("deliveries.status").
		Joins("JOIN supply_chain_notification_recipients AS recipients ON recipients.tenant_id = deliveries.tenant_id AND recipients.id = deliveries.recipient_id").
		Where("deliveries.tenant_id = ? AND recipients.notification_id = ?", tenantID, event.ID).
		Find(&deliveries).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	if len(deliveries) == 0 {
		return ErrSupplyChainOutboxUnavailable
	}
	status := supplyChainNotificationEventStatus(deliveries)
	if event.Status == status {
		return nil
	}
	if err := transaction.Model(&model.SupplyChainNotificationEvent{}).
		Where("tenant_id = ? AND id = ?", tenantID, event.ID).
		Update("status", status).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	return nil
}

func supplyChainNotificationEventStatus(deliveries []model.SupplyChainOutboxDelivery) string {
	hasPending := false
	hasUnknown := false
	hasSuccessfulDelivery := false
	allFailed := true
	for _, delivery := range deliveries {
		switch delivery.Status {
		case "pending":
			hasPending = true
			allFailed = false
		case "unknown":
			hasUnknown = true
			allFailed = false
		case "sent", "delivered":
			hasSuccessfulDelivery = true
			allFailed = false
		case "failed":
		default:
			return "pending"
		}
	}
	if hasPending {
		return "pending"
	}
	if hasUnknown {
		return "unknown"
	}
	if allFailed {
		return "failed"
	}
	if hasSuccessfulDelivery {
		return "sent"
	}
	return "pending"
}

func (repository *supplyChainOutboxDeliveryRepository) available(ctx context.Context, tenantID uint) bool {
	if repository == nil || repository.database == nil || ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func validSupplyChainOutboxTransitionWrite(write SupplyChainOutboxTransitionWrite) bool {
	if write.DeliveryID == 0 || write.ExpectedAttempts < 0 || write.Attempts < 0 || write.OccurredAt.IsZero() ||
		len(write.LastAttemptKey) > 160 || len(write.FailureCode) > 64 ||
		!supplyChainOutboxStatusValid(write.ExpectedStatus) || !supplyChainOutboxStatusValid(write.NextStatus) ||
		!supplyChainOutboxOutcomeValid(write.Outcome) || strings.TrimSpace(write.AuditAction) == "" {
		return false
	}
	return true
}

func supplyChainOutboxStatusValid(status string) bool {
	switch status {
	case "pending", "sent", "delivered", "failed", "unknown":
		return true
	default:
		return false
	}
}

func supplyChainOutboxOutcomeValid(outcome string) bool {
	switch outcome {
	case "accepted", "confirmed", "sent", "delivered", "failed-retryable", "permanent", "unknown", "timeout":
		return true
	default:
		return false
	}
}
