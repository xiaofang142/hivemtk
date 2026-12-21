package repository_test

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainTaskRepository_LoadSupplyChainAgentSystemPromptPrefersRevisionAndFallsBack(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SupplyChainAgent{}, &model.SupplyChainAgentRevision{})
	ctx := tenant.WithTenantID(context.Background(), 87)
	repo := repository.NewSupplyChainTaskWorkerRepositoryWithDB(database)
	agent := model.SupplyChainAgent{
		TenantID: 87, Name: "prompt-agent", Status: model.SupplyChainStatusActive, Version: 1, SystemPrompt: " 主表提示 ",
	}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	prompt, err := repo.LoadSupplyChainAgentSystemPrompt(ctx, 87, agent.ID, 1)
	if err != nil || prompt != "主表提示" {
		t.Fatalf("agent fallback prompt mismatch: %q err=%v", prompt, err)
	}
	revision := model.SupplyChainAgentRevision{
		TenantID: 87, AgentID: agent.ID, Version: 1, Name: "prompt-agent", Status: model.SupplyChainStatusActive, BusinessPrompt: " 修订提示 ",
	}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatal(err)
	}
	prompt, err = repo.LoadSupplyChainAgentSystemPrompt(ctx, 87, agent.ID, 1)
	if err != nil || prompt != "修订提示" {
		t.Fatalf("revision prompt must take precedence: %q err=%v", prompt, err)
	}
	for _, tc := range []struct {
		tenantID uint
		agentID  uint64
		agentVer uint
	}{
		{87, agent.ID, 2},
		{87, 0, 1},
		{87, agent.ID, 0},
		{88, agent.ID, 1},
	} {
		prompt, err := repo.LoadSupplyChainAgentSystemPrompt(ctx, tc.tenantID, tc.agentID, tc.agentVer)
		if err != nil || prompt != "" {
			t.Fatalf("missing/invalid prompt lookup must fail closed: tenant=%d agent=%d version=%d prompt=%q err=%v", tc.tenantID, tc.agentID, tc.agentVer, prompt, err)
		}
	}
}

func TestSupplyChainTaskRepository_LoadSupplyChainAgentRuntimeConfigPrefersRevisionAndFallsBack(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SupplyChainAgent{}, &model.SupplyChainAgentRevision{})
	ctx := tenant.WithTenantID(context.Background(), 87)
	repo := repository.NewSupplyChainTaskWorkerRepositoryWithDB(database)
	agent := model.SupplyChainAgent{
		TenantID: 87, Name: "runtime-config-agent", Status: model.SupplyChainStatusActive, Version: 1, SystemPrompt: " 主表提示 ",
	}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	fallback, err := repo.LoadSupplyChainAgentRuntimeConfig(ctx, 87, agent.ID, 1)
	if err != nil || fallback.SystemPrompt != "主表提示" || fallback.Description != "" || fallback.ExtractionModel != "" {
		t.Fatalf("agent fallback runtime config mismatch: %+v err=%v", fallback, err)
	}
	revision := model.SupplyChainAgentRevision{
		TenantID: 87, AgentID: agent.ID, Version: 1, Name: "runtime-config-agent", Status: model.SupplyChainStatusActive,
		Description: " 修订说明 ", ExtractionModel: " deepseek-chat ", BusinessPrompt: " 修订提示 ",
	}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatal(err)
	}
	runtimeConfig, err := repo.LoadSupplyChainAgentRuntimeConfig(ctx, 87, agent.ID, 1)
	if err != nil || runtimeConfig.SystemPrompt != "修订提示" || runtimeConfig.Description != "修订说明" || runtimeConfig.ExtractionModel != "deepseek-chat" {
		t.Fatalf("revision runtime config must take precedence: %+v err=%v", runtimeConfig, err)
	}
	for _, tc := range []struct {
		tenantID uint
		agentID  uint64
		agentVer uint
	}{
		{87, agent.ID, 2},
		{87, 0, 1},
		{87, agent.ID, 0},
		{88, agent.ID, 1},
	} {
		empty, err := repo.LoadSupplyChainAgentRuntimeConfig(ctx, tc.tenantID, tc.agentID, tc.agentVer)
		if err != nil || empty.SystemPrompt != "" || empty.Description != "" || empty.ExtractionModel != "" {
			t.Fatalf("missing/invalid runtime config must fail closed: tenant=%d agent=%d version=%d config=%+v err=%v", tc.tenantID, tc.agentID, tc.agentVer, empty, err)
		}
	}
}
