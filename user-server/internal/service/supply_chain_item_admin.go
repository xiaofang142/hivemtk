package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainItemAdminUnauthorized = errors.New("supply-chain item admin unauthorized")
	ErrSupplyChainItemAdminForbidden    = errors.New("supply-chain item admin forbidden")
	ErrSupplyChainItemAdminInvalid      = errors.New("supply-chain item admin invalid")
	ErrSupplyChainItemAdminNotFound     = errors.New("supply-chain item admin not found")
	ErrSupplyChainItemAdminConflict     = errors.New("supply-chain item admin conflict")
	ErrSupplyChainItemAdminUnavailable  = errors.New("supply-chain item admin unavailable")
)

type SupplyChainManualEvidenceRequest struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

type SupplyChainManualItemRequest struct {
	TenantID           uint                               `json:"tenant_id"`
	ExpectedVersion    uint                               `json:"expected_version"`
	Role               string                             `json:"role"`
	CustomerID         string                             `json:"customer_id"`
	SourceAccountID    string                             `json:"source_account_id"`
	Status             string                             `json:"status"`
	ValidFrom          *time.Time                         `json:"valid_from,omitempty"`
	ValidUntil         *time.Time                         `json:"valid_until,omitempty"`
	Title              string                             `json:"title"`
	ProductServiceType string                             `json:"product_service_type"`
	Description        string                             `json:"description"`
	Specifications     map[string]string                  `json:"specifications"`
	QuantityDelivery   map[string]string                  `json:"quantity_delivery"`
	LocationRemote     map[string]string                  `json:"location_remote"`
	Price              string                             `json:"price"`
	TimeWindow         string                             `json:"time_window"`
	Constraints        map[string]string                  `json:"constraints"`
	StatusReason       string                             `json:"status_reason"`
	Evidence           []SupplyChainManualEvidenceRequest `json:"evidence"`
}

type SupplyChainItemStatusRequest struct {
	TenantID        uint   `json:"tenant_id"`
	ExpectedVersion uint   `json:"expected_version"`
	Status          string `json:"status"`
	Reason          string `json:"reason"`
}

type SupplyChainManualItemAuthorization struct {
	TenantID        uint
	ActorUserID     uint
	ItemID          string
	CustomerID      string
	SourceAccountID string
}

type SupplyChainManualItemAuthorizer interface {
	AuthorizeSupplyChainManualItem(context.Context, SupplyChainManualItemAuthorization) (bool, error)
}

type SupplyChainItemAdminService interface {
	CreateManualItem(context.Context, uint, SupplyChainManualItemRequest) (*model.SupplyChainItem, error)
	AppendManualItemRevision(context.Context, uint, string, SupplyChainManualItemRequest) (*model.SupplyChainItem, error)
	TransitionItemStatus(context.Context, uint, string, SupplyChainItemStatusRequest) (*model.SupplyChainItem, error)
}

type SupplyChainMatchRecomputeQueue interface {
	QueueSupplyChainMatchRecompute(context.Context, uint, []string) error
}

type supplyChainItemAdminService struct {
	repository     repository.SupplyChainItemRepository
	authorizer     SupplyChainManualItemAuthorizer
	recomputeQueue SupplyChainMatchRecomputeQueue
	now            func() time.Time
}

func NewSupplyChainItemAdminService(itemRepository repository.SupplyChainItemRepository, authorizer SupplyChainManualItemAuthorizer, queues ...SupplyChainMatchRecomputeQueue) SupplyChainItemAdminService {
	service := &supplyChainItemAdminService{repository: itemRepository, authorizer: authorizer, now: time.Now}
	for _, queue := range queues {
		if queue != nil {
			service.recomputeQueue = queue
			break
		}
	}
	return service
}

func (service *supplyChainItemAdminService) queueMatchRecompute(ctx context.Context, tenantID uint, itemID string) {
	if service == nil || service.recomputeQueue == nil {
		return
	}
	if err := service.recomputeQueue.QueueSupplyChainMatchRecompute(ctx, tenantID, []string{itemID}); err != nil {
		logger.Warnf("supply-chain match recompute queue failed after item write (tenant=%d item=%s): %v", tenantID, itemID, err)
	}
}

func (service *supplyChainItemAdminService) CreateManualItem(ctx context.Context, actorUserID uint, request SupplyChainManualItemRequest) (*model.SupplyChainItem, error) {
	tenantID, err := requireSupplyChainItemAdminContext(ctx, actorUserID, request.TenantID)
	if err != nil {
		return nil, err
	}
	if service == nil || service.repository == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	write, err := supplyChainManualItemWrite(actorUserID, request, service.currentTime())
	if err != nil {
		return nil, err
	}
	if err := service.authorizeSupplyChainManualItem(ctx, SupplyChainManualItemAuthorization{
		TenantID: tenantID, ActorUserID: actorUserID,
		CustomerID: write.CustomerID, SourceAccountID: write.SourceAccountID,
	}); err != nil {
		return nil, err
	}
	item, err := service.repository.CreateManualSupplyChainItem(ctx, tenantID, write)
	if err != nil {
		return nil, mapSupplyChainItemAdminRepositoryError(err)
	}
	if item == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	service.queueMatchRecompute(ctx, tenantID, item.ID)
	return item, nil
}

func (service *supplyChainItemAdminService) AppendManualItemRevision(ctx context.Context, actorUserID uint, itemID string, request SupplyChainManualItemRequest) (*model.SupplyChainItem, error) {
	tenantID, err := requireSupplyChainItemAdminContext(ctx, actorUserID, request.TenantID)
	if err != nil {
		return nil, err
	}
	if service == nil || service.repository == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	itemID = strings.TrimSpace(itemID)
	write, err := supplyChainManualItemWrite(actorUserID, request, service.currentTime())
	if err != nil {
		return nil, err
	}
	if itemID == "" {
		return nil, ErrSupplyChainItemAdminInvalid
	}
	if request.ExpectedVersion == 0 {
		return nil, ErrSupplyChainItemAdminInvalid
	}
	if err := service.authorizeSupplyChainManualItem(ctx, SupplyChainManualItemAuthorization{
		TenantID: tenantID, ActorUserID: actorUserID, ItemID: itemID,
		CustomerID: write.CustomerID, SourceAccountID: write.SourceAccountID,
	}); err != nil {
		return nil, err
	}
	item, err := service.repository.AppendManualSupplyChainRevision(ctx, tenantID, itemID, write)
	if err != nil {
		return nil, mapSupplyChainItemAdminRepositoryError(err)
	}
	if item == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	service.queueMatchRecompute(ctx, tenantID, item.ID)
	return item, nil
}

func (service *supplyChainItemAdminService) TransitionItemStatus(ctx context.Context, actorUserID uint, itemID string, request SupplyChainItemStatusRequest) (*model.SupplyChainItem, error) {
	tenantID, err := requireSupplyChainItemAdminContext(ctx, actorUserID, request.TenantID)
	if err != nil {
		return nil, err
	}
	if service == nil || service.repository == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	itemID = strings.TrimSpace(itemID)
	status := strings.TrimSpace(request.Status)
	reason := strings.TrimSpace(request.Reason)
	if itemID == "" || !supplyChainItemAdminStatusAllowed(status) || reason == "" || len(reason) > 160 {
		return nil, ErrSupplyChainItemAdminInvalid
	}
	if request.ExpectedVersion == 0 {
		return nil, ErrSupplyChainItemAdminInvalid
	}
	if err := service.authorizeSupplyChainManualItem(ctx, SupplyChainManualItemAuthorization{
		TenantID: tenantID, ActorUserID: actorUserID, ItemID: itemID,
	}); err != nil {
		return nil, err
	}
	var item *model.SupplyChainItem
	if versioned, ok := service.repository.(interface {
		TransitionSupplyChainItemStatusWithVersion(context.Context, uint, string, uint, string, string, string) (*model.SupplyChainItem, error)
	}); ok {
		item, err = versioned.TransitionSupplyChainItemStatusWithVersion(
			ctx, tenantID, itemID, request.ExpectedVersion, status, reason, strconv.FormatUint(uint64(actorUserID), 10),
		)
	} else {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	if err != nil {
		return nil, mapSupplyChainItemAdminRepositoryError(err)
	}
	if item == nil {
		return nil, ErrSupplyChainItemAdminUnavailable
	}
	service.queueMatchRecompute(ctx, tenantID, item.ID)
	return item, nil
}

func (service *supplyChainItemAdminService) currentTime() time.Time {
	if service.now != nil {
		return service.now()
	}
	return time.Now()
}

func (service *supplyChainItemAdminService) authorizeSupplyChainManualItem(ctx context.Context, authorization SupplyChainManualItemAuthorization) error {
	if service == nil || service.authorizer == nil {
		return ErrSupplyChainItemAdminForbidden
	}
	allowed, err := service.authorizer.AuthorizeSupplyChainManualItem(ctx, authorization)
	if errors.Is(err, ErrSupplyChainItemAdminInvalid) {
		return ErrSupplyChainItemAdminInvalid
	}
	if err != nil || !allowed {
		return ErrSupplyChainItemAdminForbidden
	}
	return nil
}

func requireSupplyChainItemAdminContext(ctx context.Context, actorUserID uint, requestedTenantID uint) (uint, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return 0, ErrSupplyChainItemAdminUnauthorized
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || actorUserID == 0 {
		return 0, ErrSupplyChainItemAdminUnauthorized
	}
	if requestedTenantID != 0 && requestedTenantID != contextTenantID {
		return 0, ErrSupplyChainItemAdminForbidden
	}
	return contextTenantID, nil
}

func supplyChainManualItemWrite(actorUserID uint, request SupplyChainManualItemRequest, occurredAt time.Time) (repository.SupplyChainManualItemWrite, error) {
	write := repository.SupplyChainManualItemWrite{
		ExpectedVersion:    request.ExpectedVersion,
		Role:               strings.TrimSpace(request.Role),
		CustomerID:         strings.TrimSpace(request.CustomerID),
		SourceAccountID:    strings.TrimSpace(request.SourceAccountID),
		Status:             strings.TrimSpace(request.Status),
		ValidFrom:          request.ValidFrom,
		ValidUntil:         request.ValidUntil,
		Title:              strings.TrimSpace(request.Title),
		ProductServiceType: strings.TrimSpace(request.ProductServiceType),
		Description:        strings.TrimSpace(request.Description),
		Specifications:     request.Specifications,
		QuantityDelivery:   request.QuantityDelivery,
		LocationRemote:     request.LocationRemote,
		Price:              strings.TrimSpace(request.Price),
		TimeWindow:         strings.TrimSpace(request.TimeWindow),
		Constraints:        request.Constraints,
		StatusReason:       strings.TrimSpace(request.StatusReason),
		ActorID:            strconv.FormatUint(uint64(actorUserID), 10),
		OccurredAt:         occurredAt.UTC(),
	}
	if actorUserID == 0 || len(write.ActorID) > 128 || write.OccurredAt.IsZero() {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if write.Role != model.SupplyChainRoleBuyer && write.Role != model.SupplyChainRoleSeller {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if write.CustomerID == "" || len(write.CustomerID) > 128 {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if write.SourceAccountID == "" || write.SourceAccountID == "default" || len(write.SourceAccountID) > 128 {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if !supplyChainItemAdminStatusAllowed(write.Status) {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if write.Title == "" || len(write.Title) > 240 ||
		write.ProductServiceType == "" || len(write.ProductServiceType) > 128 ||
		write.Description == "" || len(write.StatusReason) > 160 {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if write.ValidFrom != nil && write.ValidUntil != nil && !write.ValidUntil.After(*write.ValidFrom) {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	if len(request.Evidence) == 0 {
		return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
	}
	write.Evidence = make([]repository.SupplyChainManualEvidenceWrite, 0, len(request.Evidence))
	for _, evidence := range request.Evidence {
		field := strings.TrimSpace(evidence.Field)
		value := strings.TrimSpace(evidence.Value)
		if field == "" || len(field) > 128 || value == "" {
			return repository.SupplyChainManualItemWrite{}, ErrSupplyChainItemAdminInvalid
		}
		write.Evidence = append(write.Evidence, repository.SupplyChainManualEvidenceWrite{Field: field, Value: value})
	}
	return write, nil
}

func supplyChainItemAdminStatusAllowed(status string) bool {
	switch status {
	case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived":
		return true
	default:
		return false
	}
}

func mapSupplyChainItemAdminRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrSupplyChainManualItemNotFound):
		return ErrSupplyChainItemAdminNotFound
	case errors.Is(err, repository.ErrSupplyChainManualItemIdentityChanged),
		errors.Is(err, repository.ErrSupplyChainManualItemVersionConflict),
		errors.Is(err, repository.ErrSupplyChainManualItemTransitionDenied):
		return ErrSupplyChainItemAdminConflict
	case errors.Is(err, repository.ErrSupplyChainManualItemInvalid):
		return ErrSupplyChainItemAdminInvalid
	case errors.Is(err, repository.ErrSupplyChainManualItemUnavailable):
		return ErrSupplyChainItemAdminUnavailable
	default:
		return err
	}
}
