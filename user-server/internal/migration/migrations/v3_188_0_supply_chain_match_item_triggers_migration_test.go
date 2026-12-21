package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainMatchItemTriggersMigrationSchemaAndIdempotency(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantID := uint(912188)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := NewSupplyChainMigration(database).Up(tenant.WithSystemScope(ctx)); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainMatchItemTriggersMigration(database)
	for attempt := range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatalf("migration Up attempt %d: %v", attempt+1, err)
		}
	}
	for _, columnName := range []string{
		"id", "tenant_id", "item_id", "item_revision", "status", "attempts",
		"failure_code", "next_retry_at", "created_at", "updated_at",
	} {
		var exists bool
		if err := database.Raw(
			`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_match_item_triggers' AND column_name = ?)`,
			columnName,
		).Scan(&exists).Error; err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Fatalf("trigger column missing: %s", columnName)
		}
	}
	var uniqueIndexDefinition string
	if err := database.Raw(
		`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'uq_supply_chain_match_item_trigger'`,
	).Scan(&uniqueIndexDefinition).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(uniqueIndexDefinition, "UNIQUE INDEX") ||
		!strings.Contains(uniqueIndexDefinition, "(tenant_id, item_id)") {
		t.Fatalf("trigger unique index definition mismatch: %q", uniqueIndexDefinition)
	}
	var dueIndexDefinition string
	if err := database.Raw(
		`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_supply_chain_match_item_trigger_due'`,
	).Scan(&dueIndexDefinition).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dueIndexDefinition, "(tenant_id, status, next_retry_at, id)") {
		t.Fatalf("trigger due index definition mismatch: %q", dueIndexDefinition)
	}
	var constraintDefinition string
	if err := database.Raw(
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'ck_supply_chain_match_item_trigger_status' AND conrelid = 'supply_chain_match_item_triggers'::regclass`,
	).Scan(&constraintDefinition).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"pending", "retryable", "completed", "exhausted"} {
		if !strings.Contains(constraintDefinition, "'"+status+"'") {
			t.Fatalf("trigger status constraint %q missing %s", constraintDefinition, status)
		}
	}
	valid := model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: "migration-trigger-item", ItemRevision: 1,
		Status: model.SupplyChainMatchItemTriggerStatusPending,
	}
	if err := database.WithContext(ctx).Create(&valid).Error; err != nil {
		t.Fatalf("valid trigger row must persist: %v", err)
	}
	duplicate := model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: valid.ItemID, ItemRevision: 2,
		Status: model.SupplyChainMatchItemTriggerStatusPending,
	}
	if err := database.WithContext(ctx).Create(&duplicate).Error; err == nil {
		t.Fatal("duplicate tenant item trigger must be rejected")
	}
	invalidStatus := model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: "migration-trigger-invalid-status", ItemRevision: 1,
		Status: "running",
	}
	if err := database.WithContext(ctx).Create(&invalidStatus).Error; err == nil {
		t.Fatal("invalid trigger status must be rejected")
	}
}
