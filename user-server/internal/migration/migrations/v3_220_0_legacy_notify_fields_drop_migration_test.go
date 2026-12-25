package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyNotifyFieldsDropMigrationBackfillsAndDropsColumns(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.EmployeeNotifyPreference{})
	if database == nil {
		t.Fatal("测试库不可达")
	}
	ctx := context.Background()
	const tenantID uint = 92200
	cleanup := func() {
		_ = database.Exec("DELETE FROM system_users WHERE tenant_id = ?", tenantID).Error
		_ = database.Exec("DELETE FROM employee_notify_preferences WHERE tenant_id = ?", tenantID).Error
		for _, column := range []string{"wecom_user_id", "feishu_open_id", "telegram_chat_id"} {
			_ = database.Exec("ALTER TABLE system_users DROP COLUMN IF EXISTS " + quoteIdent(column)).Error
		}
		for _, column := range []string{"wecom_sender_id", "feishu_sender_id", "telegram_sender_id"} {
			_ = database.Exec("ALTER TABLE employee_notify_preferences DROP COLUMN IF EXISTS " + quoteIdent(column)).Error
		}
		_ = database.Exec("DELETE FROM channel_migration_audits WHERE artifact_name LIKE '%v3220%' OR artifact_name IN ('system_users.wecom_user_id', 'employee_notify_preferences.wecom_sender_id')").Error
	}
	cleanup()
	t.Cleanup(cleanup)
	for _, statement := range []string{
		"ALTER TABLE system_users ADD COLUMN IF NOT EXISTS wecom_user_id varchar(100) NOT NULL DEFAULT ''",
		"ALTER TABLE system_users ADD COLUMN IF NOT EXISTS feishu_open_id varchar(100) NOT NULL DEFAULT ''",
		"ALTER TABLE system_users ADD COLUMN IF NOT EXISTS telegram_chat_id varchar(128) NOT NULL DEFAULT ''",
		"ALTER TABLE employee_notify_preferences ADD COLUMN IF NOT EXISTS wecom_sender_id integer NOT NULL DEFAULT 0",
		"ALTER TABLE employee_notify_preferences ADD COLUMN IF NOT EXISTS feishu_sender_id integer NOT NULL DEFAULT 0",
		"ALTER TABLE employee_notify_preferences ADD COLUMN IF NOT EXISTS telegram_sender_id integer NOT NULL DEFAULT 0",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("add legacy notify column: %v", err)
		}
	}
	users := []model.SystemUser{
		{TenantID: tenantID, Username: "v3220-legacy", Password: "x"},
		{TenantID: tenantID, Username: "v3220-existing", Password: "x", NotifyIdentities: model.JSONMap{"wecom": "generic", "feishu": "ou_generic"}},
	}
	for i := range users {
		if err := database.Create(&users[i]).Error; err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	if err := database.Exec("UPDATE system_users SET wecom_user_id = ?, feishu_open_id = ?, telegram_chat_id = ? WHERE tenant_id = ? AND username = ?",
		"zhangsan", " ou_legacy ", " -1001 ", tenantID, "v3220-legacy").Error; err != nil {
		t.Fatalf("seed legacy identity: %v", err)
	}
	if err := database.Exec("UPDATE system_users SET wecom_user_id = ?, feishu_open_id = ?, telegram_chat_id = ? WHERE tenant_id = ? AND username = ?",
		"legacy-wecom", "legacy-feishu", "legacy-tg", tenantID, "v3220-existing").Error; err != nil {
		t.Fatalf("seed existing identity legacy values: %v", err)
	}
	preferences := []model.EmployeeNotifyPreference{
		{TenantID: tenantID, UserID: 1},
		{TenantID: tenantID, UserID: 2, SenderBindings: model.JSONUintMap{"wecom": 5}},
	}
	for i := range preferences {
		if err := database.Create(&preferences[i]).Error; err != nil {
			t.Fatalf("seed preference: %v", err)
		}
	}
	if err := database.Exec("UPDATE employee_notify_preferences SET wecom_sender_id = 4, feishu_sender_id = 7, telegram_sender_id = 2 WHERE tenant_id = ? AND user_id = 1", tenantID).Error; err != nil {
		t.Fatalf("seed legacy sender bindings: %v", err)
	}
	if err := database.Exec("UPDATE employee_notify_preferences SET wecom_sender_id = 4, feishu_sender_id = 7, telegram_sender_id = 2 WHERE tenant_id = ? AND user_id = 2", tenantID).Error; err != nil {
		t.Fatalf("seed existing sender bindings legacy values: %v", err)
	}
	if err := database.Exec(`CREATE TABLE IF NOT EXISTS channel_migration_audits (
		id BIGSERIAL PRIMARY KEY,
		migration_version VARCHAR(32) NOT NULL,
		artifact_kind VARCHAR(64) NOT NULL,
		artifact_name VARCHAR(255) NOT NULL,
		details JSONB NOT NULL DEFAULT '{}'::jsonb,
		recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_channel_migration_audit UNIQUE (migration_version, artifact_kind, artifact_name)
	)`).Error; err != nil {
		t.Fatalf("ensure audit table: %v", err)
	}
	if err := database.Exec("INSERT INTO channel_migration_audits (migration_version, artifact_kind, artifact_name) VALUES ('v3.999.0', 'pending_legacy_column', 'system_users.wecom_user_id'), ('v3.999.0', 'pending_legacy_column', 'employee_notify_preferences.wecom_sender_id'), ('v3.999.0', 'table', 'v3220-unrelated') ON CONFLICT DO NOTHING").Error; err != nil {
		t.Fatalf("seed audit rows: %v", err)
	}

	instance := NewLegacyNotifyFieldsDropMigration(database)
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("second Up: %v", err)
	}

	var legacyIdentities string
	if err := database.Raw("SELECT notify_identities::text FROM system_users WHERE tenant_id = ? AND username = ?", tenantID, "v3220-legacy").Scan(&legacyIdentities).Error; err != nil {
		t.Fatal(err)
	}
	if legacyIdentities != `{"wecom": "zhangsan", "feishu": "ou_legacy", "telegram": "-1001"}` {
		t.Fatalf("unexpected legacy identity backfill: %s", legacyIdentities)
	}
	var existingWeCom, existingFeishu, existingTelegram string
	if err := database.Raw("SELECT notify_identities->>'wecom', notify_identities->>'feishu', notify_identities->>'telegram' FROM system_users WHERE tenant_id = ? AND username = ?", tenantID, "v3220-existing").Row().Scan(&existingWeCom, &existingFeishu, &existingTelegram); err != nil {
		t.Fatal(err)
	}
	if existingWeCom != "generic" || existingFeishu != "ou_generic" || existingTelegram != "legacy-tg" {
		t.Fatalf("existing notification identities mismatch: wecom=%s feishu=%s telegram=%s", existingWeCom, existingFeishu, existingTelegram)
	}
	var legacySenders string
	if err := database.Raw("SELECT sender_bindings::text FROM employee_notify_preferences WHERE tenant_id = ? AND user_id = ?", tenantID, 1).Scan(&legacySenders).Error; err != nil {
		t.Fatal(err)
	}
	if legacySenders != `{"wecom": 4, "feishu": 7, "telegram": 2}` {
		t.Fatalf("unexpected legacy sender backfill: %s", legacySenders)
	}
	var existingWeComSender, existingFeishuSender, existingTelegramSender int
	if err := database.Raw("SELECT (sender_bindings->>'wecom')::int, (sender_bindings->>'feishu')::int, (sender_bindings->>'telegram')::int FROM employee_notify_preferences WHERE tenant_id = ? AND user_id = ?", tenantID, 2).Row().Scan(&existingWeComSender, &existingFeishuSender, &existingTelegramSender); err != nil {
		t.Fatal(err)
	}
	if existingWeComSender != 5 || existingFeishuSender != 7 || existingTelegramSender != 2 {
		t.Fatalf("existing sender bindings mismatch: wecom=%d feishu=%d telegram=%d", existingWeComSender, existingFeishuSender, existingTelegramSender)
	}
	for _, column := range legacyNotifyIdentityColumns {
		if database.Migrator().HasColumn("system_users", column.column) {
			t.Fatalf("system_users.%s must be dropped", column.column)
		}
	}
	for _, column := range legacyNotifySenderColumns {
		if database.Migrator().HasColumn("employee_notify_preferences", column.column) {
			t.Fatalf("employee_notify_preferences.%s must be dropped", column.column)
		}
	}
	var relatedAudits, unrelatedAudits int64
	if err := database.Raw("SELECT COUNT(*) FROM channel_migration_audits WHERE artifact_name IN ('system_users.wecom_user_id', 'employee_notify_preferences.wecom_sender_id')").Scan(&relatedAudits).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Raw("SELECT COUNT(*) FROM channel_migration_audits WHERE artifact_name = 'v3220-unrelated'").Scan(&unrelatedAudits).Error; err != nil {
		t.Fatal(err)
	}
	if relatedAudits != 0 || unrelatedAudits != 1 {
		t.Fatalf("migration audit cleanup mismatch: related=%d unrelated=%d", relatedAudits, unrelatedAudits)
	}

	tx := database.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	if err := tx.Exec("ALTER TABLE system_users RENAME TO system_users_v3220_absent").Error; err != nil {
		_ = tx.Rollback().Error
		t.Fatalf("rename system_users: %v", err)
	}
	if err := tx.Exec("ALTER TABLE employee_notify_preferences RENAME TO employee_notify_preferences_v3220_absent").Error; err != nil {
		_ = tx.Rollback().Error
		t.Fatalf("rename employee_notify_preferences: %v", err)
	}
	if err := NewLegacyNotifyFieldsDropMigration(tx).Up(ctx); err != nil {
		_ = tx.Rollback().Error
		t.Fatalf("missing-table Up must be a no-op: %v", err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback renamed tables: %v", err)
	}

	var nilMigration *LegacyNotifyFieldsDropMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewLegacyNotifyFieldsDropMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil db must fail closed")
	}
	if err := NewLegacyNotifyFieldsDropMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(legacyNotifyFieldsDropVersion)
	if _, matches := registered.(*LegacyNotifyFieldsDropMigration); !ok || !matches {
		t.Fatalf("v3.220.0 must be registered, exists=%t type=%T", ok, registered)
	}
	if registered.Version() != legacyNotifyFieldsDropVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
