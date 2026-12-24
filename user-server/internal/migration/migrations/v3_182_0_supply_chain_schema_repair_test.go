package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainSchemaRepairMigrationRepairsLegacyDatabase(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912182)
	for _, migration := range []interface{ Up(context.Context) error }{
		NewSupplyChainMigration(database),
		NewSupplyChainAccountGroupsMigration(database),
		NewSupplyChainMatchTaskStatesMigration(database),
	} {
		if err := migration.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`DROP TABLE IF EXISTS supply_chain_item_projections`,
		`DROP TABLE IF EXISTS supply_chain_customer_profile_projections`,
		`ALTER TABLE supply_chain_tasks DROP COLUMN IF EXISTS context_snapshot_json, DROP COLUMN IF EXISTS context_snapshot_hash, DROP COLUMN IF EXISTS context_message_count, DROP COLUMN IF EXISTS context_coverage, DROP COLUMN IF EXISTS context_truncated, DROP COLUMN IF EXISTS context_unprocessed, DROP COLUMN IF EXISTS context_start_at, DROP COLUMN IF EXISTS context_end_at`,
		`DROP INDEX IF EXISTS uq_supply_chain_notification_event`,
		`ALTER TABLE supply_chain_notification_events DROP COLUMN IF EXISTS channel`,
		`CREATE UNIQUE INDEX uq_supply_chain_notification_event ON supply_chain_notification_events (tenant_id, pair_id, channel_account_id)`,
		`ALTER TABLE supply_chain_projection_events DROP CONSTRAINT IF EXISTS ck_supply_chain_projection_event_status`,
		`ALTER TABLE supply_chain_projection_events ADD CONSTRAINT ck_supply_chain_projection_event_status CHECK (status IN ('pending', 'processed', 'failed'))`,
		`ALTER TABLE supply_chain_match_task_states DROP COLUMN IF EXISTS next_retry_at`,
		`DROP INDEX IF EXISTS idx_supply_chain_match_task_state_due`,
		`CREATE INDEX idx_supply_chain_match_task_state_due ON supply_chain_match_task_states (tenant_id, task_id, status)`,
		`ALTER TABLE supply_chain_match_task_states DROP CONSTRAINT IF EXISTS ck_supply_chain_match_task_state_status`,
		`ALTER TABLE supply_chain_match_task_states ADD CONSTRAINT ck_supply_chain_match_task_state_status CHECK (status IN ('completed', 'retryable'))`,
		`DROP INDEX IF EXISTS idx_supply_chain_group_snapshot_current`,
		`CREATE INDEX idx_supply_chain_group_snapshot_current ON supply_chain_account_group_snapshots (tenant_id, channel_account_id, group_version)`,
		`DROP INDEX IF EXISTS idx_supply_chain_task_item_item`,
		`CREATE UNIQUE INDEX uq_supply_chain_task_item_identity ON supply_chain_task_items (tenant_id, item_id)`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("prepare legacy schema: %v", err)
		}
	}
	repair := NewSupplyChainSchemaRepairMigration(database)
	for range 2 {
		if err := repair.Up(ctx); err != nil {
			t.Fatalf("repair migration failed: %v", err)
		}
	}
	for _, table := range []string{"supply_chain_item_projections", "supply_chain_customer_profile_projections"} {
		if !database.Migrator().HasTable(table) {
			t.Fatalf("missing projection table %s", table)
		}
	}
	for _, constraint := range []string{
		"fk_supply_chain_item_projection_item_tenant",
		"fk_supply_chain_item_projection_revision_tenant",
		"ck_supply_chain_item_projection_evidence_count",
	} {
		var exists bool
		if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = ? AND conrelid = 'supply_chain_item_projections'::regclass)`, constraint).Scan(&exists).Error; err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Fatalf("missing projection constraint %s", constraint)
		}
	}
	var contextColumnCount int
	if err := database.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_tasks' AND column_name IN ('context_snapshot_json', 'context_snapshot_hash', 'context_message_count', 'context_coverage', 'context_truncated', 'context_unprocessed', 'context_start_at', 'context_end_at')`).Scan(&contextColumnCount).Error; err != nil {
		t.Fatal(err)
	}
	if contextColumnCount != 8 {
		t.Fatalf("expected 8 task context columns, got %d", contextColumnCount)
	}
	var notificationChannelExists bool
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_notification_events' AND column_name = 'channel')`).Scan(&notificationChannelExists).Error; err != nil {
		t.Fatal(err)
	}
	if !notificationChannelExists {
		t.Fatal("notification channel column missing")
	}
	var matchRetryColumnExists bool
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_match_task_states' AND column_name = 'next_retry_at')`).Scan(&matchRetryColumnExists).Error; err != nil {
		t.Fatal(err)
	}
	if !matchRetryColumnExists {
		t.Fatal("match task next_retry_at column missing")
	}
	assertSupplyChainSchemaIndex := func(indexName, expectedFragment string) {
		var indexDefinition string
		if err := database.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?`, indexName).Scan(&indexDefinition).Error; err != nil {
			t.Fatal(err)
		}
		if indexDefinition == "" || !strings.Contains(indexDefinition, expectedFragment) {
			t.Fatalf("index %s definition %q missing %q", indexName, indexDefinition, expectedFragment)
		}
	}
	assertSupplyChainSchemaIndex("uq_supply_chain_notification_event", "(tenant_id, pair_id, channel_account_id, group_code)")
	assertSupplyChainSchemaIndex("idx_supply_chain_match_task_state_due", "(tenant_id, status, next_retry_at)")
	assertSupplyChainSchemaIndex("idx_supply_chain_group_snapshot_current", "(tenant_id, channel_account_id, group_version, identity_source)")
	assertSupplyChainSchemaIndex("idx_supply_chain_task_item_item", "(tenant_id, item_id)")
	var badTaskItemIndexExists bool
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'uq_supply_chain_task_item_identity')`).Scan(&badTaskItemIndexExists).Error; err != nil {
		t.Fatal(err)
	}
	if badTaskItemIndexExists {
		t.Fatal("legacy unique task item identity index still exists")
	}
	assertSupplyChainSchemaConstraint := func(table, constraintName, expectedFragment string) {
		var definition string
		if err := database.Raw(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = ? AND conrelid = ?::regclass`, constraintName, table).Scan(&definition).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(definition, expectedFragment) {
			t.Fatalf("constraint %s definition %q missing %q", constraintName, definition, expectedFragment)
		}
	}
	assertSupplyChainSchemaConstraint("supply_chain_match_task_states", "ck_supply_chain_match_task_state_status", "exhausted")
	assertSupplyChainSchemaConstraint("supply_chain_projection_events", "ck_supply_chain_projection_event_status", "retryable_failed")
}
