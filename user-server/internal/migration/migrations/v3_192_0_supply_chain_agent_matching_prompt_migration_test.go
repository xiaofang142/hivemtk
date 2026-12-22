package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainAgentMatchingPromptMigrationIsIdempotentAndRegistered(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantID := uint(912192)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := NewSupplyChainMigration(database).Up(tenant.WithSystemScope(ctx)); err != nil {
		t.Fatal(err)
	}
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "matching-prompt-migration-agent", Status: model.SupplyChainStatusActive, Version: 1}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	revision := model.SupplyChainAgentRevision{
		TenantID: tenantID, AgentID: agent.ID, Version: 1, Name: agent.Name,
		Status: agent.Status, BusinessPrompt: "保留抽取提示词",
	}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"supply_chain_agents", "supply_chain_agent_revisions"} {
		if err := database.Exec("ALTER TABLE " + table + " DROP COLUMN IF EXISTS matching_prompt").Error; err != nil {
			t.Fatal(err)
		}
	}
	migrationInstance := NewSupplyChainAgentMatchingPromptMigration(database)
	for range 2 {
		if err := migrationInstance.Up(ctx); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}
	type columnDefinition struct {
		TableName     string
		ColumnName    string
		DataType      string
		IsNullable    string
		ColumnDefault *string
	}
	var columns []columnDefinition
	if err := database.Raw(`SELECT table_name, column_name, data_type, is_nullable, column_default
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name IN ('supply_chain_agents', 'supply_chain_agent_revisions')
		AND column_name = 'matching_prompt' ORDER BY table_name`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if len(columns) != 2 {
		t.Fatalf("matching_prompt columns missing: %+v", columns)
	}
	for _, column := range columns {
		if column.DataType != "text" || column.IsNullable != "NO" || column.ColumnDefault == nil || !strings.Contains(*column.ColumnDefault, "''") {
			t.Fatalf("matching_prompt column definition invalid: %+v", column)
		}
	}
	var migratedAgent model.SupplyChainAgent
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, agent.ID).First(&migratedAgent).Error; err != nil {
		t.Fatal(err)
	}
	if migratedAgent.MatchingPrompt != "" || migratedAgent.SystemPrompt != "" {
		t.Fatalf("existing agent matching prompt default mismatch: %+v", migratedAgent)
	}
	var migratedRevision model.SupplyChainAgentRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND agent_id = ? AND version = ?", tenantID, agent.ID, 1).First(&migratedRevision).Error; err != nil {
		t.Fatal(err)
	}
	if migratedRevision.MatchingPrompt != "" || migratedRevision.BusinessPrompt != "保留抽取提示词" {
		t.Fatalf("existing revision matching prompt default mismatch: %+v", migratedRevision)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainAgent{}).Where("tenant_id = ? AND id = ?", tenantID, agent.ID).Update("matching_prompt", "排序偏好").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainAgentRevision{}).Where("tenant_id = ? AND agent_id = ? AND version = ?", tenantID, agent.ID, 1).Update("matching_prompt", "修订排序偏好").Error; err != nil {
		t.Fatal(err)
	}
	var nilMigration *SupplyChainAgentMatchingPromptMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewSupplyChainAgentMatchingPromptMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewSupplyChainAgentMatchingPromptMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	if err := migrationInstance.Down(ctx); err != nil {
		t.Fatalf("Down must be a no-op: %v", err)
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.192.0")
	if _, matches := registered.(*SupplyChainAgentMatchingPromptMigration); !ok || !matches {
		t.Fatalf("v3.192.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.192.0" || strings.TrimSpace(registered.Name()) == "" || strings.TrimSpace(registered.Description()) == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
