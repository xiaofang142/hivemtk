package service

import (
	"context"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type SupplyChainOutboxDeliveryService struct {
	store repository.SupplyChainOutboxDeliveryRepository
}

func NewSupplyChainOutboxDeliveryService(store repository.SupplyChainOutboxDeliveryRepository) *SupplyChainOutboxDeliveryService {
	return &SupplyChainOutboxDeliveryService{store: store}
}

type SupplyChainOutboxOutcomeRequest struct {
	TenantID    uint
	DeliveryID  uint64
	Outcome     SupplyChainDeliveryOutcome
	AttemptKey  string
	Now         time.Time
	MaxAttempts int
	Backoff     SupplyChainDeliveryBackoff
	ActorUserID uint
	Reason      string
}

func (service *SupplyChainOutboxDeliveryService) RecordOutcome(ctx context.Context, request SupplyChainOutboxOutcomeRequest) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	if service == nil || service.store == nil || ctx == nil || tenant.IsSystemScope(ctx) || request.TenantID == 0 {
		return nil, nil, repository.ErrSupplyChainOutboxUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != request.TenantID || request.DeliveryID == 0 {
		return nil, nil, repository.ErrSupplyChainOutboxUnavailable
	}
	current, err := service.store.GetSupplyChainOutboxDelivery(ctx, request.TenantID, request.DeliveryID)
	if err != nil {
		return nil, nil, err
	}
	state := SupplyChainDeliveryState(current.Status)
	if !supplyChainDeliveryStateKnown(state) {
		return nil, nil, ErrInvalidSupplyChainDeliveryTransition
	}
	now := request.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	transition, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current: SupplyChainDeliveryRecord{
			State:          state,
			Attempts:       int(current.AttemptCount),
			LastAttemptKey: current.LastAttemptKey,
			FailureCode:    current.FailureCode,
		},
		Now:         now,
		Outcome:     request.Outcome,
		AttemptKey:  strings.TrimSpace(request.AttemptKey),
		MaxAttempts: request.MaxAttempts,
		Backoff:     request.Backoff,
	})
	if err != nil {
		return nil, nil, err
	}
	write := repository.SupplyChainOutboxTransitionWrite{
		TenantID:               request.TenantID,
		DeliveryID:             request.DeliveryID,
		ExpectedStatus:         current.Status,
		ExpectedAttempts:       int(current.AttemptCount),
		ExpectedLastAttemptKey: current.LastAttemptKey,
		NextStatus:             string(transition.NextState),
		Attempts:               transition.Attempts,
		LastAttemptKey:         transition.LastAttemptKey,
		FailureCode:            transition.FailureCode,
		Outcome:                string(request.Outcome),
		AuditAction:            transition.AuditAction,
		Reason:                 request.Reason,
		ActorUserID:            request.ActorUserID,
		OccurredAt:             now,
	}
	if !transition.NextAttemptAt.IsZero() {
		nextAttemptAt := transition.NextAttemptAt.UTC()
		write.NextAttemptAt = &nextAttemptAt
	}
	if transition.Attempts > int(current.AttemptCount) {
		write.LastAttemptAt = &now
	} else {
		write.LastAttemptAt = current.LastAttemptAt
	}
	return service.store.ApplySupplyChainDeliveryTransition(ctx, write)
}
