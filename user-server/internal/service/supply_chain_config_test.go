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
func (stub *configRepositoryStub) SaveAccountBinding(_ context.Context, _ uint, tenantID uint, channelAccountID string, agentID uint64, enabled bool, reason string) (*model.SupplyChainAccountBinding, error) {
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
	if _, err := configService.CreateAgent(ctx, 23, service.SupplyChainAgentCreateRequest{TenantID: 17, Name: "合成智能体"}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing reason must be rejected, got %v", err)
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
	if err := configService.DeleteAgent(ctx, 23, service.SupplyChainAgentDeleteRequest{TenantID: 17, AgentID: 101, ExpectedVersion: 3, Reason: "   "}); !errors.Is(err, service.ErrSupplyChainConfigInvalid) {
		t.Fatalf("missing reason must be rejected, got %v", err)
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
