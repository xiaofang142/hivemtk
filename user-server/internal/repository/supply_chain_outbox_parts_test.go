package repository_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func supplyChainOutboxPartMetadata(delivery model.SupplyChainOutboxDelivery, count uint) []repository.SupplyChainOutboxPartMetadata {
	parts := make([]repository.SupplyChainOutboxPartMetadata, 0, count)
	for index := uint(1); index <= count; index++ {
		parts = append(parts, repository.SupplyChainOutboxPartMetadata{
			PartIndex: index, PartCount: count,
			IdempotencyKey:    repository.SupplyChainOutboxPartIdempotencyKey(delivery.IdempotencyKey, index),
			ContentHash:       repository.SupplyChainOutboxPartContentHash("标题", fmt.Sprintf("第 %d 页正文", index)),
			ContentRuneLength: 10, ContentByteLength: 20, TemplateVersion: 1, RenderMode: "multipart",
		})
	}
	return parts
}

func TestSupplyChainOutboxDeliveryPartsRepository_ClaimFenceOrderingAndManualResolution(t *testing.T) {
	delivery, notificationID, baseCtx, database := newSupplyChainOutboxDeliveryFixture(t, 91)
	ctx := tenant.WithTenantID(baseCtx, 91)
	dispatchRepository := repository.NewSupplyChainOutboxDispatchRepositoryWithDB(database)
	partStore, ok := any(dispatchRepository).(repository.SupplyChainOutboxPartStore)
	if !ok {
		t.Fatal("dispatch repository must implement part store")
	}
	metadata := supplyChainOutboxPartMetadata(*delivery, 3)
	for attempt := 0; attempt < 2; attempt++ {
		parts, err := partStore.EnsureSupplyChainOutboxDeliveryParts(ctx, repository.SupplyChainOutboxPartEnsureWrite{
			TenantID: 91, DeliveryID: delivery.ID, Parts: metadata,
		})
		if err != nil || len(parts) != 3 {
			t.Fatalf("ensure parts attempt %d: parts=%+v err=%v", attempt+1, parts, err)
		}
	}
	parts, err := partStore.ListSupplyChainOutboxDeliveryParts(ctx, 91, delivery.ID)
	if err != nil || len(parts) != 3 || parts[0].PartIndex != 1 || parts[2].PartIndex != 3 {
		t.Fatalf("list parts: %+v err=%v", parts, err)
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	claimed, err := partStore.ClaimSupplyChainOutboxDeliveryPart(ctx, repository.SupplyChainOutboxPartClaimWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 1, ClaimToken: "claim-part-1",
		ExpectedAttempts: 0, ExpectedLastAttemptKey: "", Now: now, LeaseUntil: now.Add(time.Minute),
	})
	if err != nil || !claimed {
		t.Fatalf("claim part 1: claimed=%t err=%v", claimed, err)
	}
	claimedAgain, err := partStore.ClaimSupplyChainOutboxDeliveryPart(ctx, repository.SupplyChainOutboxPartClaimWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 1, ClaimToken: "claim-part-1-other",
		ExpectedAttempts: 0, ExpectedLastAttemptKey: "", Now: now, LeaseUntil: now.Add(time.Minute),
	})
	if err != nil || claimedAgain {
		t.Fatalf("second claim must fail closed: claimed=%t err=%v", claimedAgain, err)
	}
	_, _, err = partStore.ApplySupplyChainOutboxDeliveryPartTransition(ctx, repository.SupplyChainOutboxPartTransitionWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 1,
		ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "", ExpectedClaimToken: "stale-token",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-part-1", Outcome: "accepted",
		AuditAction: "delivery_sent", OccurredAt: now,
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxConflict) {
		t.Fatalf("claim token fence must conflict, got %v", err)
	}
	sentPart, sentHistory, err := partStore.ApplySupplyChainOutboxDeliveryPartTransition(ctx, repository.SupplyChainOutboxPartTransitionWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 1,
		ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "", ExpectedClaimToken: "claim-part-1",
		NextStatus: "sent", Attempts: 1, LastAttemptKey: "attempt-part-1", Outcome: "accepted",
		AuditAction: "delivery_sent", LastAttemptAt: &now, OccurredAt: now,
	})
	if err != nil || sentPart.Status != "sent" || sentPart.AttemptCount != 1 || sentPart.ClaimToken != "" ||
		sentHistory.PartIndex != 1 || sentHistory.NextStatus != "sent" {
		t.Fatalf("apply part 1 sent: part=%+v history=%+v err=%v", sentPart, sentHistory, err)
	}
	var parent model.SupplyChainOutboxDelivery
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 91, delivery.ID).First(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if parent.Status != "pending" {
		t.Fatalf("parent with pending later parts must remain pending, got %q", parent.Status)
	}
	claimedPart2, err := partStore.ClaimSupplyChainOutboxDeliveryPart(ctx, repository.SupplyChainOutboxPartClaimWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 2, ClaimToken: "claim-part-2",
		ExpectedAttempts: 0, ExpectedLastAttemptKey: "", Now: now, LeaseUntil: now.Add(time.Minute),
	})
	if err != nil || !claimedPart2 {
		t.Fatalf("claim part 2: claimed=%t err=%v", claimedPart2, err)
	}
	unknownPart, _, err := partStore.ApplySupplyChainOutboxDeliveryPartTransition(ctx, repository.SupplyChainOutboxPartTransitionWrite{
		TenantID: 91, DeliveryID: delivery.ID, PartIndex: 2,
		ExpectedStatus: "pending", ExpectedAttempts: 0, ExpectedLastAttemptKey: "", ExpectedClaimToken: "claim-part-2",
		NextStatus: "unknown", Attempts: 1, LastAttemptKey: "attempt-part-2", FailureCode: "delivery_outcome_timeout",
		Outcome: "timeout", AuditAction: "delivery_manual_reconciliation_required", LastAttemptAt: &now, OccurredAt: now,
	})
	if err != nil || unknownPart.Status != "unknown" || unknownPart.FailureCode != "delivery_outcome_timeout" {
		t.Fatalf("apply part 2 unknown: part=%+v err=%v", unknownPart, err)
	}
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 91, delivery.ID).First(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if parent.Status != "pending" {
		t.Fatalf("pending later part must keep parent pending under pending priority, got %q", parent.Status)
	}
	if err := database.WithContext(ctx).AutoMigrate(&model.SystemUser{}); err != nil {
		t.Fatal(err)
	}
	adminID := uint(time.Now().UnixNano()%1000000000) + 500
	if err := database.WithContext(ctx).Create(&model.SystemUser{
		ID: adminID, TenantID: 91, Username: fmt.Sprintf("parts-admin-%d", adminID), Password: "synthetic",
		Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	resolved, manualHistory, err := repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(database).ManuallyResolveUnknownSupplyChainDelivery(ctx, repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: 91, DeliveryID: delivery.ID, ActorUserID: adminID, NextStatus: "failed",
		Reason: "provider confirmed part failed", VerificationReference: "receipt://parts-91-failed", OccurredAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("manual resolution of unknown part: %v", err)
	}
	if resolved.Status != "failed" || manualHistory.PartIndex != 2 || manualHistory.Outcome != "manual-failed" {
		t.Fatalf("manual failure must fail unknown and later pending parts: delivery=%+v history=%+v", resolved, manualHistory)
	}
	var finalParts []model.SupplyChainOutboxDeliveryPart
	if err := database.WithContext(ctx).Where("tenant_id = ? AND delivery_id = ?", 91, delivery.ID).Order("part_index ASC").Find(&finalParts).Error; err != nil {
		t.Fatal(err)
	}
	if finalParts[0].Status != "sent" || finalParts[1].Status != "failed" || finalParts[2].Status != "failed" ||
		finalParts[1].FailureCode != "delivery_manually_confirmed_failed" || finalParts[2].FailureCode != "delivery_manually_confirmed_failed" {
		t.Fatalf("unexpected final parts after manual failure: %+v", finalParts)
	}
	var event model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 91, notificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "failed" {
		t.Fatalf("event must aggregate failed after manual failure, got %q", event.Status)
	}
	var historyCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainOutboxDeliveryHistory{}).
		Where("tenant_id = ? AND delivery_id = ?", 91, delivery.ID).Count(&historyCount).Error; err != nil {
		t.Fatal(err)
	}
	if historyCount < 4 {
		t.Fatalf("expected part and manual histories, got %d", historyCount)
	}
}
