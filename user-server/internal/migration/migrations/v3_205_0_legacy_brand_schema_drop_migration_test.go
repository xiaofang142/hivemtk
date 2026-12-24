package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyBrandSchemaDropMigrationDropsLegacySchemaAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelEventAudit{}, &model.ChannelInteraction{}, &model.IntegrationAccount{})
	ctx := context.Background()
	reset := func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channel_identify_codes`).Error
		_ = database.Exec(`DROP TABLE IF EXISTS personal_wechat_accounts`).Error
		_ = database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error
		_ = database.Exec(`DROP TYPE IF EXISTS platform_type_enum`).Error
		_ = database.Exec(`ALTER TABLE channel_event_audits DROP COLUMN IF EXISTS channel`).Error
		_ = database.Exec(`ALTER TABLE channel_interactions DROP COLUMN IF EXISTS channel`).Error
		_ = database.Exec(`DELETE FROM integration_accounts WHERE tenant_id = 77 AND platform = 'crm_xiaoshouyi'`).Error
	}
	if err := database.Exec(`ALTER TABLE integration_accounts ADD COLUMN IF NOT EXISTS platform varchar(64) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add legacy platform column: %v", err)
	}
	reset()
	t.Cleanup(func() {
		reset()
		_ = database.Exec(`ALTER TABLE integration_accounts DROP COLUMN IF EXISTS platform`).Error
	})

	if err := database.Exec(`ALTER TABLE channel_event_audits ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add legacy channel column to channel_event_audits: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_interactions ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add legacy channel column to channel_interactions: %v", err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS idx_channel_event_audit`).Error; err != nil {
		t.Fatalf("drop current event audit index: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX idx_channel_event_audit ON channel_event_audits (tenant_id, channel, account_id, channel_msg_id, event_type)`).Error; err != nil {
		t.Fatalf("create legacy event audit index: %v", err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS idx_interaction_identity`).Error; err != nil {
		t.Fatalf("drop current interaction index: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX idx_interaction_identity ON channel_interactions (tenant_id, channel, account_id, interaction_id)`).Error; err != nil {
		t.Fatalf("create legacy interaction index: %v", err)
	}
	if err := database.Exec(`INSERT INTO channel_event_audits
		(tenant_id, group_code, channel, account_id, channel_msg_id, event_type, sender_id)
		VALUES (77, '', 'xhs_web', 'acc-205', 'msg-205', 'message.deleted', 'sender-205')`).Error; err != nil {
		t.Fatalf("seed legacy event audit: %v", err)
	}
	if err := database.Exec(`INSERT INTO channel_interactions
		(tenant_id, group_code, channel, account_id, interaction_id, status)
		VALUES (77, '', 'douyin', 'acc-205', 'interaction-205', 'pending')`).Error; err != nil {
		t.Fatalf("seed legacy interaction: %v", err)
	}
	if err := database.Exec(`INSERT INTO integration_accounts (tenant_id, platform, group_code, account_name)
		VALUES (77, 'crm_xiaoshouyi', 'custom', 'legacy-integration')`).Error; err != nil {
		t.Fatalf("seed integration account: %v", err)
	}
	if err := database.Exec(`CREATE TABLE personal_wechat_accounts (id BIGSERIAL PRIMARY KEY)`).Error; err != nil {
		t.Fatalf("create personal_wechat_accounts: %v", err)
	}
	if err := database.Exec(`CREATE TABLE channel_identify_codes (id BIGSERIAL PRIMARY KEY)`).Error; err != nil {
		t.Fatalf("create channel_identify_codes: %v", err)
	}
	if err := database.Exec(`CREATE TYPE channel_type_enum AS ENUM ('telegram', 'wecom')`).Error; err != nil {
		t.Fatalf("create channel_type_enum: %v", err)
	}
	if err := database.Exec(`CREATE TYPE platform_type_enum AS ENUM ('telegram', 'douyin')`).Error; err != nil {
		t.Fatalf("create platform_type_enum: %v", err)
	}

	instance := NewLegacyBrandSchemaDropMigration(database)
	for range 2 {
		if err := instance.Up(ctx); err != nil {
			t.Fatalf("Up: %v", err)
		}
	}

	for _, table := range []string{"channel_event_audits", "channel_interactions"} {
		if database.Migrator().HasColumn(table, "channel") {
			t.Fatalf("%s.channel must be dropped", table)
		}
		if !database.Migrator().HasColumn(table, "group_code") {
			t.Fatalf("%s.group_code must be retained", table)
		}
	}
	var eventGroupCode, interactionGroupCode string
	if err := database.Raw(`SELECT group_code FROM channel_event_audits WHERE account_id = 'acc-205'`).Scan(&eventGroupCode).Error; err != nil {
		t.Fatalf("read event audit group_code: %v", err)
	}
	if eventGroupCode != "sagex" {
		t.Fatalf("event audit group_code=%q want sagex", eventGroupCode)
	}
	if err := database.Raw(`SELECT group_code FROM channel_interactions WHERE account_id = 'acc-205'`).Scan(&interactionGroupCode).Error; err != nil {
		t.Fatalf("read interaction group_code: %v", err)
	}
	if interactionGroupCode != "sagex" {
		t.Fatalf("interaction group_code=%q want sagex", interactionGroupCode)
	}
	for _, expectation := range []struct {
		table string
		index string
	}{
		{table: "channel_event_audits", index: "idx_channel_event_audit"},
		{table: "channel_interactions", index: "idx_interaction_identity"},
	} {
		var indexdef string
		if err := database.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename = ? AND indexname = ?`,
			expectation.table, expectation.index).Scan(&indexdef).Error; err != nil {
			t.Fatalf("read index %s: %v", expectation.index, err)
		}
		if !strings.Contains(indexdef, "(tenant_id, group_code") || strings.Contains(indexdef, ", channel,") {
			t.Fatalf("index %s must use group_code instead of channel: %s", expectation.index, indexdef)
		}
	}
	var integrationGroupCode string
	if err := database.Raw(`SELECT group_code FROM integration_accounts WHERE tenant_id = 77 AND platform = 'crm_xiaoshouyi'`).Scan(&integrationGroupCode).Error; err != nil {
		t.Fatalf("read integration group_code: %v", err)
	}
	if integrationGroupCode != "crm_xiaoshouyi" {
		t.Fatalf("integration group_code=%q want crm_xiaoshouyi", integrationGroupCode)
	}
	for _, table := range legacyBrandOrphanTables {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy orphan table %s must be dropped", table)
		}
	}
	for _, enumName := range channelLegacyEnumTypes {
		exists, err := channelEnumTypeExists(database, enumName)
		if err != nil {
			t.Fatalf("check enum %s: %v", enumName, err)
		}
		if exists {
			t.Fatalf("legacy enum type %s must be dropped", enumName)
		}
	}

	var nilMigration *LegacyBrandSchemaDropMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewLegacyBrandSchemaDropMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewLegacyBrandSchemaDropMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(legacyBrandSchemaDropVersion)
	if _, matches := registered.(*LegacyBrandSchemaDropMigration); !ok || !matches {
		t.Fatalf("v3.205.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != legacyBrandSchemaDropVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
