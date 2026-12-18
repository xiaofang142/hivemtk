package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type fakeSupplyChainOutboxStore struct {
	delivery  model.SupplyChainOutboxDelivery
	lastWrite repository.SupplyChainOutboxTransitionWrite
}

func (store *fakeSupplyChainOutboxStore) GetSupplyChainOutboxDelivery(_ context.Context, tenantID uint, deliveryID uint64) (*model.SupplyChainOutboxDelivery, error) {
	if store.delivery.TenantID != tenantID || store.delivery.ID != deliveryID {
		return nil, repository.ErrSupplyChainOutboxNotFound
	}
	copy := store.delivery
	return &copy, nil
}

func (store *fakeSupplyChainOutboxStore) ApplySupplyChainDeliveryTransition(_ context.Context, write repository.SupplyChainOutboxTransitionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	store.lastWrite = write
	store.delivery.Status = write.NextStatus
	store.delivery.AttemptCount = uint(write.Attempts)
	store.delivery.LastAttemptKey = write.LastAttemptKey
	store.delivery.FailureCode = write.FailureCode
	store.delivery.NextAttemptAt = write.NextAttemptAt
	store.delivery.LastAttemptAt = write.LastAttemptAt
	copy := store.delivery
	return &copy, &model.SupplyChainOutboxDeliveryHistory{
		DeliveryID: write.DeliveryID, PreviousStatus: write.ExpectedStatus, NextStatus: write.NextStatus, Outcome: write.Outcome,
		AuditAction: write.AuditAction, Reason: write.Reason, ActorUserID: write.ActorUserID, OccurredAt: write.OccurredAt,
	}, nil
}

func supplyChainOutboxDeliveryServiceTestContext() context.Context {
	return tenant.WithTenantID(context.Background(), 79)
}

func TestSupplyChainOutboxDeliveryService_UnknownIsTerminalAndDoesNotReplay(t *testing.T) {
	store := &fakeSupplyChainOutboxStore{delivery: model.SupplyChainOutboxDelivery{ID: 11, TenantID: 79, Status: "pending", IdempotencyKey: "outbox-key"}}
	service := NewSupplyChainOutboxDeliveryService(store)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Second, Multiplier: 2, MaxDelay: time.Minute}
	updated, history, err := service.RecordOutcome(supplyChainOutboxDeliveryServiceTestContext(), SupplyChainOutboxOutcomeRequest{
		TenantID: 79, DeliveryID: 11, Outcome: SupplyChainDeliveryOutcomeTimeout, AttemptKey: "attempt-1",
		Now: now, MaxAttempts: 3, Backoff: backoff, ActorUserID: 29,
	})
	if err != nil {
		t.Fatalf("timeout transition: %v", err)
	}
	if updated.Status != "unknown" || updated.AttemptCount != 1 || updated.LastAttemptKey != "attempt-1" || updated.FailureCode != SupplyChainDeliveryFailureTimeout ||
		history.AuditAction != SupplyChainDeliveryAuditManualReconciliation {
		t.Fatalf("timeout must become terminal unknown: %+v %+v", updated, history)
	}
	replayed, history, err := service.RecordOutcome(supplyChainOutboxDeliveryServiceTestContext(), SupplyChainOutboxOutcomeRequest{
		TenantID: 79, DeliveryID: 11, Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-2",
		Now: now.Add(time.Minute), MaxAttempts: 3, Backoff: backoff, ActorUserID: 29,
	})
	if err != nil {
		t.Fatalf("unknown replay evaluation: %v", err)
	}
	if replayed.Status != "unknown" || replayed.AttemptCount != 1 || replayed.LastAttemptKey != "attempt-1" ||
		store.lastWrite.Attempts != 1 || store.lastWrite.NextStatus != "unknown" ||
		history.AuditAction != SupplyChainDeliveryAuditManualReconciliation {
		t.Fatalf("unknown delivery must not replay: %+v write=%+v history=%+v", replayed, store.lastWrite, history)
	}
}

func TestSupplyChainOutboxDeliveryService_DeliversAndRejectsUnavailableTenant(t *testing.T) {
	store := &fakeSupplyChainOutboxStore{delivery: model.SupplyChainOutboxDelivery{ID: 12, TenantID: 79, Status: "pending", IdempotencyKey: "outbox-key"}}
	service := NewSupplyChainOutboxDeliveryService(store)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	backoff := SupplyChainDeliveryBackoff{BaseDelay: time.Second, Multiplier: 2, MaxDelay: time.Minute}
	sent, _, err := service.RecordOutcome(supplyChainOutboxDeliveryServiceTestContext(), SupplyChainOutboxOutcomeRequest{
		TenantID: 79, DeliveryID: 12, Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-1",
		Now: now, MaxAttempts: 3, Backoff: backoff,
	})
	if err != nil || sent.Status != "sent" || sent.AttemptCount != 1 || sent.NextAttemptAt != nil {
		t.Fatalf("pending accepted should become sent: %+v err=%v", sent, err)
	}
	delivered, history, err := service.RecordOutcome(supplyChainOutboxDeliveryServiceTestContext(), SupplyChainOutboxOutcomeRequest{
		TenantID: 79, DeliveryID: 12, Outcome: SupplyChainDeliveryOutcomeConfirmed, AttemptKey: "attempt-2",
		Now: now.Add(time.Second), MaxAttempts: 3, Backoff: backoff,
	})
	if err != nil || delivered.Status != "delivered" || delivered.AttemptCount != 1 || history.AuditAction != SupplyChainDeliveryAuditConfirmed {
		t.Fatalf("confirmed should become delivered: %+v history=%+v err=%v", delivered, history, err)
	}
	_, _, err = service.RecordOutcome(tenant.WithTenantID(context.Background(), 80), SupplyChainOutboxOutcomeRequest{
		TenantID: 80, DeliveryID: 12, Outcome: SupplyChainDeliveryOutcomeAccepted, AttemptKey: "attempt-2",
		Now: now, MaxAttempts: 3, Backoff: backoff,
	})
	if !errors.Is(err, repository.ErrSupplyChainOutboxNotFound) && !errors.Is(err, repository.ErrSupplyChainOutboxUnavailable) {
		t.Fatalf("cross-tenant must fail closed, got %v", err)
	}
}
