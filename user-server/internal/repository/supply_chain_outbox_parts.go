package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SupplyChainOutboxPartMaxCount = 20
	supplyChainOutboxPartLeaseMax = 500
)

type SupplyChainOutboxPartMetadata struct {
	PartIndex         uint
	PartCount         uint
	IdempotencyKey    string
	ContentHash       string
	ContentRuneLength uint
	ContentByteLength uint
	TemplateVersion   uint
	RenderMode        string
}

type SupplyChainOutboxPartEnsureWrite struct {
	TenantID   uint
	DeliveryID uint64
	Parts      []SupplyChainOutboxPartMetadata
}

type SupplyChainOutboxPartClaimWrite struct {
	TenantID               uint
	DeliveryID             uint64
	PartIndex              uint
	ClaimToken             string
	ExpectedAttempts       int
	ExpectedLastAttemptKey string
	Now                    time.Time
	LeaseUntil             time.Time
}

type SupplyChainOutboxPartTransitionWrite struct {
	TenantID               uint
	DeliveryID             uint64
	PartIndex              uint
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

type SupplyChainOutboxPartStore interface {
	EnsureSupplyChainOutboxDeliveryParts(context.Context, SupplyChainOutboxPartEnsureWrite) ([]model.SupplyChainOutboxDeliveryPart, error)
	ListSupplyChainOutboxDeliveryParts(context.Context, uint, uint64) ([]model.SupplyChainOutboxDeliveryPart, error)
	ClaimSupplyChainOutboxDeliveryPart(context.Context, SupplyChainOutboxPartClaimWrite) (bool, error)
	ListExpiredSupplyChainOutboxDeliveryPartClaims(context.Context, uint, time.Time, int) ([]model.SupplyChainOutboxDeliveryPart, error)
	ApplySupplyChainOutboxDeliveryPartTransition(context.Context, SupplyChainOutboxPartTransitionWrite) (*model.SupplyChainOutboxDeliveryPart, *model.SupplyChainOutboxDeliveryHistory, error)
}

func SupplyChainOutboxPartIdempotencyKey(deliveryKey string, partIndex uint) string {
	return fmt.Sprintf("%s:part:%d", strings.TrimSpace(deliveryKey), partIndex)
}

func SupplyChainOutboxPartContentHash(title string, body string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(title + "\n" + body)))
	return hex.EncodeToString(sum[:])
}

func (repository *supplyChainOutboxDeliveryRepository) EnsureSupplyChainOutboxDeliveryParts(ctx context.Context, write SupplyChainOutboxPartEnsureWrite) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if !repository.available(ctx, write.TenantID) || write.DeliveryID == 0 || !validSupplyChainOutboxPartEnsureWrite(write) {
		return nil, ErrSupplyChainOutboxInvalid
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var delivery model.SupplyChainOutboxDelivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", write.TenantID, write.DeliveryID).First(&delivery).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainOutboxNotFound
			}
			return ErrSupplyChainOutboxUnavailable
		}
		for _, metadata := range write.Parts {
			if metadata.IdempotencyKey != SupplyChainOutboxPartIdempotencyKey(delivery.IdempotencyKey, metadata.PartIndex) {
				return ErrSupplyChainOutboxInvalid
			}
		}
		var existing []model.SupplyChainOutboxDeliveryPart
		if err := transaction.Where("tenant_id = ? AND delivery_id = ?", write.TenantID, write.DeliveryID).
			Order("part_index ASC").Find(&existing).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if len(existing) > 0 && len(existing) != len(write.Parts) {
			return ErrSupplyChainOutboxConflict
		}
		if len(existing) == 0 {
			rows := make([]model.SupplyChainOutboxDeliveryPart, 0, len(write.Parts))
			for _, metadata := range write.Parts {
				rows = append(rows, model.SupplyChainOutboxDeliveryPart{
					TenantID: write.TenantID, DeliveryID: write.DeliveryID,
					PartIndex: metadata.PartIndex, PartCount: metadata.PartCount,
					IdempotencyKey: metadata.IdempotencyKey, Status: "pending",
					ContentHash: metadata.ContentHash, ContentRuneLength: metadata.ContentRuneLength,
					ContentByteLength: metadata.ContentByteLength, TemplateVersion: metadata.TemplateVersion,
					RenderMode: metadata.RenderMode,
				})
			}
			if err := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
				return ErrSupplyChainOutboxUnavailable
			}
		}
		if err := transaction.Where("tenant_id = ? AND delivery_id = ?", write.TenantID, write.DeliveryID).
			Order("part_index ASC").Find(&existing).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if len(existing) != len(write.Parts) {
			return ErrSupplyChainOutboxConflict
		}
		for index := range existing {
			metadata := write.Parts[index]
			part := &existing[index]
			if part.PartIndex != metadata.PartIndex || part.PartCount != metadata.PartCount ||
				part.IdempotencyKey != metadata.IdempotencyKey {
				return ErrSupplyChainOutboxConflict
			}
			hashChanged := strings.TrimSpace(part.ContentHash) != metadata.ContentHash ||
				part.ContentRuneLength != metadata.ContentRuneLength ||
				part.ContentByteLength != metadata.ContentByteLength ||
				part.TemplateVersion != metadata.TemplateVersion || part.RenderMode != metadata.RenderMode
			if !hashChanged {
				continue
			}
			if part.Status != "pending" || part.ClaimToken != "" {
				return ErrSupplyChainOutboxConflict
			}
			if err := transaction.Model(&model.SupplyChainOutboxDeliveryPart{}).
				Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ''", write.TenantID, part.ID, "pending").
				Updates(map[string]any{
					"content_hash": metadata.ContentHash, "content_rune_length": metadata.ContentRuneLength,
					"content_byte_length": metadata.ContentByteLength, "template_version": metadata.TemplateVersion,
					"render_mode": metadata.RenderMode,
				}).Error; err != nil {
				return ErrSupplyChainOutboxUnavailable
			}
			part.ContentHash = metadata.ContentHash
			part.ContentRuneLength = metadata.ContentRuneLength
			part.ContentByteLength = metadata.ContentByteLength
			part.TemplateVersion = metadata.TemplateVersion
			part.RenderMode = metadata.RenderMode
		}
		parts = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return parts, nil
}

func (repository *supplyChainOutboxDeliveryRepository) ListSupplyChainOutboxDeliveryParts(ctx context.Context, tenantID uint, deliveryID uint64) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if !repository.available(ctx, tenantID) || deliveryID == 0 {
		return nil, ErrSupplyChainOutboxUnavailable
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND delivery_id = ?", tenantID, deliveryID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		return nil, ErrSupplyChainOutboxUnavailable
	}
	return parts, nil
}

func (repository *supplyChainOutboxDeliveryRepository) ClaimSupplyChainOutboxDeliveryPart(ctx context.Context, write SupplyChainOutboxPartClaimWrite) (bool, error) {
	if !repository.available(ctx, write.TenantID) || !validSupplyChainOutboxPartClaimWrite(write) {
		return false, ErrSupplyChainOutboxInvalid
	}
	now := write.Now.UTC()
	leaseUntil := write.LeaseUntil.UTC()
	result := repository.database.WithContext(ctx).Model(&model.SupplyChainOutboxDeliveryPart{}).
		Where("tenant_id = ? AND delivery_id = ? AND part_index = ? AND status = ? AND claim_token = ''",
			write.TenantID, write.DeliveryID, write.PartIndex, "pending").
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

func (repository *supplyChainOutboxDeliveryRepository) ListExpiredSupplyChainOutboxDeliveryPartClaims(ctx context.Context, tenantID uint, now time.Time, limit int) ([]model.SupplyChainOutboxDeliveryPart, error) {
	if !repository.available(ctx, tenantID) || now.IsZero() {
		return nil, ErrSupplyChainOutboxUnavailable
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > supplyChainOutboxPartLeaseMax {
		limit = supplyChainOutboxPartLeaseMax
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND claim_token <> '' AND lease_until IS NOT NULL AND lease_until <= ?", tenantID, "pending", now.UTC()).
		Order("lease_until ASC, id ASC").Limit(limit).Find(&parts).Error; err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainOutboxUnavailable, err)
	}
	return parts, nil
}

func (repository *supplyChainOutboxDeliveryRepository) ApplySupplyChainOutboxDeliveryPartTransition(ctx context.Context, write SupplyChainOutboxPartTransitionWrite) (*model.SupplyChainOutboxDeliveryPart, *model.SupplyChainOutboxDeliveryHistory, error) {
	if !repository.available(ctx, write.TenantID) || !validSupplyChainOutboxPartTransitionWrite(write) {
		return nil, nil, ErrSupplyChainOutboxInvalid
	}
	write.OccurredAt = write.OccurredAt.UTC()
	var updated model.SupplyChainOutboxDeliveryPart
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
		var part model.SupplyChainOutboxDeliveryPart
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND delivery_id = ? AND part_index = ?", write.TenantID, write.DeliveryID, write.PartIndex).
			First(&part).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainOutboxNotFound
			}
			return ErrSupplyChainOutboxUnavailable
		}
		if part.Status != write.ExpectedStatus || int(part.AttemptCount) != write.ExpectedAttempts ||
			part.LastAttemptKey != write.ExpectedLastAttemptKey || part.ClaimToken != write.ExpectedClaimToken {
			return ErrSupplyChainOutboxConflict
		}
		part.Status = write.NextStatus
		part.AttemptCount = uint(write.Attempts)
		part.LastAttemptKey = write.LastAttemptKey
		part.FailureCode = write.FailureCode
		part.NextAttemptAt = write.NextAttemptAt
		part.LastAttemptAt = write.LastAttemptAt
		part.ClaimToken = ""
		part.LeaseUntil = nil
		part.UpdatedAt = write.OccurredAt
		if err := transaction.Model(&model.SupplyChainOutboxDeliveryPart{}).
			Where("tenant_id = ? AND id = ?", write.TenantID, part.ID).
			Updates(map[string]any{
				"status": part.Status, "attempt_count": part.AttemptCount,
				"last_attempt_key": part.LastAttemptKey, "failure_code": part.FailureCode,
				"next_attempt_at": part.NextAttemptAt, "last_attempt_at": part.LastAttemptAt,
				"claim_token": "", "lease_until": nil, "updated_at": write.OccurredAt,
			}).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		history = model.SupplyChainOutboxDeliveryHistory{
			TenantID: write.TenantID, DeliveryID: write.DeliveryID, PartIndex: part.PartIndex,
			RecipientID: delivery.RecipientID, AttemptKey: write.LastAttemptKey,
			Outcome: write.Outcome, PreviousStatus: write.ExpectedStatus, NextStatus: write.NextStatus,
			Attempts: uint(write.Attempts), FailureCode: write.FailureCode, AuditAction: write.AuditAction,
			Reason: write.Reason, ActorUserID: write.ActorUserID, OccurredAt: write.OccurredAt,
		}
		if err := transaction.Create(&history).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if write.NextStatus == "failed" {
			if err := failSupplyChainOutboxSubsequentParts(transaction, write, delivery, part.PartIndex); err != nil {
				return err
			}
		}
		if err := synchronizeSupplyChainMultipartDelivery(transaction, write.TenantID, delivery, write.OccurredAt); err != nil {
			return err
		}
		if err := synchronizeSupplyChainNotificationEventStatus(transaction, write.TenantID, delivery.RecipientID); err != nil {
			return err
		}
		updated = part
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &updated, &history, nil
}

func failSupplyChainOutboxSubsequentParts(transaction *gorm.DB, write SupplyChainOutboxPartTransitionWrite, delivery model.SupplyChainOutboxDelivery, failedPartIndex uint) error {
	var laterParts []model.SupplyChainOutboxDeliveryPart
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND delivery_id = ? AND part_index > ? AND status = ?", write.TenantID, write.DeliveryID, failedPartIndex, "pending").
		Order("part_index ASC").Find(&laterParts).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	for index := range laterParts {
		part := &laterParts[index]
		failureCode := "delivery_predecessor_failed"
		part.Status = "failed"
		part.FailureCode = failureCode
		part.NextAttemptAt = nil
		part.ClaimToken = ""
		part.LeaseUntil = nil
		part.UpdatedAt = write.OccurredAt
		if err := transaction.Model(&model.SupplyChainOutboxDeliveryPart{}).
			Where("tenant_id = ? AND id = ?", write.TenantID, part.ID).
			Updates(map[string]any{
				"status": part.Status, "failure_code": part.FailureCode,
				"next_attempt_at": nil, "claim_token": "", "lease_until": nil, "updated_at": write.OccurredAt,
			}).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		history := model.SupplyChainOutboxDeliveryHistory{
			TenantID: write.TenantID, DeliveryID: write.DeliveryID, PartIndex: part.PartIndex,
			RecipientID: delivery.RecipientID, AttemptKey: part.LastAttemptKey,
			Outcome: "permanent", PreviousStatus: "pending", NextStatus: "failed",
			Attempts: part.AttemptCount, FailureCode: failureCode, AuditAction: "delivery_failed_terminal",
			Reason: "predecessor_part_failed", ActorUserID: write.ActorUserID, OccurredAt: write.OccurredAt,
		}
		if err := transaction.Create(&history).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
	}
	return nil
}

func synchronizeSupplyChainMultipartDelivery(transaction *gorm.DB, tenantID uint, delivery model.SupplyChainOutboxDelivery, occurredAt time.Time) error {
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := transaction.Where("tenant_id = ? AND delivery_id = ?", tenantID, delivery.ID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	status, failureCode, nextAttemptAt, attempts, lastAttemptAt, lastAttemptKey := supplyChainMultipartDeliveryAggregate(parts)
	updates := map[string]any{
		"status": status, "failure_code": failureCode, "next_attempt_at": nextAttemptAt,
		"attempt_count": attempts, "last_attempt_at": lastAttemptAt, "last_attempt_key": lastAttemptKey,
		"claim_token": "", "lease_until": nil, "updated_at": occurredAt.UTC(),
	}
	if err := transaction.Model(&model.SupplyChainOutboxDelivery{}).
		Where("tenant_id = ? AND id = ?", tenantID, delivery.ID).Updates(updates).Error; err != nil {
		return ErrSupplyChainOutboxUnavailable
	}
	return nil
}

func supplyChainMultipartDeliveryAggregate(parts []model.SupplyChainOutboxDeliveryPart) (string, string, *time.Time, uint, *time.Time, string) {
	if len(parts) == 0 {
		return "pending", "", nil, 0, nil, ""
	}
	hasPending := false
	hasUnknown := false
	hasFailed := false
	allDelivered := true
	allSentOrDelivered := true
	var maxAttempts uint
	var lastAttemptAt *time.Time
	var lastAttemptKey string
	var firstPendingNext *time.Time
	var firstPendingFailure string
	var firstUnknownFailure string
	var firstFailedFailure string
	firstPendingSeen := false
	for _, part := range parts {
		if part.AttemptCount > maxAttempts {
			maxAttempts = part.AttemptCount
		}
		if part.LastAttemptAt != nil && (lastAttemptAt == nil || part.LastAttemptAt.After(*lastAttemptAt)) {
			lastAttemptAt = part.LastAttemptAt
		}
		if part.LastAttemptKey != "" {
			lastAttemptKey = part.LastAttemptKey
		}
		switch part.Status {
		case "pending":
			hasPending = true
			allDelivered = false
			allSentOrDelivered = false
			if !firstPendingSeen {
				firstPendingSeen = true
				firstPendingNext = part.NextAttemptAt
				firstPendingFailure = part.FailureCode
			}
		case "unknown":
			hasUnknown = true
			allDelivered = false
			allSentOrDelivered = false
			if firstUnknownFailure == "" {
				firstUnknownFailure = part.FailureCode
			}
		case "failed":
			hasFailed = true
			allDelivered = false
			allSentOrDelivered = false
			if firstFailedFailure == "" {
				firstFailedFailure = part.FailureCode
			}
		case "delivered":
		case "sent":
			allDelivered = false
		default:
			allDelivered = false
			allSentOrDelivered = false
		}
	}
	if hasPending {
		next := firstPendingNext
		if next != nil {
			utc := next.UTC()
			next = &utc
		}
		return "pending", firstPendingFailure, next, maxAttempts, lastAttemptAt, lastAttemptKey
	}
	if hasUnknown {
		failureCode := firstUnknownFailure
		if failureCode == "" {
			failureCode = "delivery_manual_reconciliation_required"
		}
		return "unknown", failureCode, nil, maxAttempts, lastAttemptAt, lastAttemptKey
	}
	if hasFailed {
		failureCode := firstFailedFailure
		if failureCode == "" {
			failureCode = "delivery_permanent_failure"
		}
		return "failed", failureCode, nil, maxAttempts, lastAttemptAt, lastAttemptKey
	}
	if allDelivered {
		return "delivered", "", nil, maxAttempts, lastAttemptAt, lastAttemptKey
	}
	if allSentOrDelivered {
		return "sent", "", nil, maxAttempts, lastAttemptAt, lastAttemptKey
	}
	return "pending", firstPendingFailure, nil, maxAttempts, lastAttemptAt, lastAttemptKey
}

func resolveSupplyChainMultipartManualResolution(
	transaction *gorm.DB,
	write SupplyChainOutboxManualResolutionWrite,
	delivery *model.SupplyChainOutboxDelivery,
	parts []model.SupplyChainOutboxDeliveryPart,
) (*model.SupplyChainOutboxDeliveryHistory, error) {
	unknownParts := make([]model.SupplyChainOutboxDeliveryPart, 0, len(parts))
	for _, part := range parts {
		if part.Status == "unknown" {
			unknownParts = append(unknownParts, part)
		}
	}
	if len(unknownParts) == 0 {
		return nil, ErrSupplyChainOutboxConflict
	}
	lastUnknownIndex := uint(0)
	for _, part := range unknownParts {
		if part.PartIndex > lastUnknownIndex {
			lastUnknownIndex = part.PartIndex
		}
	}
	outcome := "manual-delivered"
	failureCode := ""
	if write.NextStatus == "failed" {
		outcome = "manual-failed"
		failureCode = "delivery_manually_confirmed_failed"
	}
	var representative *model.SupplyChainOutboxDeliveryHistory
	resolvePart := func(part *model.SupplyChainOutboxDeliveryPart, previousStatus string, nextStatus string, nextFailureCode string, attempts uint) error {
		part.Status = nextStatus
		part.FailureCode = nextFailureCode
		part.AttemptCount = attempts
		part.ClaimToken = ""
		part.LeaseUntil = nil
		part.NextAttemptAt = nil
		part.UpdatedAt = write.OccurredAt
		if err := transaction.Model(&model.SupplyChainOutboxDeliveryPart{}).
			Where("tenant_id = ? AND id = ?", write.TenantID, part.ID).
			Updates(map[string]any{
				"status": part.Status, "failure_code": part.FailureCode, "attempt_count": part.AttemptCount,
				"next_attempt_at": nil, "claim_token": "", "lease_until": nil, "updated_at": write.OccurredAt,
			}).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		history := model.SupplyChainOutboxDeliveryHistory{
			TenantID: write.TenantID, DeliveryID: write.DeliveryID, PartIndex: part.PartIndex,
			RecipientID: delivery.RecipientID, AttemptKey: part.LastAttemptKey, Outcome: outcome,
			PreviousStatus: previousStatus, NextStatus: nextStatus, Attempts: part.AttemptCount,
			FailureCode: part.FailureCode, AuditAction: "delivery_manually_reconciled",
			Reason: write.Reason, VerificationReference: write.VerificationReference,
			ActorUserID: write.ActorUserID, OccurredAt: write.OccurredAt,
		}
		if err := transaction.Create(&history).Error; err != nil {
			return ErrSupplyChainOutboxUnavailable
		}
		if representative == nil {
			copy := history
			representative = &copy
		}
		return nil
	}
	for index := range parts {
		part := &parts[index]
		if part.Status == "unknown" {
			if err := resolvePart(part, "unknown", write.NextStatus, failureCode, part.AttemptCount); err != nil {
				return nil, err
			}
			continue
		}
		if write.NextStatus == "failed" && part.Status == "pending" && part.PartIndex > lastUnknownIndex {
			if err := resolvePart(part, "pending", "failed", failureCode, part.AttemptCount); err != nil {
				return nil, err
			}
		}
	}
	if representative == nil {
		return nil, ErrSupplyChainOutboxConflict
	}
	if err := synchronizeSupplyChainMultipartDelivery(transaction, write.TenantID, *delivery, write.OccurredAt); err != nil {
		return nil, err
	}
	delivery.ClaimToken = ""
	delivery.LeaseUntil = nil
	delivery.NextAttemptAt = nil
	return representative, nil
}

func validSupplyChainOutboxPartEnsureWrite(write SupplyChainOutboxPartEnsureWrite) bool {
	if write.TenantID == 0 || write.DeliveryID == 0 || len(write.Parts) == 0 || len(write.Parts) > SupplyChainOutboxPartMaxCount {
		return false
	}
	for index, metadata := range write.Parts {
		if metadata.PartIndex != uint(index+1) || metadata.PartCount != uint(len(write.Parts)) ||
			strings.TrimSpace(metadata.IdempotencyKey) == "" || len(metadata.IdempotencyKey) > 160 ||
			strings.TrimSpace(metadata.ContentHash) == "" || len(metadata.ContentHash) > 64 ||
			metadata.RenderMode != "multipart" && metadata.RenderMode != "single" {
			return false
		}
	}
	return true
}

func validSupplyChainOutboxPartClaimWrite(write SupplyChainOutboxPartClaimWrite) bool {
	if write.TenantID == 0 || write.DeliveryID == 0 || write.PartIndex == 0 ||
		strings.TrimSpace(write.ClaimToken) == "" || len(write.ClaimToken) > 64 ||
		write.ExpectedAttempts < 0 || len(write.ExpectedLastAttemptKey) > 160 ||
		write.Now.IsZero() || write.LeaseUntil.IsZero() || !write.LeaseUntil.After(write.Now) {
		return false
	}
	return true
}

func validSupplyChainOutboxPartTransitionWrite(write SupplyChainOutboxPartTransitionWrite) bool {
	if write.TenantID == 0 || write.DeliveryID == 0 || write.PartIndex == 0 ||
		write.ExpectedAttempts < 0 || write.Attempts < 0 || write.OccurredAt.IsZero() ||
		len(write.LastAttemptKey) > 160 || len(write.FailureCode) > 64 ||
		!supplyChainOutboxStatusValid(write.ExpectedStatus) || !supplyChainOutboxStatusValid(write.NextStatus) ||
		!supplyChainOutboxOutcomeValid(write.Outcome) || strings.TrimSpace(write.AuditAction) == "" {
		return false
	}
	return true
}
