package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

func TestAgentModelsRequireTenantInMultiTenantMode(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	dispatcher.AddProvider(llm.ProviderConfig{Name: "shared", Model: "shared-model", Enabled: true})
	routing := NewLLMRoutingService(dispatcher, nil)
	if options := routing.ListAgentModels(context.Background()); options == nil || len(options) != 0 {
		t.Fatalf("缺少租户时应返回空数组，实际 %#v", options)
	}
	tenant.SetMode(tenant.ModeOff)
	for _, option := range routing.ListAgentModels(context.Background()) {
		if option.Model == "shared-model" {
			return
		}
	}
	t.Fatal("单租户模式应保留本地启用模型")
}
