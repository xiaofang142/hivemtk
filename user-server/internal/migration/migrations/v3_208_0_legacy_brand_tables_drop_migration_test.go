package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyBrandTablesDropMigrationDropsAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t)
	for _, table := range legacyBrandTablesDropTargets {
		if err := database.Exec("CREATE TABLE IF NOT EXISTS " + quoteIdent(table) + " (id BIGSERIAL PRIMARY KEY)").Error; err != nil {
			t.Fatalf("create legacy table %s: %v", table, err)
		}
	}
	if err := database.Exec(`CREATE TYPE channel_type_enum AS ENUM ('telegram')`).Error; err != nil {
		t.Fatalf("create legacy enum: %v", err)
	}
	if err := database.Exec(`CREATE TABLE IF NOT EXISTS channel_migration_audits (
		id BIGSERIAL PRIMARY KEY,
		migration_version VARCHAR(32) NOT NULL,
		artifact_kind VARCHAR(64) NOT NULL,
		artifact_name VARCHAR(255) NOT NULL,
		details JSONB NOT NULL DEFAULT '{}'::jsonb,
		recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`).Error; err != nil {
		t.Fatalf("create migration audit table: %v", err)
	}
	if err := database.Exec(`INSERT INTO channel_migration_audits (migration_version, artifact_kind, artifact_name) VALUES ('v3.204.0', 'table', 'community_groups')`).Error; err != nil {
		t.Fatalf("seed migration audit: %v", err)
	}
	m := NewLegacyBrandTablesDropMigration(database)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up second run: %v", err)
	}
	for _, table := range legacyBrandTablesDropTargets {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy table %s remains after migration", table)
		}
	}
	var enumCount int64
	if err := database.Raw(`SELECT count(*) FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = 'public' AND t.typname = 'channel_type_enum'`).Scan(&enumCount).Error; err != nil {
		t.Fatalf("query enum count: %v", err)
	}
	if enumCount != 0 {
		t.Fatalf("legacy enum remains, count=%d", enumCount)
	}
	var auditCount int64
	if err := database.Raw(`SELECT count(*) FROM channel_migration_audits WHERE artifact_name = 'community_groups'`).Scan(&auditCount).Error; err != nil {
		t.Fatalf("query audit count: %v", err)
	}
	if auditCount != 0 {
		t.Fatalf("legacy audit rows remain, count=%d", auditCount)
	}
	if err := (*LegacyBrandTablesDropMigration)(nil).Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewLegacyBrandTablesDropMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewLegacyBrandTablesDropMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(legacyBrandTablesDropVersion)
	if !ok {
		t.Fatalf("%s must be registered", legacyBrandTablesDropVersion)
	}
	if registered.Version() != legacyBrandTablesDropVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %#v", registered)
	}
}
