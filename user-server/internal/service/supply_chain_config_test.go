package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

type configRepositoryStub struct {
	admin           bool
	agents          []model.SupplyChainAgent
	bindings        []model.SupplyChainAccountBinding
	binding         *model.SupplyChainAccountBinding
	createdAgent    model.SupplyChainAgent
	updatedAgent    model.SupplyChainAgent
	upserted        model.SupplyChainAccountBinding
	reasons         []string
	deletedAgentID  uint
	deletedTenantID uint
	deletedActorID  uint
	deletedVersion  uint
	err             error
	calls           int
}

func (stub *configRepositoryStub) IsTenantAdmin(context.Context, uint, uint) (bool, error) {
	return stub.admin, nil
}

func (stub *configRepositoryStub) DeleteAgent(_ context.Context, actor uint, tenantID uint, agentID uint, expectedVersion uint, reason string) error {
	stub.calls++
	stub.deletedActorID = actor
	stub.deletedTenantID = tenantID
	stub.deletedAgentID = agentID
	stub.deletedVersion = expectedVersion
	stub.reasons = append(stub.reasons, reason)
	return stub.err
}
func (stub *configRepositoryStub) ListAgents(context.Context, uint) ([]model.SupplyChainAgent, error) {
	return stub.agents, nil
}
func (stub *configRepositoryStub) ListBindings(context.Context, uint) ([]model.SupplyChainAccountBinding, error) {
	return stub.bindings, nil
}
func (stub *configRepositoryStub) FindBinding(context.Context, uint, string) (*model.SupplyChainAccountBinding, error) {
	return stub.binding, nil
}
func (stub *configRepositoryStub) CreateAgent(_ context.Context, _ uint, agent model.SupplyChainAgent, reason string) (*model.SupplyChainAgent, error) {
	stub.calls++
	stub.createdAgent = agent
	stub.reasons = append(stub.reasons, reason)
	agent.ID = 101
	agent.Status = model.SupplyChainStatusDisabled
	agent.Version = 1
	return &agent, nil
}
func (stub *configRepositoryStub) UpdateAgent(_ context.Context, _ uint, agent model.SupplyChainAgent, _ uint, reason string) (*model.SupplyChainAgent, error) {
	stub.calls++
	stub.updatedAgent = agent
	stub.reasons = append(stub.reasons, reason)
	agent.Version = 2
	return &agent, nil
}
func (stub *configRepositoryStub) UpsertBinding(_ context.Context, _ uint, binding model.SupplyChainAccountBinding, _ bool, _ uint, reason string) (*model.SupplyChainAccountBinding, error) {
	stub.calls++
	stub.upserted = binding
	stub.reasons = append(stub.reasons, reason)
	binding.Version = 1
	return &binding, nil
}
func (stub *configRepositoryStub) SaveAccountBinding(_ context.Context, _ uint, tenantID uint, channelAccountID string, agentID uint64, enabled bool, reason string, _ ...uint) (*model.SupplyChainAccountBinding, error) {
	stub.calls++
	stub.bindings = append(stub.bindings, model.SupplyChainAccountBinding{
		TenantID: tenantID, ChannelAccountID: channelAccountID, AgentID: agentID, Enabled: enabled, Version: 1,
	})
	stub.reasons = append(stub.reasons, reason)
	return &stub.bindings[len(stub.bindings)-1], nil
}

func TestSupplyChainConfigService_RequiresCurrentTenantAdminAndValidatesRequests(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{}
	configService := service.NewSupplyChainConfigService(stub)
	if _, err := configService.ListAgents(ctx, 17, 23); !errors.Is(err, service.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("non-admin list must be forbidden, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 0, service.SupplyChainAgentCreateRequest{TenantID: 17, Name: "合成智能体", Reason: "approved"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing actor must be rejected, got %v", err)
	}
	if _, err := configService.CreateAgent(tenant.WithTenantID(context.Background(), 18), 23, service.SupplyChainAgentCreateRequest{TenantID: 17, Name: "合成智能体", Reason: "approved"}); !errors.Is(err, service.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("cross-tenant request must fail closed, got %v", err)
	}
	if stub.calls != 0 {
		t.Fatalf("invalid requests must not reach repository, got %d calls", stub.calls)
	}
	created, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{TenantID: 17, Name: "  合成智能体  ", Reason: "  approved  "})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "合成智能体" || created.Status != model.SupplyChainStatusDisabled || stub.reasons[len(stub.reasons)-1] != "approved" {
		t.Fatalf("create must trim name/reason and preserve disabled default, got %+v reason=%q", created, stub.reasons[len(stub.reasons)-1])
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{TenantID: 17, AgentID: 101, Name: "合成智能体", Status: "invalid", ExpectedVersion: 1, Reason: "approved"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("invalid agent status must be rejected, got %v", err)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{TenantID: 17, AgentID: 101, Name: "合成智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 0, Reason: "approved"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("zero expected version must be rejected, got %v", err)
	}
	if _, err := configService.UpdateBinding(ctx, 23, service.SupplyChainBindingUpdateRequest{TenantID: 17, ChannelAccountID: "31", AgentID: 101, Enabled: true, ExpectedVersion: 0, Reason: "approved"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("new binding cannot start enabled, got %v", err)
	}
}

func TestSupplyChainConfigService_ListBindingsReturnsAccountMetadataAndRequiresAdmin(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{
		admin: true,
		bindings: []model.SupplyChainAccountBinding{{
			ID: 9, TenantID: 17, ChannelAccountID: "31", AgentID: 7, Enabled: true, Version: 2,
			AccountName: "绑定账号甲", AccountStatus: 0, GroupCode: "wecom",
		}},
	}
	configService := service.NewSupplyChainConfigService(stub)
	bindings, err := configService.ListBindings(ctx, 17, 23)
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].AccountName != "绑定账号甲" || bindings[0].AccountStatus != 0 ||
		bindings[0].GroupCode != "wecom" || bindings[0].ChannelAccountID != "31" || bindings[0].Version != 2 {
		t.Fatalf("binding account metadata must pass through service: %+v", bindings)
	}
	if _, err := configService.ListBindings(ctx, 17, 0); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing actor must be rejected, got %v", err)
	}
	stub.admin = false
	if _, err := configService.ListBindings(ctx, 17, 23); !errors.Is(err, service.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("non-admin list bindings must be forbidden, got %v", err)
	}
}

func TestSupplyChainConfigService_PreviewRequiresAdminAndReportsMissingEnablePrerequisites(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{
		admin: true,
		binding: &model.SupplyChainAccountBinding{
			TenantID: 17, ChannelAccountID: "31", AgentID: 101, Version: 1,
		},
		agents: []model.SupplyChainAgent{{ID: 101, TenantID: 17, Status: model.SupplyChainStatusDisabled}},
	}
	configService := service.NewSupplyChainConfigService(stub)
	preview, err := configService.PreviewBinding(ctx, 17, 23, " 31 ")
	if err != nil {
		t.Fatal(err)
	}
	if preview.EffectiveEnabled || len(preview.Missing) != 3 {
		t.Fatalf("disabled binding preview must report all missing prerequisites, got %+v", preview)
	}
	expected := map[string]bool{"agent_active": true, "binding_enabled": true, "account_notification_group": true}
	for _, missing := range preview.Missing {
		if !expected[missing] {
			t.Fatalf("unexpected missing prerequisite %q in %+v", missing, preview)
		}
		delete(expected, missing)
	}
	stub.binding = &model.SupplyChainAccountBinding{
		TenantID: 17, ChannelAccountID: "31", AgentID: 101, Version: 5, Enabled: true,
		AccountGroupID: "group-1", AccountGroupVersion: 2,
	}
	stub.agents = []model.SupplyChainAgent{{ID: 101, TenantID: 17, Status: model.SupplyChainStatusActive}}
	preview, err = configService.PreviewBinding(ctx, 17, 23, "31")
	if err != nil {
		t.Fatal(err)
	}
	if !preview.EffectiveEnabled || len(preview.Missing) != 0 || preview.AgentStatus != model.SupplyChainStatusActive || preview.GroupVersion != 2 {
		t.Fatalf("fully configured binding must preview enabled, got %+v", preview)
	}
	if _, err := configService.PreviewBinding(ctx, 17, 23, ""); !errors.Is(err, service.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("missing account id must fail closed, got %v", err)
	}
	if _, err := service.NewSupplyChainConfigService(nil).ListAgents(ctx, 17, 23); !errors.Is(err, service.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("nil repository must be unavailable, got %v", err)
	}
}

func TestSupplyChainConfigService_DeleteAgentValidatesRequestAndPropagatesRepositoryErrors(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{admin: true}
	configService := service.NewSupplyChainConfigService(stub)
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 0, Reason: "撤销"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("zero expected version must be rejected, got %v", err)
	}
	if err := configService.DeleteAgent(ctx, 0, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: "撤销"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing actor must be rejected, got %v", err)
	}
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 0, ExpectedVersion: 3, Reason: "撤销"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing agent id must be rejected, got %v", err)
	}
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: strings.Repeat("长", 501)}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("overlong reason must be rejected, got %v", err)
	}
	if err := configService.DeleteAgent(tenant.WithTenantID(context.Background(), 18), 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: "撤销"}); !errors.Is(err, service.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("cross-tenant delete must fail closed, got %v", err)
	}
	if stub.calls != 0 {
		t.Fatalf("invalid delete requests must not reach repository, got %d calls", stub.calls)
	}
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: "  撤销  "}); err != nil {
		t.Fatal(err)
	}
	if stub.deletedActorID != 23 || stub.deletedTenantID != 17 || stub.deletedAgentID != 101 || stub.deletedVersion != 3 || stub.reasons[len(stub.reasons)-1] != "撤销" {
		t.Fatalf("delete must pass authenticated identity and trimmed request, got %+v", stub)
	}
	stub.err = service.ErrSupplyChainConfigVersionConflict
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 4, Reason: "撤销"}); !errors.Is(err, service.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("repository version conflict must propagate, got %v", err)
	}
}

func TestSupplyChainConfigService_PreviewBindingReportsRevokedAgent(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{
		admin: true,
		binding: &model.SupplyChainAccountBinding{
			TenantID: 17, ChannelAccountID: "31", AgentID: 101, Version: 4, Enabled: true,
			AccountGroupID: "group-1", AccountGroupVersion: 2,
		},
		agents: []model.SupplyChainAgent{{ID: 101, TenantID: 17, Status: model.SupplyChainStatusRevoked}},
	}
	configService := service.NewSupplyChainConfigService(stub)
	preview, err := configService.PreviewBinding(ctx, 17, 23, "31")
	if err != nil {
		t.Fatal(err)
	}
	if preview.AgentStatus != model.SupplyChainStatusRevoked || preview.EffectiveEnabled || len(preview.Missing) != 1 || preview.Missing[0] != "agent_active" {
		t.Fatalf("revoked agent preview must be reported not effective, got %+v", preview)
	}
	stub.binding = &model.SupplyChainAccountBinding{
		TenantID: 17, ChannelAccountID: "32", AgentID: 101, Version: 1, Enabled: false,
	}
	preview, err = configService.PreviewBinding(ctx, 17, 23, "32")
	if err != nil {
		t.Fatal(err)
	}
	if preview.AgentStatus != model.SupplyChainStatusRevoked || preview.EffectiveEnabled || len(preview.Missing) != 3 {
		t.Fatalf("disabled revoked binding preview must report all missing prerequisites, got %+v", preview)
	}
}

func TestSupplyChainConfigService_SystemPromptNormalizationAndPreservation(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{admin: true}
	configService := service.NewSupplyChainConfigService(stub)
	created, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "  提示词智能体  ", SystemPrompt: "  规则  ", Reason: "  创建  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.SystemPrompt != "规则" || stub.createdAgent.SystemPrompt != "规则" {
		t.Fatalf("create must trim system prompt, got response=%q stub=%q", created.SystemPrompt, stub.createdAgent.SystemPrompt)
	}
	updated, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "启用",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !stub.updatedAgent.PreserveSystemPrompt || updated.PreserveSystemPrompt != true {
		t.Fatalf("omitted system_prompt must preserve existing prompt, got %+v", stub.updatedAgent)
	}
	nextPrompt := "  新规则  "
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "更新提示词", SystemPrompt: &nextPrompt,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.updatedAgent.PreserveSystemPrompt || stub.updatedAgent.SystemPrompt != "新规则" {
		t.Fatalf("explicit system_prompt must trim and replace, got %+v", stub.updatedAgent)
	}
	emptyPrompt := ""
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "清空提示词", SystemPrompt: &emptyPrompt,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.updatedAgent.PreserveSystemPrompt || stub.updatedAgent.SystemPrompt != "" {
		t.Fatalf("explicit empty system_prompt must clear prompt, got %+v", stub.updatedAgent)
	}
	callsBefore := stub.calls
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "非法提示词", SystemPrompt: "bad\x00prompt", Reason: "创建",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("NUL system prompt must be rejected, got %v", err)
	}
	tooLong := strings.Repeat("长", 4001)
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "超长", SystemPrompt: &tooLong,
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("overlong system prompt must be rejected, got %v", err)
	}
	if stub.calls != callsBefore {
		t.Fatalf("invalid prompt requests must not reach repository, calls before=%d after=%d", callsBefore, stub.calls)
	}
}

func TestSupplyChainConfigService_MatchingPromptNormalizationAndPreservation(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	stub := &configRepositoryStub{admin: true}
	configService := service.NewSupplyChainConfigService(stub)
	created, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "  匹配提示词智能体  ", MatchingPrompt: "  排序偏好  ", SystemPrompt: " 抽取提示 ", Reason: "  创建  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.MatchingPrompt != "排序偏好" || stub.createdAgent.MatchingPrompt != "排序偏好" || created.SystemPrompt != "抽取提示" {
		t.Fatalf("create must trim matching prompt independently, got response=%+v stored=%+v", created, stub.createdAgent)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "启用",
	}); err != nil {
		t.Fatal(err)
	}
	if !stub.updatedAgent.PreserveMatchingPrompt || !stub.updatedAgent.PreserveSystemPrompt {
		t.Fatalf("omitted matching prompt must preserve existing prompt, got %+v", stub.updatedAgent)
	}
	nextPrompt := "  优先高预算  "
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "更新", MatchingPrompt: &nextPrompt,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.updatedAgent.PreserveMatchingPrompt || stub.updatedAgent.MatchingPrompt != "优先高预算" {
		t.Fatalf("explicit matching prompt must trim and replace, got %+v", stub.updatedAgent)
	}
	emptyPrompt := ""
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "清空", MatchingPrompt: &emptyPrompt,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.updatedAgent.PreserveMatchingPrompt || stub.updatedAgent.MatchingPrompt != "" {
		t.Fatalf("explicit empty matching prompt must clear prompt, got %+v", stub.updatedAgent)
	}
	callsBefore := stub.calls
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "非法匹配提示词", MatchingPrompt: "bad\x00prompt", Reason: "创建",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("NUL matching prompt must be rejected, got %v", err)
	}
	tooLong := strings.Repeat("长", 4001)
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive, ExpectedVersion: 1, Reason: "超长", MatchingPrompt: &tooLong,
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("overlong matching prompt must be rejected, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "非法 UTF-8 匹配提示词", MatchingPrompt: string([]byte{0xff, 0xfe}), Reason: "创建",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("invalid UTF-8 matching prompt must be rejected, got %v", err)
	}
	if stub.calls != callsBefore {
		t.Fatalf("invalid matching prompt requests must not reach repository, calls before=%d after=%d", callsBefore, stub.calls)
	}
}

type configModelCatalogStub struct {
	options []service.AgentModelOption
	err     error
	calls   int
}

func (stub *configModelCatalogStub) ListAvailableAgentModels(context.Context) ([]service.AgentModelOption, error) {
	stub.calls++
	return stub.options, stub.err
}

func TestSupplyChainConfigService_AgentDescriptionModelAndStatusValidation(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	catalog := &configModelCatalogStub{options: []service.AgentModelOption{
		{Model: "enabled-model", Enabled: true},
		{Model: "disabled-model", Enabled: false},
	}}
	stub := &configRepositoryStub{admin: true}
	configService := service.NewSupplyChainConfigService(stub, catalog)

	created, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "  模型智能体  ", Description: "  合成说明  ",
		ExtractionModel: "  enabled-model  ", SystemPrompt: "  提示  ", Reason: "   ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Description != "合成说明" || created.ExtractionModel != "enabled-model" || stub.createdAgent.Description != "合成说明" ||
		stub.createdAgent.ExtractionModel != "enabled-model" || stub.reasons[len(stub.reasons)-1] != "ui_operation:create" {
		t.Fatalf("create must persist description/model and default reason, got created=%+v agent=%+v reason=%q", created, stub.createdAgent, stub.reasons[len(stub.reasons)-1])
	}
	if catalog.calls != 1 {
		t.Fatalf("model validation must query catalog once, got %d", catalog.calls)
	}

	callsBefore := stub.calls
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "未知模型", ExtractionModel: "missing-model",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("unknown model must be rejected as invalid, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "禁用模型", ExtractionModel: "disabled-model",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("disabled model must be rejected as invalid, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "超长说明", Description: strings.Repeat("说", 1001),
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("overlong description must be rejected, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "空字符说明", Description: "bad\x00description",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("NUL description must be rejected, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "超长模型", ExtractionModel: strings.Repeat("m", 129),
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("overlong extraction model must be rejected, got %v", err)
	}
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "已撤销状态", Status: model.SupplyChainStatusRevoked,
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("create must reject revoked status, got %v", err)
	}
	if stub.calls != callsBefore {
		t.Fatalf("invalid create requests must not reach repository, got %d calls", stub.calls-callsBefore)
	}

	defaultModelCreate, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "默认模型智能体",
	})
	if err != nil || defaultModelCreate.ExtractionModel != "" {
		t.Fatalf("empty extraction model must use environment default without catalog query: %+v err=%v", defaultModelCreate, err)
	}
	if catalog.calls != 3 {
		t.Fatalf("empty model must not query catalog, got %d calls", catalog.calls)
	}

	updated, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 1, Description: stringPointer("  更新说明  "), ExtractionModel: stringPointer("  "), Reason: "  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.SupplyChainStatusActive || stub.updatedAgent.Description != "更新说明" ||
		stub.updatedAgent.ExtractionModel != "" || stub.updatedAgent.PreserveExtractionModel ||
		stub.updatedAgent.PreserveDescription || stub.reasons[len(stub.reasons)-1] != "ui_operation:update" {
		t.Fatalf("update must clear model and store description/status with default reason, got updated=%+v agent=%+v reason=%q", updated, stub.updatedAgent, stub.reasons[len(stub.reasons)-1])
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "模型智能体", Status: model.SupplyChainStatusDisabled, ExpectedVersion: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if !stub.updatedAgent.PreserveDescription || !stub.updatedAgent.PreserveExtractionModel || !stub.updatedAgent.PreserveSystemPrompt {
		t.Fatalf("omitted fields must preserve existing values, got %+v", stub.updatedAgent)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "模型智能体", Status: model.SupplyChainStatusRevoked, ExpectedVersion: 3,
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("update must reject revoked status, got %v", err)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 3, ExtractionModel: stringPointer("missing-model"),
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("update unknown model must be rejected, got %v", err)
	}

	callsBefore = stub.calls
	unavailableService := service.NewSupplyChainConfigService(stub, &configModelCatalogStub{err: errors.New("catalog down")})
	if _, err := unavailableService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "目录失败", ExtractionModel: "enabled-model",
	}); !errors.Is(err, service.ErrSupplyChainConfigModelUnavailable) {
		t.Fatalf("catalog failure must fail closed, got %v", err)
	}
	nilCatalogService := service.NewSupplyChainConfigService(stub)
	if _, err := nilCatalogService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "无目录", ExtractionModel: "enabled-model",
	}); !errors.Is(err, service.ErrSupplyChainConfigModelUnavailable) {
		t.Fatalf("missing catalog must fail closed, got %v", err)
	}
	if stub.calls != callsBefore {
		t.Fatalf("catalog failures must not reach repository, got %d calls", stub.calls-callsBefore)
	}

	deleteCallsBefore := stub.calls
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{
		TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: "",
	}); err != nil {
		t.Fatal(err)
	}
	if stub.reasons[len(stub.reasons)-1] != "ui_operation:delete" || stub.calls != deleteCallsBefore+1 {
		t.Fatalf("delete without reason must use default reason, got reasons=%v calls=%d", stub.reasons, stub.calls-deleteCallsBefore)
	}
	if _, err := configService.UpdateBinding(ctx, 23, service.SupplyChainBindingUpdateRequest{
		TenantID: 17, ChannelAccountID: "31", AgentID: 101, Enabled: false, ExpectedVersion: 1, Reason: " ",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("binding update must still require reason, got %v", err)
	}
	if _, err := configService.SaveAccountBinding(ctx, 23, service.SupplyChainAccountBindingSaveRequest{
		TenantID: 17, ChannelAccountID: "31", AgentID: 101, Enabled: false, Reason: " ",
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("account binding save must still require reason, got %v", err)
	}
}

func TestSupplyChainConfigService_MatchingModelWhitelistAndUpdateSemantics(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 17)
	catalog := &configModelCatalogStub{options: []service.AgentModelOption{
		{Model: "enabled-model", Enabled: true},
		{Model: "matching-model", Enabled: true},
		{Model: "disabled-model", Enabled: false},
	}}
	stub := &configRepositoryStub{admin: true}
	configService := service.NewSupplyChainConfigService(stub, catalog)
	created, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "匹配模型智能体", ExtractionModel: "enabled-model", MatchingModel: "  matching-model  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.MatchingModel != "matching-model" || stub.createdAgent.MatchingModel != "matching-model" {
		t.Fatalf("create must trim and persist matching model, got response=%+v stored=%+v", created, stub.createdAgent)
	}
	callsBefore := stub.calls
	for _, test := range []struct {
		name  string
		model string
	}{
		{name: "unknown", model: "unknown-model"},
		{name: "disabled", model: "disabled-model"},
		{name: "overlong", model: strings.Repeat("m", 129)},
		{name: "nul", model: "bad\x00model"},
	} {
		if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
			TenantID: 17, Name: "非法匹配模型", MatchingModel: test.model,
		}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
			t.Fatalf("%s matching model must be rejected as invalid, got %v", test.name, err)
		}
	}
	if stub.calls != callsBefore {
		t.Fatalf("invalid matching model requests must not reach repository, got %d calls", stub.calls-callsBefore)
	}
	updated, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 1, MatchingModel: stringPointer("  enabled-model  "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.MatchingModel != "enabled-model" || stub.updatedAgent.MatchingModel != "enabled-model" || stub.updatedAgent.PreserveMatchingModel {
		t.Fatalf("explicit matching model must replace value, got response=%+v stored=%+v", updated, stub.updatedAgent)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if !stub.updatedAgent.PreserveMatchingModel || !stub.updatedAgent.PreserveExtractionModel {
		t.Fatalf("omitted matching model must preserve previous value, got %+v", stub.updatedAgent)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 3, MatchingModel: stringPointer(""),
	}); err != nil {
		t.Fatal(err)
	}
	if stub.updatedAgent.PreserveMatchingModel || stub.updatedAgent.MatchingModel != "" {
		t.Fatalf("explicit empty matching model must clear value, got %+v", stub.updatedAgent)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 4, MatchingModel: stringPointer("unknown-model"),
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("update unknown matching model must be rejected as invalid, got %v", err)
	}
	if _, err := configService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 4, MatchingModel: stringPointer("disabled-model"),
	}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("update disabled matching model must be rejected as invalid, got %v", err)
	}
	unavailableService := service.NewSupplyChainConfigService(stub, &configModelCatalogStub{err: errors.New("catalog down")})
	if _, err := unavailableService.UpdateAgent(ctx, 23, service.SupplyChainAgentUpdateRequest{
		TenantID: 17, AgentID: 101, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		ExpectedVersion: 4, MatchingModel: stringPointer("matching-model"),
	}); !errors.Is(err, service.ErrSupplyChainConfigModelUnavailable) {
		t.Fatalf("matching model catalog failure must fail closed unavailable, got %v", err)
	}
	if _, err := service.NewSupplyChainConfigService(stub).CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{
		TenantID: 17, Name: "无目录匹配模型", MatchingModel: "matching-model",
	}); !errors.Is(err, service.ErrSupplyChainConfigModelUnavailable) {
		t.Fatalf("missing catalog must fail closed unavailable for matching model, got %v", err)
	}
}

func stringPointer(value string) *string {
	return &value
}
