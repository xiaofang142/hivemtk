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
	IdempotencyKey string
}

type SupplyChainEmployeeActionAuthorizationRequest struct {
	TenantID       uint
	NotificationID string
	ActorUserID    uint
	Action         string
	CustomerID     string
	EvidenceID     string
}

type SupplyChainEmployeeActionAuthorizer interface {
	AuthorizeSupplyChainEmployeeEvidence(context.Context, uint, uint, string) (bool, error)
}

type SupplyChainEmployeeActionContextAuthorizer interface {
	AuthorizeSupplyChainEmployeeAction(context.Context, SupplyChainEmployeeActionAuthorizationRequest) (bool, error)
}

type SupplyChainEmployeeActionCustomerResolver interface {
	ResolveSupplyChainEmployeeActionCustomer(context.Context, SupplyChainEmployeeActionAuthorizationRequest) (string, error)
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
	request.CustomerID = strings.TrimSpace(request.CustomerID)
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	observation := SupplyChainEmployeeObservationAction(request.Action)
	if request.NotificationID == "" || request.ActorUserID == 0 ||
		(!observation && request.CustomerID == "") ||
		!supplyChainEmployeeActionAllowed(request.Action) ||
		len(request.Reason) > 500 || len(request.BeforeState) > 24 || len(request.AfterState) > 24 ||
		len(request.IdempotencyKey) > 128 {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "delivered" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "dismissed" && request.Reason == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if observation && request.BeforeState != request.AfterState {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	if request.Action == "evidence_accessed" && request.EvidenceID == "" {
		return nil, ErrSupplyChainEmployeeActionInvalid
	}
	authorizationRequest := SupplyChainEmployeeActionAuthorizationRequest{
		TenantID: request.TenantID, NotificationID: request.NotificationID, ActorUserID: request.ActorUserID,
		Action: request.Action, CustomerID: request.CustomerID, EvidenceID: request.EvidenceID,
	}
	contextAuthorized := false
	if contextAuthorizer, ok := service.authorizer.(SupplyChainEmployeeActionContextAuthorizer); ok {
		allowed, err := contextAuthorizer.AuthorizeSupplyChainEmployeeAction(ctx, authorizationRequest)
		if err != nil || !allowed {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		contextAuthorized = true
	}
	if request.Action == "evidence_accessed" {
		if service.authorizer == nil {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
		allowed, err := service.authorizer.AuthorizeSupplyChainEmployeeEvidence(ctx, request.TenantID, request.ActorUserID, request.EvidenceID)
		if err != nil || !allowed {
			return nil, ErrSupplyChainEmployeeActionUnavailable
		}
	} else if !contextAuthorized {
		return nil, ErrSupplyChainEmployeeActionUnavailable
	}
	if observation && request.CustomerID == "" {
		if resolver, ok := service.authorizer.(SupplyChainEmployeeActionCustomerResolver); ok {
			derivedCustomer, err := resolver.ResolveSupplyChainEmployeeActionCustomer(ctx, authorizationRequest)
			if err != nil || strings.TrimSpace(derivedCustomer) == "" {
				return nil, ErrSupplyChainEmployeeActionUnavailable
			}
			request.CustomerID = strings.TrimSpace(derivedCustomer)
		}
	}
	write := repository.SupplyChainEmployeeEventWrite{
		ActorUserID: request.ActorUserID, Action: request.Action, CustomerID: request.CustomerID,
		EvidenceID: request.EvidenceID, Reason: request.Reason, IdempotencyKey: request.IdempotencyKey,
	}
	return service.repository.RecordEmployeeAction(ctx, request.TenantID, request.NotificationID, write)
}

func SupplyChainEmployeeObservationAction(action string) bool {
	switch action {
	case "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}

func supplyChainEmployeeActionAllowed(action string) bool {
	switch action {
	case "accepted", "rejected", "interested", "dismissed", "claimed", "assigned", "qualified", "contacted", "resolved", "reopened", "read", "opened", "source_clicked", "evidence_accessed":
		return true
	default:
		return false
	}
}
