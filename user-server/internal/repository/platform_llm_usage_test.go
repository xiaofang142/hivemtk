package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestPlatformLLMUsageRepository_UpsertProvidersPreservesLocalConfiguration(t *testing.T) {
	for _, scenario := range []struct {
		name            string
		existing        bool
		existingEnabled bool
		incomingEnabled bool
		wantEnabled     bool
	}{
		{name: "disabled_provider_stays_disabled", existing: true, incomingEnabled: true},
		{name: "enabled_provider_stays_enabled", existing: true, existingEnabled: true, wantEnabled: true},
		{name: "new_provider_uses_initial_state", incomingEnabled: true, wantEnabled: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			db := testutil.NewTestDB(t, &model.LLMProvider{})
			if db == nil {
				t.Fatal("PostgreSQL test database is required")
			}
			otherTenant := model.LLMProvider{
				TenantID: 912, Name: "platform-sync-provider", Model: "other-tenant-model", Enabled: false,
			}
			if err := db.Create(&otherTenant).Error; err != nil {
				t.Fatal(err)
			}
			if scenario.existing {
				existing := model.LLMProvider{
					TenantID: 911, Name: "platform-sync-provider", DisplayName: "Previous name", Model: "previous-model",
					BaseURL: "https://local.example.test/v1", APIKey: "local-credential", Enabled: scenario.existingEnabled,
					Source: model.LLMSourcePlatform, InputPricePer1kCents: 1, OutputPricePer1kCents: 2,
				}
				if err := db.Create(&existing).Error; err != nil {
					t.Fatal(err)
				}
			}
			incoming := model.LLMProvider{
				TenantID: 911, Name: "platform-sync-provider", DisplayName: "Current name", Model: "current-model",
				APIType: "openai", Vendor: "Discovery", Source: model.LLMSourcePlatform, PlanCode: "current-plan",
				Enabled: scenario.incomingEnabled, InputPricePer1kCents: 11, OutputPricePer1kCents: 22,
			}
			count, err := NewPlatformLLMUsageRepositoryWithDB(db).UpsertProviders(context.Background(), []model.LLMProvider{incoming})
			if err != nil || count != 1 {
				t.Fatalf("upsert count=%d, error=%v", count, err)
			}
			var stored model.LLMProvider
			if err := db.Where("tenant_id = ? AND name = ?", 911, incoming.Name).First(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Enabled != scenario.wantEnabled {
				t.Errorf("enabled=%t, want %t", stored.Enabled, scenario.wantEnabled)
			}
			if stored.DisplayName != incoming.DisplayName || stored.Model != incoming.Model || stored.APIType != incoming.APIType ||
				stored.Vendor != incoming.Vendor || stored.Source != incoming.Source || stored.PlanCode != incoming.PlanCode ||
				stored.InputPricePer1kCents != 11 || stored.OutputPricePer1kCents != 22 {
				t.Errorf("platform metadata and prices were not refreshed: %+v", stored)
			}
			if scenario.existing && (stored.APIKey != "local-credential" || stored.BaseURL != "https://local.example.test/v1") {
				t.Error("local credentials or endpoint changed")
			}
			var untouched model.LLMProvider
			if err := db.First(&untouched, otherTenant.ID).Error; err != nil {
				t.Fatal(err)
			}
			if untouched.Model != otherTenant.Model || untouched.Enabled != otherTenant.Enabled {
				t.Error("another tenant's provider changed")
			}
		})
	}
}
