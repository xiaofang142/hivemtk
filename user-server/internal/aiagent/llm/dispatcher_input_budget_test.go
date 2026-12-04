package llm

import (
	"context"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestDispatcherInputBudgetUsesEligibleModelLimits(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	previousOverride := llmOverrideProvider
	SetLLMOverrideProvider(nil)
	t.Cleanup(func() { SetLLMOverrideProvider(previousOverride) })
	dispatcher := NewDispatcher(nil)
	for _, name := range dispatcher.GetEnabledProviderNames() {
		dispatcher.RemoveProvider(name)
	}
	dispatcher.AddProvider(ProviderConfig{Name: "primary", Model: "unknown", Enabled: true, ContextWindow: 10000, MaxInputTokens: 7000})
	dispatcher.AddProvider(ProviderConfig{Name: "backup", Enabled: true, ContextWindow: 8192, ProtocolInputLimit: 1300})
	dispatcher.AddProvider(ProviderConfig{Name: "other-tenant", Enabled: true, TenantID: 2, ContextWindow: 3000, MaxInputTokens: 256})
	dispatcher.AddProvider(ProviderConfig{Name: "disabled", Enabled: false, ContextWindow: 3000, MaxInputTokens: 256})
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLongSummary, Provider: "primary", Fallbacks: []string{"backup", "other-tenant", "disabled"}})
	ctx := tenant.WithTenantID(t.Context(), 1)
	request := DispatchRequest{Scenario: ScenarioLongSummary, MaxTokens: 2048, DisableThinking: true}
	budget, err := dispatcher.InputTokenBudget(ctx, request)
	if err != nil || budget != 1300 {
		t.Fatalf("budget=%d error=%v", budget, err)
	}
	dispatcher.RemoveProvider("backup")
	budget, err = dispatcher.InputTokenBudget(ctx, request)
	if err != nil || budget != 7000 {
		t.Fatalf("budget=%d error=%v", budget, err)
	}
	SetLLMOverrideProvider(func(context.Context) string {
		return `{"enabled":true,"base_url":"https://fixture.invalid/v1","model":"different-unknown-model"}`
	})
	dispatcher.RemoveProvider("disabled")
	budget, err = dispatcher.InputTokenBudget(ctx, request)
	if err != nil || budget != 5632 {
		t.Fatalf("overridden model must not inherit old limits: budget=%d error=%v", budget, err)
	}
	dispatcher.RemoveProvider("primary")
	if _, err = dispatcher.InputTokenBudget(ctx, request); err == nil {
		t.Fatal("missing eligible providers must fail closed")
	}
}
