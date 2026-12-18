package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainEmployeeActionUnavailable = repository.ErrSupplyChainEmployeeActionUnavailable
	ErrSupplyChainEmployeeActionInvalid     = repository.ErrSupplyChainEmployeeActionInvalid
)

type SupplyChainEmployeeActionRequest struct {
	TenantID       uint
	NotificationID string
	ActorUserID    uint
	Action         string
	CustomerID     string
	EvidenceID     string
	BeforeState    string
	AfterState     string
	Reason         string
}

type SupplyChainEmployeeActionAuthorizer interface {
	AuthorizeSupplyChainEmployeeEvidence(context.Context, uint, uint, string) (bool, error)
}

type SupplyChainEmployeeActionService interface {
	RecordSupplyChainEmployeeAction(context.Context, SupplyChainEmployeeActionRequest) (*model.SupplyChainEmployeeAction, error)
}

type supplyChainEmployeeActionService struct {
	repository repository.SupplyChainEmployeeActionRepository
	authorizer SupplyChainEmployeeActionAuthorizer
}

func NewSupplyChainEmployeeActionService(actionRepository repository.SupplyChainEmployeeActionRepository, authorizer SupplyChainEmployeeActionAuthorizer) SupplyChainEmployeeActionService {
	return &supplyChainEmployeeActionService{repository: actionRepository, authorizer: authorizer}
}

func (service *supplyChainEmployeeActionService) RecordSupplyChainEmployeeAction(ctx context.Context, request SupplyChainEmployeeActionRequest) (*model.SupplyChainEmployeeAction, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if service == nil || service.repository == nil || ctx == nil || tenant.IsSystemScope(ctx) || !ok || contextTenantID == 0 || contextTenantID != request.TenantID || request.TenantID == 0 {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	request.NotificationID = strings.TrimSpace(request.NotificationID)
	request.Action = strings.TrimSpace(request.Action)
	request.Reason = strings.TrimSpace(request.Reason)
	request.BeforeState = strings.TrimSpace(request.BeforeState)
	request.AfterState = strings.TrimSpace(request.AfterState)
	request.EvidenceID = strings.TrimSpace(request.EvidenceID)
	if request.NotificationID == "" || request.ActorUserID == 0 || request.CustomerID == "" || !supplyChainEmployeeActionAllowed(request.Action) ||
		len(request.Reason) > 500 || len(request.BeforeState) > 24 || len(request.AfterState) > 24 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "dismissed" && request.Reason == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if supplyChainEmployeeObservationAction(request.Action) && request.BeforeState != request.AfterState {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "evidence_accessed" && request.EvidenceID == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "evidence_accessed" {
		if service.authorizer == nil {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		allowed, err := service.authorizer.AuthorizeSupplyChainEmployeeEvidence(ctx, request.TenantID, request.ActorUserID, request.EvidenceID)
		if err != nil || !allowed {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
	}
	return service.repository.RecordEmployeeAction(ctx, request.TenantID, request.NotificationID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: request.ActorUserID, Action: request.Action, CustomerID: strings.TrimSpace(request.CustomerID),
		EvidenceID: strings.TrimSpace(request.EvidenceID), BeforeState: strings.TrimSpace(request.BeforeState),
		AfterState: strings.TrimSpace(request.AfterState), Reason: request.Reason,
	})
}

func supplyChainEmployeeObservationAction(action string) bool {
	switch action {
	case "delivered", "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}

func supplyChainEmployeeActionAllowed(action string) bool {
	switch action {
	case "accepted", "rejected", "interested", "dismissed", "claimed", "assigned", "qualified", "contacted", "resolved", "reopened", "delivered", "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}
