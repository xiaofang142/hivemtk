package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const supplyChainAgentSystemPromptMaxRunes = 4000
const supplyChainAgentDescriptionMaxRunes = 1000
const supplyChainAgentModelMaxLength = 128
const supplyChainAgentReasonMaxLength = 500

func normalizeSupplyChainAgentSystemPrompt(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", ErrSupplyChainConfigInvalid
	}
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > supplyChainAgentSystemPromptMaxRunes {
		return "", ErrSupplyChainConfigInvalid
	}
	return trimmed, nil
}

func normalizeSupplyChainAgentDescription(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", ErrSupplyChainConfigInvalid
	}
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > supplyChainAgentDescriptionMaxRunes {
		return "", ErrSupplyChainConfigInvalid
	}
	return trimmed, nil
}

func normalizeSupplyChainAgentModel(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", ErrSupplyChainConfigInvalid
	}
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > supplyChainAgentModelMaxLength {
		return "", ErrSupplyChainConfigInvalid
	}
	return trimmed, nil
}

func supplyChainAgentRequestReason(rawReason, operation string) string {
	if trimmed := strings.TrimSpace(rawReason); trimmed != "" {
		return trimmed
	}
	return "ui_operation:" + operation
}

var (
	ErrSupplyChainConfigAdminForbidden   = repository.ErrSupplyChainConfigAdminForbidden
	ErrSupplyChainConfigNotFound         = repository.ErrSupplyChainConfigNotFound
	ErrSupplyChainConfigVersionConflict  = repository.ErrSupplyChainConfigVersionConflict
	ErrSupplyChainConfigUnavailable      = repository.ErrSupplyChainConfigUnavailable
	ErrSupplyChainConfigInvalid          = errors.New("supply-chain config request invalid")
	ErrSupplyChainConfigModelUnavailable = errors.New("supply-chain config model options unavailable")
)

type SupplyChainAgentModelCatalog interface {
	ListAvailableAgentModels(ctx context.Context) ([]AgentModelOption, error)
}

type SupplyChainAgentCreateRequest struct {
	TenantID        uint   `json:"tenant_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	ExtractionModel string `json:"extraction_model"`
	MatchingModel   string `json:"matching_model"`
	SystemPrompt    string `json:"system_prompt"`
	MatchingPrompt  string `json:"matching_prompt"`
	Status          string `json:"status"`
	Reason          string `json:"reason"`
}

type SupplyChainAgentUpdateRequest struct {
	TenantID        uint    `json:"tenant_id"`
	AgentID         uint64  `json:"agent_id"`
	Name            string  `json:"name"`
	Description     *string `json:"description"`
	ExtractionModel *string `json:"extraction_model"`
	MatchingModel   *string `json:"matching_model"`
	Status          string  `json:"status"`
	SystemPrompt    *string `json:"system_prompt"`
	MatchingPrompt  *string `json:"matching_prompt"`
	ExpectedVersion uint    `json:"expected_version"`
	Reason          string  `json:"reason"`
}

type SupplyChainAccountBindingSaveRequest struct {
	ExpectedVersion  uint   `json:"expected_version"`
	TenantID         uint   `json:"tenant_id"`
	ChannelAccountID string `json:"channel_account_id"`
	AgentID          uint64 `json:"agent_id"`
	Enabled          bool   `json:"enabled"`
	Reason           string `json:"reason"`
}

type SupplyChainBindingUpdateRequest struct {
	TenantID         uint   `json:"tenant_id"`
	ChannelAccountID string `json:"channel_account_id"`
	AgentID          uint64 `json:"agent_id"`
	Enabled          bool   `json:"enabled"`
	ExpectedVersion  uint   `json:"expected_version"`
	Reason           string `json:"reason"`
}

type SupplyChainConfigPreview struct {
	TenantID         uint     `json:"tenant_id"`
	ChannelAccountID string   `json:"channel_account_id"`
	AgentID          uint64   `json:"agent_id"`
	AgentStatus      string   `json:"agent_status"`
	BindingVersion   uint     `json:"binding_version"`
	Enabled          bool     `json:"enabled"`
	AccountGroupID   string   `json:"account_group_id"`
	GroupVersion     uint     `json:"group_version"`
	EffectiveEnabled bool     `json:"effective_enabled"`
	Missing          []string `json:"missing"`
}

type SupplyChainConfigService interface {
	ListAgents(ctx context.Context, tenantID, actorUserID uint) ([]model.SupplyChainAgent, error)
	CreateAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentCreateRequest) (*model.SupplyChainAgent, error)
	UpdateAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentUpdateRequest) (*model.SupplyChainAgent, error)
	DeleteAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentDeleteRequest) error
	ListBindings(ctx context.Context, tenantID, actorUserID uint) ([]model.SupplyChainAccountBinding, error)
	UpdateBinding(ctx context.Context, actorUserID uint, request SupplyChainBindingUpdateRequest) (*model.SupplyChainAccountBinding, error)
	SaveAccountBinding(ctx context.Context, actorUserID uint, request SupplyChainAccountBindingSaveRequest) (*model.SupplyChainAccountBinding, error)
	PreviewBinding(ctx context.Context, tenantID, actorUserID uint, channelAccountID string) (*SupplyChainConfigPreview, error)
}

type SupplyChainAgentDeleteRequest struct {
	TenantID        uint   `json:"tenant_id"`
	AgentID         uint64 `json:"agent_id"`
	ExpectedVersion uint   `json:"expected_version"`
	Reason          string `json:"reason"`
}

type supplyChainConfigService struct {
	repository   repository.SupplyChainConfigRepository
	modelCatalog SupplyChainAgentModelCatalog
}

func NewSupplyChainConfigService(configRepository repository.SupplyChainConfigRepository, modelCatalogs ...SupplyChainAgentModelCatalog) SupplyChainConfigService {
	var modelCatalog SupplyChainAgentModelCatalog
	if len(modelCatalogs) > 0 {
		modelCatalog = modelCatalogs[0]
	}
	return &supplyChainConfigService{repository: configRepository, modelCatalog: modelCatalog}
}

func (service *supplyChainConfigService) validateSupplyChainAgentModel(ctx context.Context, modelName string) error {
	if modelName == "" {
		return nil
	}
	if service == nil || service.modelCatalog == nil {
		return ErrSupplyChainConfigModelUnavailable
	}
	options, err := service.modelCatalog.ListAvailableAgentModels(ctx)
	if err != nil {
		return ErrSupplyChainConfigModelUnavailable
	}
	for _, option := range options {
		if strings.TrimSpace(option.Model) == modelName && option.Enabled {
			return nil
		}
	}
	return ErrSupplyChainConfigInvalid
}

func (service *supplyChainConfigService) ListAgents(ctx context.Context, tenantID, actorUserID uint) ([]model.SupplyChainAgent, error) {
	if !supplyChainConfigTenantAllowed(ctx, tenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if err := requireSupplyChainConfigServiceAdmin(ctx, service.repository, tenantID, actorUserID); err != nil {
		return nil, err
	}
	return service.repository.ListAgents(ctx, tenantID)
}

func (service *supplyChainConfigService) CreateAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentCreateRequest) (*model.SupplyChainAgent, error) {
	if !supplyChainConfigTenantAllowed(ctx, request.TenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if actorUserID == 0 || strings.TrimSpace(request.Name) == "" || len(strings.TrimSpace(request.Name)) > 120 || len(request.Reason) > supplyChainAgentReasonMaxLength {
		return nil, ErrSupplyChainConfigInvalid
	}
	if request.Status != "" && request.Status != model.SupplyChainStatusDisabled && request.Status != model.SupplyChainStatusActive {
		return nil, ErrSupplyChainConfigInvalid
	}
	description, err := normalizeSupplyChainAgentDescription(request.Description)
	if err != nil {
		return nil, err
	}
	extractionModel, err := normalizeSupplyChainAgentModel(request.ExtractionModel)
	if err != nil {
		return nil, err
	}
	if err := service.validateSupplyChainAgentModel(ctx, extractionModel); err != nil {
		return nil, err
	}
	matchingModel, err := normalizeSupplyChainAgentModel(request.MatchingModel)
	if err != nil {
		return nil, err
	}
	if err := service.validateSupplyChainAgentModel(ctx, matchingModel); err != nil {
		return nil, err
	}
	systemPrompt, err := normalizeSupplyChainAgentSystemPrompt(request.SystemPrompt)
	if err != nil {
		return nil, err
	}
	matchingPrompt, err := normalizeSupplyChainAgentSystemPrompt(request.MatchingPrompt)
	if err != nil {
		return nil, err
	}
	return service.repository.CreateAgent(ctx, actorUserID, model.SupplyChainAgent{
		TenantID: request.TenantID, Name: strings.TrimSpace(request.Name),
		Description: description, ExtractionModel: extractionModel, MatchingModel: matchingModel,
		SystemPrompt: systemPrompt, MatchingPrompt: matchingPrompt,
	}, supplyChainAgentRequestReason(request.Reason, "create"))
}

func (service *supplyChainConfigService) UpdateAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentUpdateRequest) (*model.SupplyChainAgent, error) {
	if !supplyChainConfigTenantAllowed(ctx, request.TenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if actorUserID == 0 || request.AgentID == 0 || request.ExpectedVersion == 0 || strings.TrimSpace(request.Name) == "" || len(strings.TrimSpace(request.Name)) > 120 || len(request.Reason) > supplyChainAgentReasonMaxLength {
		return nil, ErrSupplyChainConfigInvalid
	}
	if request.Status != model.SupplyChainStatusDisabled && request.Status != model.SupplyChainStatusActive {
		return nil, ErrSupplyChainConfigInvalid
	}
	agent := model.SupplyChainAgent{
		ID: request.AgentID, TenantID: request.TenantID, Name: strings.TrimSpace(request.Name), Status: request.Status,
	}
	if request.Description == nil {
		agent.PreserveDescription = true
	} else {
		description, err := normalizeSupplyChainAgentDescription(*request.Description)
		if err != nil {
			return nil, err
		}
		agent.Description = description
	}
	if request.ExtractionModel == nil {
		agent.PreserveExtractionModel = true
	} else {
		extractionModel, err := normalizeSupplyChainAgentModel(*request.ExtractionModel)
		if err != nil {
			return nil, err
		}
		if err := service.validateSupplyChainAgentModel(ctx, extractionModel); err != nil {
			return nil, err
		}
		agent.ExtractionModel = extractionModel
	}
	if request.MatchingModel == nil {
		agent.PreserveMatchingModel = true
	} else {
		matchingModel, err := normalizeSupplyChainAgentModel(*request.MatchingModel)
		if err != nil {
			return nil, err
		}
		if err := service.validateSupplyChainAgentModel(ctx, matchingModel); err != nil {
			return nil, err
		}
		agent.MatchingModel = matchingModel
	}
	if request.SystemPrompt == nil {
		agent.PreserveSystemPrompt = true
	} else {
		systemPrompt, err := normalizeSupplyChainAgentSystemPrompt(*request.SystemPrompt)
		if err != nil {
			return nil, err
		}
		agent.SystemPrompt = systemPrompt
	}
	if request.MatchingPrompt == nil {
		agent.PreserveMatchingPrompt = true
	} else {
		matchingPrompt, err := normalizeSupplyChainAgentSystemPrompt(*request.MatchingPrompt)
		if err != nil {
			return nil, err
		}
		agent.MatchingPrompt = matchingPrompt
	}
	return service.repository.UpdateAgent(ctx, actorUserID, agent, request.ExpectedVersion, supplyChainAgentRequestReason(request.Reason, "update"))
}

func (service *supplyChainConfigService) DeleteAgent(ctx context.Context, actorUserID uint, request SupplyChainAgentDeleteRequest) error {
	if !supplyChainConfigTenantAllowed(ctx, request.TenantID) || service == nil || service.repository == nil {
		return ErrSupplyChainConfigUnavailable
	}
	if actorUserID == 0 || request.AgentID == 0 || request.ExpectedVersion == 0 || len(request.Reason) > supplyChainAgentReasonMaxLength {
		return ErrSupplyChainConfigInvalid
	}
	return service.repository.DeleteAgent(ctx, actorUserID, request.TenantID, uint(request.AgentID), request.ExpectedVersion, supplyChainAgentRequestReason(request.Reason, "delete"))
}

func (service *supplyChainConfigService) ListBindings(ctx context.Context, tenantID, actorUserID uint) ([]model.SupplyChainAccountBinding, error) {
	if !supplyChainConfigTenantAllowed(ctx, tenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if err := requireSupplyChainConfigServiceAdmin(ctx, service.repository, tenantID, actorUserID); err != nil {
		return nil, err
	}
	return service.repository.ListBindings(ctx, tenantID)
}

func (service *supplyChainConfigService) UpdateBinding(ctx context.Context, actorUserID uint, request SupplyChainBindingUpdateRequest) (*model.SupplyChainAccountBinding, error) {
	if !supplyChainConfigTenantAllowed(ctx, request.TenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if actorUserID == 0 || strings.TrimSpace(request.ChannelAccountID) == "" || len(request.ChannelAccountID) > 128 || request.AgentID == 0 || strings.TrimSpace(request.Reason) == "" || len(request.Reason) > 500 {
		return nil, ErrSupplyChainConfigInvalid
	}
	if request.ExpectedVersion == 0 && request.Enabled {
		return nil, ErrSupplyChainConfigInvalid
	}
	return service.repository.UpsertBinding(ctx, actorUserID, model.SupplyChainAccountBinding{
		TenantID: request.TenantID, ChannelAccountID: strings.TrimSpace(request.ChannelAccountID), AgentID: request.AgentID,
	}, request.Enabled, request.ExpectedVersion, strings.TrimSpace(request.Reason))
}

func (service *supplyChainConfigService) SaveAccountBinding(ctx context.Context, actorUserID uint, request SupplyChainAccountBindingSaveRequest) (*model.SupplyChainAccountBinding, error) {
	if !supplyChainConfigTenantAllowed(ctx, request.TenantID) || service == nil || service.repository == nil {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if actorUserID == 0 || strings.TrimSpace(request.ChannelAccountID) == "" || request.AgentID == 0 || strings.TrimSpace(request.Reason) == "" || len(request.Reason) > 500 {
		return nil, ErrSupplyChainConfigInvalid
	}
	return service.repository.SaveAccountBinding(ctx, actorUserID, request.TenantID, strings.TrimSpace(request.ChannelAccountID), request.AgentID, request.Enabled, strings.TrimSpace(request.Reason), request.ExpectedVersion)
}

func (service *supplyChainConfigService) PreviewBinding(ctx context.Context, tenantID, actorUserID uint, channelAccountID string) (*SupplyChainConfigPreview, error) {
	if !supplyChainConfigTenantAllowed(ctx, tenantID) || service == nil || service.repository == nil || strings.TrimSpace(channelAccountID) == "" {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if err := requireSupplyChainConfigServiceAdmin(ctx, service.repository, tenantID, actorUserID); err != nil {
		return nil, err
	}
	binding, err := service.repository.FindBinding(ctx, tenantID, strings.TrimSpace(channelAccountID))
	if err != nil {
		return nil, err
	}
	if binding == nil {
		return nil, ErrSupplyChainConfigNotFound
	}
	preview := &SupplyChainConfigPreview{
		TenantID: binding.TenantID, ChannelAccountID: binding.ChannelAccountID,
		AgentID: binding.AgentID, BindingVersion: binding.Version,
		Enabled: binding.Enabled, AccountGroupID: binding.AccountGroupID, GroupVersion: binding.AccountGroupVersion,
		Missing: []string{},
	}
	agents, err := service.repository.ListAgents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, agent := range agents {
		if agent.ID == binding.AgentID {
			preview.AgentStatus = agent.Status
			break
		}
	}
	if preview.AgentStatus == "" {
		preview.Missing = append(preview.Missing, "agent")
	} else if preview.AgentStatus != model.SupplyChainStatusActive {
		preview.Missing = append(preview.Missing, "agent_active")
	}
	if !binding.Enabled {
		preview.Missing = append(preview.Missing, "binding_enabled")
	}
	if binding.AccountGroupID == "" || binding.AccountGroupVersion == 0 {
		preview.Missing = append(preview.Missing, "account_notification_group")
	}
	preview.EffectiveEnabled = binding.Enabled && preview.AgentStatus == model.SupplyChainStatusActive && binding.AccountGroupID != "" && binding.AccountGroupVersion != 0
	return preview, nil
}

func requireSupplyChainConfigServiceAdmin(ctx context.Context, repository repository.SupplyChainConfigRepository, tenantID, actorUserID uint) error {
	if actorUserID == 0 {
		return ErrSupplyChainConfigInvalid
	}
	administrator, err := repository.IsTenantAdmin(ctx, tenantID, actorUserID)
	if err != nil {
		return err
	}
	if !administrator {
		return ErrSupplyChainConfigAdminForbidden
	}
	return nil
}

func supplyChainConfigTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID
}
