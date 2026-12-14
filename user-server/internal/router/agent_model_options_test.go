package router

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLLMRoutes_AgentModelsIncludeSharedWithoutExposingProviderSettings(t *testing.T) {
	db := testutil.NewTestDB(t, &model.LLMProvider{}, &model.TelegramAccount{}, &model.TenantSubscriptionMirror{})
	tenant.SetMode(tenant.ModeOn)
	previous := app.GetGlobalDispatcher()
	t.Cleanup(func() {
		app.SetGlobalDispatcher(previous)
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	for _, provider := range dispatcher.GetAllProviders() {
		dispatcher.RemoveProvider(provider.Name)
	}
	for _, provider := range []llm.ProviderConfig{
		{Name: "default", TenantID: tenant.DefaultTenantID, Model: "shared", Enabled: true, DisplayName: "private settings"},
		{Name: "duplicate", TenantID: tenant.DefaultTenantID, Model: " shared ", Enabled: true},
		{Name: "builtin", Model: "builtin-model", Enabled: true},
		{Name: "disabled", Model: "disabled-model"},
		{Name: "invalid", Model: "invalid-model", Enabled: true, KeyInvalid: true},
		{Name: "blank", Model: "  ", Enabled: true},
		{Name: "private-b", TenantID: llmRtTenantB, Model: "private-model", Enabled: true},
	} {
		dispatcher.AddProvider(provider)
	}
	app.SetGlobalDispatcher(dispatcher)
	engine := a16Engine(t, db)
	if managed := llmRtFetch(t, engine, "/api/llm/models", a16Token(t, llmRtTenantA)); managed.Code != 0 || len(managed.Data) != 0 {
		t.Fatalf("租户无自建服务商时管理列表应为空，实际 %v", managed)
	}
	for _, test := range []struct {
		tenantID uint
		models   []string
	}{
		{llmRtTenantA, []string{"builtin-model", "shared"}},
		{llmRtTenantB, []string{"builtin-model", "private-model", "shared"}},
	} {
		status, body := a16Get(t, engine, "/api/llm/models?purpose=agent", a16Token(t, test.tenantID))
		var result struct {
			Code int              `json:"code"`
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &result); err != nil || status != http.StatusOK || result.Code != 0 {
			t.Fatalf("租户 %d 查询模型失败，HTTP %d，%s", test.tenantID, status, body)
		}
		var expected []map[string]any
		for _, modelID := range test.models {
			expected = append(expected, map[string]any{"model": modelID, "enabled": true})
		}
		if !reflect.DeepEqual(result.Data, expected) {
			t.Errorf("租户 %d 模型选项应为 %v，实际 %v", test.tenantID, expected, result.Data)
		}
	}
}
