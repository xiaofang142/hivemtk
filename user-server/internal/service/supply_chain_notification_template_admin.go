package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainNotificationTemplateForbidden          = errors.New("supply-chain notification template forbidden")
	ErrSupplyChainNotificationTemplateUnauthorized       = errors.New("supply-chain notification template unauthorized")
	ErrSupplyChainNotificationTemplateStorageInvalid     = errors.New("supply-chain notification template storage invalid")
	ErrSupplyChainNotificationTemplateStorageNotFound    = errors.New("supply-chain notification template storage not found")
	ErrSupplyChainNotificationTemplateStorageConflict    = errors.New("supply-chain notification template storage conflict")
	ErrSupplyChainNotificationTemplateStorageUnavailable = errors.New("supply-chain notification template storage unavailable")
)

type SupplyChainNotificationTemplateCreateRequest struct {
	TenantID          uint
	TemplateKey       string
	Version           uint32
	Title             string
	Body              string
	Variables         []SupplyChainNotificationVariableSchema
	SensitivityPolicy string
	RenderMode        string
	Reason            string
}

type SupplyChainNotificationTemplateService interface {
	List(ctx context.Context, tenantID uint, actorUserID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRevision, error)
	Create(ctx context.Context, actorUserID uint, request SupplyChainNotificationTemplateCreateRequest) (*model.SupplyChainNotificationTemplateRevision, error)
	Publish(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	Rollback(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	Disable(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	Preview(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, viewModel SupplyChainNotificationSafeViewModel) (SupplyChainNotificationRenderedNotification, error)
}

type supplyChainNotificationTemplateService struct {
	repository   repository.SupplyChainNotificationTemplateRepository
	adminChecker repository.SupplyChainConfigRepository
}

func NewSupplyChainNotificationTemplateService(templateRepository repository.SupplyChainNotificationTemplateRepository, adminChecker repository.SupplyChainConfigRepository) SupplyChainNotificationTemplateService {
	return &supplyChainNotificationTemplateService{repository: templateRepository, adminChecker: adminChecker}
}

var _ SupplyChainNotificationTemplateService = (*supplyChainNotificationTemplateService)(nil)

func (service *supplyChainNotificationTemplateService) List(ctx context.Context, tenantID uint, actorUserID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRevision, error) {
	if err := service.authorize(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	revisions, err := service.repository.ListRevisions(ctx, tenantID, templateKey)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	return revisions, nil
}

func (service *supplyChainNotificationTemplateService) Create(ctx context.Context, actorUserID uint, request SupplyChainNotificationTemplateCreateRequest) (*model.SupplyChainNotificationTemplateRevision, error) {
	if err := service.authorize(ctx, request.TenantID, actorUserID); err != nil {
		return nil, err
	}
	request.TemplateKey = strings.TrimSpace(request.TemplateKey)
	request.SensitivityPolicy = strings.TrimSpace(request.SensitivityPolicy)
	request.RenderMode = strings.TrimSpace(request.RenderMode)
	if request.RenderMode == "" {
		request.RenderMode = SupplyChainNotificationRenderModeSingle
	}
	reason := strings.TrimSpace(request.Reason)
	if request.Version == 0 || strings.TrimSpace(request.Title) == "" || strings.TrimSpace(request.Body) == "" ||
		strings.TrimSpace(request.SensitivityPolicy) == "" || !supplyChainNotificationRenderModeValid(request.RenderMode) ||
		!validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	channel := SupplyChainNotificationTemplateChannel(request.TemplateKey)
	template := SupplyChainNotificationTemplate{
		TenantID: request.TenantID, Channel: channel, Version: request.Version,
		Title: request.Title, Body: request.Body, Variables: request.Variables,
		SensitivityPolicy: request.SensitivityPolicy, RenderMode: request.RenderMode,
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(template, request.SensitivityPolicy); err != nil {
		return nil, err
	}
	schema, err := json.Marshal(request.Variables)
	if err != nil || len(schema) == 0 {
		return nil, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	revision, err := service.repository.CreateRevision(ctx, actorUserID, model.SupplyChainNotificationTemplateRevision{
		TenantID: request.TenantID, TemplateKey: request.TemplateKey, Version: uint(request.Version),
		Title: request.Title, Body: request.Body, VariableSchemaJSON: string(schema),
		SensitivityPolicy: request.SensitivityPolicy, RenderMode: request.RenderMode,
	}, reason)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	return revision, nil
}

func (service *supplyChainNotificationTemplateService) Publish(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if err := service.authorize(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	if !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	revision, err := service.repository.GetRevision(ctx, tenantID, templateKey, version)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	var variables []SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(revision.VariableSchemaJSON), &variables); err != nil {
		return nil, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, tenantID, SupplyChainNotificationTemplateChannel(templateKey), uint32(version), "variable_schema")
	}
	template := SupplyChainNotificationTemplate{
		TenantID: revision.TenantID, Channel: SupplyChainNotificationTemplateChannel(revision.TemplateKey),
		Version: uint32(revision.Version), Title: revision.Title, Body: revision.Body, Variables: variables,
		SensitivityPolicy: revision.SensitivityPolicy, RenderMode: revision.RenderMode,
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(template, revision.SensitivityPolicy); err != nil {
		return nil, err
	}
	release, err := service.repository.PublishRevision(ctx, tenantID, actorUserID, templateKey, version, reason)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	return release, nil
}

func (service *supplyChainNotificationTemplateService) Rollback(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if err := service.authorize(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	if !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	release, err := service.repository.RollbackRevision(ctx, tenantID, actorUserID, templateKey, version, reason)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	return release, nil
}

func (service *supplyChainNotificationTemplateService) Disable(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if err := service.authorize(ctx, tenantID, actorUserID); err != nil {
		return nil, err
	}
	if !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	release, err := service.repository.DisableTemplate(ctx, tenantID, actorUserID, templateKey, reason)
	if err != nil {
		return nil, supplyChainNotificationTemplateServiceError(err)
	}
	return release, nil
}

func (service *supplyChainNotificationTemplateService) Preview(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, viewModel SupplyChainNotificationSafeViewModel) (SupplyChainNotificationRenderedNotification, error) {
	if err := service.authorize(ctx, tenantID, actorUserID); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	var revision model.SupplyChainNotificationTemplateRevision
	if version == 0 {
		active, findErr := service.repository.FindActiveRevision(ctx, tenantID, templateKey)
		if findErr != nil {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateServiceError(findErr)
		}
		revision = *active
	} else {
		revisions, listErr := service.repository.ListRevisions(ctx, tenantID, templateKey)
		if listErr != nil {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateServiceError(listErr)
		}
		found := false
		for _, candidate := range revisions {
			if candidate.Version == version {
				revision = candidate
				found = true
				break
			}
		}
		if !found {
			return SupplyChainNotificationRenderedNotification{}, ErrSupplyChainNotificationTemplateStorageNotFound
		}
	}
	var variables []SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(revision.VariableSchemaJSON), &variables); err != nil {
		return SupplyChainNotificationRenderedNotification{}, ErrSupplyChainNotificationTemplateInvalidRequest
	}
	template := SupplyChainNotificationTemplate{
		TenantID: tenantID, Channel: SupplyChainNotificationTemplateChannel(templateKey),
		Version: uint32(revision.Version), Title: revision.Title, Body: revision.Body, Variables: variables,
		SensitivityPolicy: revision.SensitivityPolicy, RenderMode: revision.RenderMode,
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(template, revision.SensitivityPolicy); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(template); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	return registry.PreviewVersion(tenantID, SupplyChainNotificationTemplateChannel(templateKey), uint32(revision.Version), viewModel)
}

var ErrSupplyChainNotificationTemplateInvalidRequest = errors.New("supply-chain notification template invalid request")

func validSupplyChainNotificationTemplateReason(reason string) bool {
	trimmed := strings.TrimSpace(reason)
	return trimmed != "" && len(trimmed) <= 500
}

func (service *supplyChainNotificationTemplateService) authorize(ctx context.Context, tenantID uint, actorUserID uint) error {
	if service == nil || service.repository == nil || service.adminChecker == nil {
		return ErrSupplyChainNotificationTemplateStorageUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return ErrSupplyChainNotificationTemplateUnauthorized
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return ErrSupplyChainNotificationTemplateUnauthorized
	}
	if actorUserID == 0 {
		return ErrSupplyChainNotificationTemplateForbidden
	}
	isAdmin, err := service.adminChecker.IsTenantAdmin(ctx, tenantID, actorUserID)
	if err != nil || !isAdmin {
		return ErrSupplyChainNotificationTemplateForbidden
	}
	return nil
}

func supplyChainNotificationTemplateServiceError(err error) error {
	switch {
	case errors.Is(err, repository.ErrSupplyChainNotificationTemplateInvalid):
		return ErrSupplyChainNotificationTemplateStorageInvalid
	case errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound):
		return ErrSupplyChainNotificationTemplateStorageNotFound
	case errors.Is(err, repository.ErrSupplyChainNotificationTemplateConflict):
		return ErrSupplyChainNotificationTemplateStorageConflict
	case errors.Is(err, repository.ErrSupplyChainNotificationTemplateDisabled):
		return ErrSupplyChainNotificationTemplateDisabled
	case errors.Is(err, repository.ErrSupplyChainNotificationTemplateUnavailable):
		return ErrSupplyChainNotificationTemplateStorageUnavailable
	default:
		return err
	}
}
