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

func TestSupplyChainExtractionModelTraceMigrationIsIdempotentAndRegistered(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SupplyChainExtractionResult{})
	tenantID := uint(912193)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	systemCtx := tenant.WithSystemScope(ctx)
	existing := model.SupplyChainExtractionResult{TenantID: tenantID, TaskID: "task-trace-migration", ModelVersion: "synthetic-model-v1", ResultJSON: `{"buyers":[],"sellers":[]}`}
	if err := database.WithContext(systemCtx).Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"provider", "model", "requested_model", "model_fallback_reason"} {
		if err := database.WithContext(systemCtx).Exec("ALTER TABLE supply_chain_extraction_results DROP COLUMN IF EXISTS " + column).Error; err != nil {
			t.Fatal(err)
		}
	}
	migrationInstance := NewSupplyChainExtractionModelTraceMigration(database)
	for range 2 {
		if err := migrationInstance.Up(ctx); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}
	type columnDefinition struct {
		ColumnName    string
		DataType      string
		IsNullable    string
		ColumnDefault *string
	}
	var columns []columnDefinition
	if err := database.WithContext(systemCtx).Raw(`SELECT column_name, data_type, is_nullable, column_default
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'supply_chain_extraction_results'
		AND column_name IN ('provider', 'model', 'requested_model', 'model_fallback_reason')
		ORDER BY column_name`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if len(columns) != 4 {
		t.Fatalf("extraction trace columns missing: %+v", columns)
	}
	for _, column := range columns {
		if column.DataType != "character varying" || column.IsNullable != "NO" || column.ColumnDefault == nil || !strings.Contains(*column.ColumnDefault, "''") {
			t.Fatalf("extraction trace column definition invalid: %+v", column)
		}
	}
	var migrated model.SupplyChainExtractionResult
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND task_id = ?", tenantID, existing.TaskID).First(&migrated).Error; err != nil {
		t.Fatal(err)
	}
	if migrated.ModelVersion != "synthetic-model-v1" || migrated.Provider != "" || migrated.ActualModel != "" || migrated.RequestedModel != "" || migrated.ModelFallbackReason != "" {
		t.Fatalf("existing extraction result defaults mismatch: %+v", migrated)
	}
	updates := map[string]any{
		"provider": "merchant-sensenova-t18", "model": "sensenova-6.8-flash-lite",
		"requested_model": "qwen-plus", "model_fallback_reason": "requested_model_unavailable",
	}
	if err := database.WithContext(systemCtx).Model(&model.SupplyChainExtractionResult{}).
		Where("tenant_id = ? AND task_id = ?", tenantID, existing.TaskID).Updates(updates).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(systemCtx).Where("tenant_id = ? AND task_id = ?", tenantID, existing.TaskID).First(&migrated).Error; err != nil {
		t.Fatal(err)
	}
	if migrated.Provider != "merchant-sensenova-t18" || migrated.ActualModel != "sensenova-6.8-flash-lite" || migrated.RequestedModel != "qwen-plus" || migrated.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("extraction trace columns must persist values: %+v", migrated)
	}
	var nilMigration *SupplyChainExtractionModelTraceMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewSupplyChainExtractionModelTraceMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewSupplyChainExtractionModelTraceMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.193.0")
	if _, matches := registered.(*SupplyChainExtractionModelTraceMigration); !ok || !matches {
		t.Fatalf("v3.193.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.193.0" || strings.TrimSpace(registered.Name()) == "" || strings.TrimSpace(registered.Description()) == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
