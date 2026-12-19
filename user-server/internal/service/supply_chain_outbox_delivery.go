package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainManualResolutionUnavailable = errors.New("supply-chain manual resolution unavailable")
	ErrSupplyChainManualResolutionInvalid     = errors.New("supply-chain manual resolution invalid")
	ErrSupplyChainManualResolutionForbidden   = errors.New("supply-chain manual resolution forbidden")
	ErrSupplyChainManualResolutionNotFound    = errors.New("supply-chain manual resolution not found")
	ErrSupplyChainManualResolutionConflict    = errors.New("supply-chain manual resolution conflict")
)

type SupplyChainOutboxDeliveryService struct {
	store          repository.SupplyChainOutboxDeliveryRepository
	manualResolves repository.SupplyChainOutboxManualResolutionRepository
}

func NewSupplyChainOutboxDeliveryService(store repository.SupplyChainOutboxDeliveryRepository) *SupplyChainOutboxDeliveryService {
	service := &SupplyChainOutboxDeliveryService{store: store}
	if manualResolves, ok := store.(repository.SupplyChainOutboxManualResolutionRepository); ok {
		service.manualResolves = manualResolves
	}
	return service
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

type SupplyChainOutboxManualResolutionRequest struct {
	TenantID              uint
	DeliveryID            uint64
	ActorUserID           uint
	NextStatus            string
	Reason                string
	VerificationReference string
	Now                   time.Time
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

func (service *SupplyChainOutboxDeliveryService) ManuallyResolveUnknown(ctx context.Context, request SupplyChainOutboxManualResolutionRequest) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	if service == nil || service.store == nil || service.manualResolves == nil || ctx == nil || tenant.IsSystemScope(ctx) || request.TenantID == 0 {
		return nil, nil, ErrSupplyChainManualResolutionUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != request.TenantID || request.DeliveryID == 0 || request.ActorUserID == 0 {
		return nil, nil, ErrSupplyChainManualResolutionUnavailable
	}
	request.Reason = strings.TrimSpace(request.Reason)
	request.VerificationReference = strings.TrimSpace(request.VerificationReference)
	if request.NextStatus != "delivered" && request.NextStatus != "failed" || request.Reason == "" ||
		request.VerificationReference == "" || len(request.VerificationReference) > 512 {
		return nil, nil, ErrSupplyChainManualResolutionInvalid
	}
	now := request.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	delivery, history, err := service.manualResolves.ManuallyResolveUnknownSupplyChainDelivery(ctx, repository.SupplyChainOutboxManualResolutionWrite{
		TenantID: request.TenantID, DeliveryID: request.DeliveryID, ActorUserID: request.ActorUserID,
		NextStatus: request.NextStatus, Reason: request.Reason, VerificationReference: request.VerificationReference, OccurredAt: now,
	})
	if err == nil {
		return delivery, history, nil
	}
	switch {
	case errors.Is(err, repository.ErrSupplyChainOutboxInvalid):
		return nil, nil, errors.Join(ErrSupplyChainManualResolutionInvalid, err)
	case errors.Is(err, repository.ErrSupplyChainScopeAdminForbidden):
		return nil, nil, errors.Join(ErrSupplyChainManualResolutionForbidden, err)
	case errors.Is(err, repository.ErrSupplyChainOutboxNotFound):
		return nil, nil, errors.Join(ErrSupplyChainManualResolutionNotFound, err)
	case errors.Is(err, repository.ErrSupplyChainOutboxConflict):
		return nil, nil, errors.Join(ErrSupplyChainManualResolutionConflict, err)
	case errors.Is(err, repository.ErrSupplyChainOutboxUnavailable):
		return nil, nil, errors.Join(ErrSupplyChainManualResolutionUnavailable, err)
	default:
		return nil, nil, err
	}
}
