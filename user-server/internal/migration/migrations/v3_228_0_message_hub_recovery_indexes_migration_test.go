package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestMessageHubRecoveryIndexesMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{})
	migrationInstance := NewMessageHubRecoveryIndexesMigration(database)
	if migrationInstance.Version() != "v3.228.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.228.0"); !ok || registered == nil {
		t.Fatalf("v3.228.0 not registered: %v", ok)
	}
	ctx := tenant.WithSystemScope(context.Background())
	if err := migrationInstance.Up(ctx); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	indexes := []string{
		"idx_message_hub_lead_recovery_window",
		"idx_lead_receipts_recovery_pending",
		"idx_lead_cycles_recovery_active",
		"idx_message_hub_group_thread_scope",
		"idx_message_hub_inbox_latest",
	}
	for _, index := range indexes {
		var count int64
		if err := database.WithContext(ctx).Raw("SELECT COUNT(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", index).Scan(&count).Error; err != nil {
			t.Fatalf("query index %s: %v", index, err)
		}
		if count != 1 {
			t.Fatalf("index %s count = %d", index, count)
		}
	}
	if err := migrationInstance.Down(ctx); err != nil {
		t.Fatalf("migration down: %v", err)
	}
	for _, index := range indexes {
		var count int64
		if err := database.WithContext(ctx).Raw("SELECT COUNT(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", index).Scan(&count).Error; err != nil {
			t.Fatalf("query index %s after down: %v", index, err)
		}
		if count != 0 {
			t.Fatalf("index %s still present after down", index)
		}
	}
}
