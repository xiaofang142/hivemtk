package migrations

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/testutil"
)

func indexNamesForTables(t *testing.T, database *gorm.DB) map[string]bool {
	t.Helper()
	var names []string
	if err := database.Raw(`SELECT indexname FROM pg_indexes WHERE schemaname = current_schema()`).Scan(&names).Error; err != nil {
		t.Fatalf("query index names: %v", err)
	}
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

func TestChannelGroupLegacyCleanupMigration(t *testing.T) {
	database := testutil.NewTestDB(t)
	migrationInstance := NewChannelGroupLegacyCleanupMigration(database)
	if migrationInstance.Version() != "v3.221.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	if migrationInstance.Down(context.Background()) != nil {
		t.Fatal("Down must be no-op nil")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.221.0"); !ok || registered == nil {
		t.Fatalf("v3.221.0 not registered: %v", ok)
	}

	fixtureTables := []string{
		"msg_hourly_summary", "inbox_assignments", "after_sales", "channel_accounts",
		"external_customers", "external_orders", "external_products",
		"inbox_conversations", "integration_accounts", "integration_templates",
		"message_hub", "reach_delayed_outbound", "sync_logs", "user_blacklist", "webhook_events",
		"channel_migration_audits", "_zombie_backup_1207",
	}
	fixtureTables = append(fixtureTables, channelGroupLegacyCleanupTables...)
	dropFixtures := func() {
		for _, table := range fixtureTables {
			_ = database.Exec("DROP TABLE IF EXISTS " + quoteIdent(table) + " CASCADE").Error
		}
	}
	dropFixtures()
	t.Cleanup(dropFixtures)
	legacyDDL := []string{
		`CREATE TABLE msg_hourly_summary (
			tenant_id bigint NOT NULL DEFAULT 1,
			hour_bucket timestamptz NOT NULL,
			merchant_id bigint NOT NULL DEFAULT 0,
			platform varchar(30) NOT NULL DEFAULT '',
			session_count bigint NOT NULL DEFAULT 0,
			ai_count bigint NOT NULL DEFAULT 0,
			human_count bigint NOT NULL DEFAULT 0,
			message_count bigint NOT NULL DEFAULT 0,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE UNIQUE INDEX uni_mhs_bucket_dim ON msg_hourly_summary (tenant_id, hour_bucket, merchant_id, platform)`,
		`CREATE TABLE message_hub_account_fix_bak (id int)`,
		`CREATE TABLE tenant_edition_settings (tenant_id int)`,
		`CREATE TABLE tenant_modules_bak_20261030 (tenant_id int)`,
		`CREATE TABLE _zombie_backup_1207 (cycle_id int)`,
		`CREATE TABLE unified_messages (tenant_id int, platform varchar(30))`,
		`CREATE TABLE unified_replies (tenant_id int, platform varchar(30))`,
		`CREATE TABLE platform_accounts (id int, tenant_id int, group_code varchar(30))`,
		`INSERT INTO platform_accounts (id, tenant_id, group_code) VALUES (1, 27, 'sagex')`,
		`CREATE TABLE after_sales (id bigint, tenant_id bigint, group_code varchar(64))`,
		`CREATE INDEX idx_after_sales_platform ON after_sales (group_code)`,
		`CREATE TABLE external_orders (id bigint, tenant_id bigint, group_code varchar(64), order_id varchar(100))`,
		`CREATE INDEX idx_external_orders_platform ON external_orders (group_code)`,
		`CREATE UNIQUE INDEX uq_external_orders_platform_order_id ON external_orders (tenant_id, group_code, order_id)`,
		`CREATE TABLE message_hub (id bigint, group_code varchar(64))`,
		`CREATE INDEX idx_message_hub_platform ON message_hub (group_code)`,
		`CREATE TABLE inbox_assignments (id bigint PRIMARY KEY, tenant_id bigint, platform varchar(30))`,
		`INSERT INTO inbox_assignments (id, tenant_id, platform) VALUES (1, 9, 'douyin'), (2, 9, 'wecomcs')`,
	}
	for _, stmt := range legacyDDL {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("legacy ddl %q: %v", stmt, err)
		}
	}
	for _, target := range channelGroupLegacyIndexRenames {
		if !database.Migrator().HasTable(target.table) {
			if err := database.Exec(`CREATE TABLE ` + target.table + ` (id bigint, tenant_id bigint, group_code varchar(64), external_id varchar(100), order_id varchar(100))`).Error; err != nil {
				t.Fatalf("create fixture table %s: %v", target.table, err)
			}
		}
		kind := "INDEX"
		if target.unique {
			kind = "UNIQUE INDEX"
		}
		if err := database.Exec(`CREATE ` + kind + ` IF NOT EXISTS ` + target.legacyName + ` ON ` + target.table + ` (` + target.columns + `)`).Error; err != nil {
			t.Fatalf("create legacy index %s: %v", target.legacyName, err)
		}
	}
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	rows := []struct {
		tenant     uint
		bucket     time.Time
		group      string
		s, a, h, m int64
	}{
		{1, base, "douyin", 1, 2, 3, 4},
		{1, base, "personal_wx", 2, 1, 0, 5},
		{1, base, "feishu", 1, 1, 1, 1},
		{2, base.Add(2 * time.Hour), "bilibili", 3, 4, 5, 9},
	}
	for _, row := range rows {
		if err := database.Exec(`INSERT INTO msg_hourly_summary
			(tenant_id, hour_bucket, merchant_id, platform, session_count, ai_count, human_count, message_count, updated_at)
			VALUES (?, ?, 0, ?, ?, ?, ?, ?, ?)`,
			row.tenant, row.bucket, row.group, row.s, row.a, row.h, row.m, base.Add(time.Minute)).Error; err != nil {
			t.Fatalf("seed legacy summary: %v", err)
		}
	}

	for range 2 {
		if err := migrationInstance.Up(context.Background()); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}
	if channelGroupTableHasColumn(database, "msg_hourly_summary", "platform") {
		t.Fatal("msg_hourly_summary.platform must be dropped")
	}
	if !channelGroupTableHasColumn(database, "msg_hourly_summary", "group_code") {
		t.Fatal("msg_hourly_summary.group_code must exist")
	}
	var got []struct {
		TenantID   uint
		GroupCode  string
		SessionSum int64
		AiSum      int64
		HumanSum   int64
		MessageSum int64
	}
	if err := database.Raw(`SELECT tenant_id, group_code,
		session_count AS session_sum, ai_count AS ai_sum, human_count AS human_sum, message_count AS message_sum
		FROM msg_hourly_summary ORDER BY tenant_id, hour_bucket, group_code`).Scan(&got).Error; err != nil {
		t.Fatalf("query canonical summary: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 merged rows, got %+v", got)
	}
	if got[0].TenantID != 1 || got[0].GroupCode != "feishu" || got[0].MessageSum != 1 {
		t.Fatalf("canonical feishu row mismatch: %+v", got[0])
	}
	if got[1].TenantID != 1 || got[1].GroupCode != "sagex" || got[1].SessionSum != 3 || got[1].AiSum != 3 || got[1].HumanSum != 3 || got[1].MessageSum != 9 {
		t.Fatalf("legacy alias rows were not merged to canonical sagex: %+v", got[1])
	}
	if got[2].TenantID != 2 || got[2].GroupCode != "sagex" || got[2].MessageSum != 9 {
		t.Fatalf("bilibili alias row mismatch: %+v", got[2])
	}
	var uniqueCols string
	if err := database.Raw(`SELECT string_agg(a.attname, ',' ORDER BY array_position(i.indkey, a.attnum))
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE c.relname = 'uni_mhs_bucket_dim'`).Scan(&uniqueCols).Error; err != nil {
		t.Fatalf("query unique index columns: %v", err)
	}
	if uniqueCols != "tenant_id,hour_bucket,merchant_id,group_code" {
		t.Fatalf("unique index columns = %q", uniqueCols)
	}
	if channelGroupTableHasColumn(database, "inbox_assignments", "platform") {
		t.Fatal("inbox_assignments.platform must be dropped")
	}
	var assignmentGroups []string
	if err := database.Raw(`SELECT group_code FROM inbox_assignments ORDER BY id`).Scan(&assignmentGroups).Error; err != nil {
		t.Fatalf("query inbox assignment groups: %v", err)
	}
	if len(assignmentGroups) != 2 || assignmentGroups[0] != "sagex" || assignmentGroups[1] != "wecomcs" {
		t.Fatalf("inbox assignment groups = %v", assignmentGroups)
	}
	for _, table := range channelGroupLegacyCleanupTables {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy table %s still exists", table)
		}
	}
	indexNames := indexNamesForTables(t, database)
	for _, target := range channelGroupLegacyIndexRenames {
		if indexNames[target.legacyName] {
			t.Fatalf("legacy index %s still exists", target.legacyName)
		}
		if !indexNames[target.canonical] {
			t.Fatalf("canonical index %s missing", target.canonical)
		}
	}
	if err := database.Exec(`INSERT INTO external_orders (id, tenant_id, group_code, order_id) VALUES (1, 1, 'sagex', 'o-1')`).Error; err != nil {
		t.Fatalf("insert first external order: %v", err)
	}
	if err := database.Exec(`INSERT INTO external_orders (id, tenant_id, group_code, order_id) VALUES (2, 1, 'feishu', 'o-1')`).Error; err != nil {
		t.Fatalf("canonical unique index must scope by group_code: %v", err)
	}
	if err := database.Exec(`INSERT INTO external_orders (id, tenant_id, group_code, order_id) VALUES (3, 1, 'sagex', 'o-1')`).Error; err == nil || !strings.Contains(err.Error(), "duplicate key") {
		t.Fatalf("canonical unique index must reject duplicate group_code/order_id, err=%v", err)
	}
}
