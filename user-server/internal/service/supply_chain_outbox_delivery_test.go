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

type fakeManualSupplyChainOutboxStore struct {
	*fakeSupplyChainOutboxStore
	manualWrite repository.SupplyChainOutboxManualResolutionWrite
	manualErr   error
}

func (store *fakeManualSupplyChainOutboxStore) ManuallyResolveUnknownSupplyChainDelivery(_ context.Context, write repository.SupplyChainOutboxManualResolutionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	store.manualWrite = write
	if store.manualErr != nil {
		return nil, nil, store.manualErr
	}
	store.delivery.Status = write.NextStatus
	resolved := store.delivery
	return &resolved, &model.SupplyChainOutboxDeliveryHistory{
		DeliveryID: write.DeliveryID, PreviousStatus: "unknown", NextStatus: write.NextStatus,
		Outcome: "manual-" + write.NextStatus, ActorUserID: write.ActorUserID,
		Reason: write.Reason, VerificationReference: write.VerificationReference, OccurredAt: write.OccurredAt,
	}, nil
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

func TestSupplyChainOutboxDeliveryService_ManuallyResolvesUnknownWithEvidence(t *testing.T) {
	store := &fakeManualSupplyChainOutboxStore{fakeSupplyChainOutboxStore: &fakeSupplyChainOutboxStore{
		delivery: model.SupplyChainOutboxDelivery{ID: 18, TenantID: 79, Status: "unknown", AttemptCount: 3, LastAttemptKey: "attempt-last"},
	}}
	service := NewSupplyChainOutboxDeliveryService(store)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.FixedZone("test", 3600))
	delivery, history, err := service.ManuallyResolveUnknown(supplyChainOutboxDeliveryServiceTestContext(), SupplyChainOutboxManualResolutionRequest{
		TenantID: 79, DeliveryID: 18, ActorUserID: 29, NextStatus: "delivered", Reason: " verified receipt ",
		VerificationReference: " receipt://test-18 ", Now: now,
	})
	if err != nil {
		t.Fatalf("manual resolution: %v", err)
	}
	if delivery.Status != "delivered" || delivery.AttemptCount != 3 || delivery.LastAttemptKey != "attempt-last" {
		t.Fatalf("manual resolution must not create a send attempt: %+v", delivery)
	}
	if store.manualWrite.ActorUserID != 29 || store.manualWrite.Reason != "verified receipt" ||
		store.manualWrite.VerificationReference != "receipt://test-18" || !store.manualWrite.OccurredAt.Equal(now.UTC()) {
		t.Fatalf("manual evidence was not normalized and delegated: %+v", store.manualWrite)
	}
	if history == nil || history.Outcome != "manual-delivered" || history.ActorUserID != 29 {
		t.Fatalf("manual history missing: %+v", history)
	}
}

func TestSupplyChainOutboxDeliveryService_ManualResolutionFailsClosedBeforeRepository(t *testing.T) {
	store := &fakeManualSupplyChainOutboxStore{fakeSupplyChainOutboxStore: &fakeSupplyChainOutboxStore{
		delivery: model.SupplyChainOutboxDelivery{ID: 19, TenantID: 79, Status: "unknown"},
	}}
	service := NewSupplyChainOutboxDeliveryService(store)
	valid := SupplyChainOutboxManualResolutionRequest{
		TenantID: 79, DeliveryID: 19, ActorUserID: 29, NextStatus: "delivered",
		Reason: "verified", VerificationReference: "receipt://19",
	}
	cases := []struct {
		name    string
		ctx     context.Context
		request SupplyChainOutboxManualResolutionRequest
	}{
		{name: "wrong tenant", ctx: tenant.WithTenantID(context.Background(), 80), request: valid},
		{name: "system scope", ctx: tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 79)), request: valid},
		{name: "invalid target", ctx: supplyChainOutboxDeliveryServiceTestContext(), request: func() SupplyChainOutboxManualResolutionRequest {
			value := valid
			value.NextStatus = "pending"
			return value
		}()},
		{name: "missing reason", ctx: supplyChainOutboxDeliveryServiceTestContext(), request: func() SupplyChainOutboxManualResolutionRequest { value := valid; value.Reason = " "; return value }()},
		{name: "missing verification", ctx: supplyChainOutboxDeliveryServiceTestContext(), request: func() SupplyChainOutboxManualResolutionRequest {
			value := valid
			value.VerificationReference = " "
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, _, err := service.ManuallyResolveUnknown(testCase.ctx, testCase.request)
			if !errors.Is(err, ErrSupplyChainManualResolutionUnavailable) && !errors.Is(err, ErrSupplyChainManualResolutionInvalid) {
				t.Fatalf("expected fail-closed validation, got %v", err)
			}
			if store.manualWrite.DeliveryID != 0 {
				t.Fatalf("invalid request reached repository: %+v", store.manualWrite)
			}
		})
	}
}
