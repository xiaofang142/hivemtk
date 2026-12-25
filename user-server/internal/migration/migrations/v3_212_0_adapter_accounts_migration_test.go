package migrations

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAdapterAccountsMigrationCopiesLegacyTablesAndDrops(t *testing.T) {
	database := testutil.NewTestDB(t)
	for _, table := range []string{"wecom_accounts", "telegram_accounts", "wechat_accounts", "feishu_accounts", "wecom_cs_accounts", "wecom_account_health"} {
		if err := database.Exec("DROP TABLE IF EXISTS " + table + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy table: %v", err)
		}
	}
	statements := []string{
		`CREATE TABLE wecom_accounts (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, corp_id varchar(100) NOT NULL,
			corp_secret varchar(200) NOT NULL, agent_id int, agent_secret varchar(200),
			access_token text, token_expires timestamptz, status int DEFAULT 1,
			login_state varchar(20) DEFAULT 'offline', friend_count int, group_count int,
			daily_msg_quota int DEFAULT 500, daily_msg_used int DEFAULT 0, quota_reset_at timestamptz,
			risk_level varchar(20) DEFAULT 'normal', risk_message text, weight int DEFAULT 100,
			last_sync_at timestamptz, last_active_at timestamptz, last_error_at timestamptz,
			last_error_msg text, total_sent bigint, total_received bigint, error_count int,
			callback_token varchar(100), encoding_aes_key varchar(200), webhook_enabled boolean,
			webhook_path varchar(512), ai_agent_enabled boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE telegram_accounts (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, owner_user_id bigint DEFAULT 0,
			account_name varchar(100), bot_token varchar(200), bot_username varchar(64),
			webhook_url varchar(500), webhook_secret varchar(200), webhook_enabled boolean,
			ai_agent_enabled boolean, last_sync_at timestamptz, last_error_at timestamptz,
			last_error_msg text, status int DEFAULT 1, polling_owner varchar(100),
			polling_heartbeat_at timestamptz, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE wechat_accounts (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, app_id varchar(64),
			app_secret varchar(128), original_id varchar(64), token varchar(64),
			encoding_aes_key varchar(64), agent_id varchar(36), status varchar(20),
			access_token varchar(512), token_expires_at timestamptz,
			created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE feishu_accounts (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, owner_user_id bigint DEFAULT 0,
			account_name varchar(100), app_id varchar(100), app_secret varchar(200),
			verification_token varchar(200), encrypt_key varchar(200), webhook_enabled boolean,
			ai_agent_enabled boolean, access_token text, token_expires timestamptz,
			last_sync_at timestamptz, last_error_at timestamptz, last_error_msg text,
			status int DEFAULT 1, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE wecom_cs_accounts (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_name varchar(100),
			corp_id varchar(100), secret varchar(200), open_kf_id varchar(100), token varchar(200),
			aes_key varchar(200), sync_cursor varchar(512), cursor_updated timestamptz,
			ai_agent_enabled boolean, status int DEFAULT 1, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE wecom_account_health (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint,
			platform varchar(30) DEFAULT 'wecom', health_score int, risk_level varchar(20),
			login_state varchar(20), quota_used int, quota_total int, quota_usage_rate decimal(5,2),
			success_rate decimal(5,2), error_count int, last_error varchar(500), metrics text,
			reported_at timestamptz, created_at timestamptz
		)`,
	}
	for _, statement := range statements {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("create legacy table: %v", err)
		}
	}
	seeds := []string{
		`INSERT INTO wecom_accounts (id, tenant_id, corp_id, corp_secret, agent_id, agent_secret, access_token, token_expires, status, login_state, daily_msg_quota, daily_msg_used, risk_level, webhook_enabled, callback_token, encoding_aes_key, created_at, updated_at)
		 VALUES (1, 7, 'ww-corp', 'corp-secret', 42, 'agent-secret', 'token', now() + interval '1 hour', 1, 'online', 800, 12, 'warning', true, 'cb', 'aes', now(), now())`,
		`INSERT INTO telegram_accounts (id, tenant_id, account_name, bot_token, bot_username, webhook_secret, webhook_enabled, ai_agent_enabled, status, polling_owner, created_at, updated_at)
		 VALUES (1, 7, 'tg-main', 'bot-token', 'mybot', 'secret', true, true, 1, 'worker-1', now(), now())`,
		`INSERT INTO wechat_accounts (id, tenant_id, app_id, app_secret, original_id, token, encoding_aes_key, agent_id, status, access_token, created_at, updated_at)
		 VALUES (1, 7, 'wx-app', 'wx-secret', 'gh_1', 'wx-token', 'wx-aes', 'agent-key', 'active', 'wx-access', now(), now())`,
		`INSERT INTO wechat_accounts (id, tenant_id, app_id, app_secret, status, created_at, updated_at)
		 VALUES (2, 7, 'wx-off', 'wx-secret', 'inactive', now(), now())`,
		`INSERT INTO feishu_accounts (id, tenant_id, owner_user_id, account_name, app_id, app_secret, verification_token, encrypt_key, webhook_enabled, ai_agent_enabled, access_token, token_expires, status, created_at, updated_at)
		 VALUES (1, 7, 9, 'feishu-main', 'cli_app', 'feishu-secret', 'verify', 'encrypt', true, false, 'feishu-token', now() + interval '1 hour', 1, now(), now())`,
		`INSERT INTO wecom_cs_accounts (id, tenant_id, account_name, corp_id, secret, open_kf_id, token, aes_key, sync_cursor, cursor_updated, ai_agent_enabled, status, created_at, updated_at)
		 VALUES (1, 7, 'support', 'ww-corp', 'cs-secret', 'kf-one', 'cb-token', 'aes-key', 'page-7', now(), true, 1, now(), now())`,
		`INSERT INTO wecom_account_health (id, tenant_id, account_id, platform, health_score, risk_level, login_state, quota_used, quota_total, quota_usage_rate, success_rate, error_count, last_error, metrics, reported_at, created_at)
		 VALUES (3, 7, 1, 'wecom', 85, 'warning', 'online', 100, 500, 20, 98, 2, 'err', '{"a":1}', now(), now())`,
	}
	for _, statement := range seeds {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("seed legacy data: %v", err)
		}
	}

	m := NewAdapterAccountsMigration(database)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up second run: %v", err)
	}
	for _, table := range []string{"wecom_accounts", "telegram_accounts", "wechat_accounts", "feishu_accounts", "wecom_cs_accounts", "wecom_account_health"} {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy table %s remains", table)
		}
	}
	var wecom model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "wecom", 1).First(&wecom).Error; err != nil {
		t.Fatalf("load wecom account: %v", err)
	}
	if wecom.CorpID != "ww-corp" || wecom.AgentID != 42 || wecom.AgentSecret != "agent-secret" || wecom.CorpSecret != "corp-secret" || wecom.DailyMsgQuota != 800 || wecom.DailyMsgUsed != 12 || wecom.CallbackToken != "cb" || wecom.EncodingAESKey != "aes" || !wecom.WebhookEnabled {
		t.Fatalf("wecom backfill mismatch: %+v", wecom)
	}
	if wecom.TokenExpires == nil || !wecom.TokenExpires.After(time.Now()) {
		t.Fatalf("wecom token expiry not preserved: %+v", wecom.TokenExpires)
	}
	var telegram model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "telegram", 1).First(&telegram).Error; err != nil {
		t.Fatalf("load telegram account: %v", err)
	}
	if telegram.BotToken != "bot-token" || telegram.BotUsername != "mybot" || telegram.WebhookSecret != "secret" || telegram.PollingOwner != "worker-1" {
		t.Fatalf("telegram backfill mismatch: %+v", telegram)
	}
	var wx model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "wechat_official", 1).First(&wx).Error; err != nil {
		t.Fatalf("load wechat account: %v", err)
	}
	if wx.AppID != "wx-app" || wx.AppSecret != "wx-secret" || wx.OriginalID != "gh_1" || wx.Token != "wx-token" || wx.EncodingAESKey != "wx-aes" || wx.AgentKey != "agent-key" || wx.Status != 1 || wx.LifecycleStatus != "active" {
		t.Fatalf("wechat backfill mismatch: %+v", wx)
	}
	var wxOff model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "wechat_official", 2).First(&wxOff).Error; err != nil {
		t.Fatalf("load wechat disabled account: %v", err)
	}
	if wxOff.Status != 0 || wxOff.LifecycleStatus != "inactive" {
		t.Fatalf("wechat inactive status mismatch: %+v", wxOff)
	}
	var wecomCS model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "wecomcs", 1).First(&wecomCS).Error; err != nil {
		t.Fatalf("load wecomcs account: %v", err)
	}
	if wecomCS.OpenKfID != "kf-one" || wecomCS.Secret != "cs-secret" || wecomCS.Token != "cb-token" || wecomCS.AESKey != "aes-key" || wecomCS.SyncCursor != "page-7" || wecomCS.CursorUpdated == nil || !wecomCS.AIAgentEnabled {
		t.Fatalf("wecomcs backfill mismatch: %+v", wecomCS)
	}
	var feishu model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "feishu", 1).First(&feishu).Error; err != nil {
		t.Fatalf("load feishu account: %v", err)
	}
	if feishu.AppID != "cli_app" || feishu.AppSecret != "feishu-secret" || feishu.VerificationToken != "verify" || feishu.EncryptKey != "encrypt" || feishu.OwnerUserID != 9 {
		t.Fatalf("feishu backfill mismatch: %+v", feishu)
	}
	var health model.AdapterAccountHealth
	if err := database.Where("id = ?", 3).First(&health).Error; err != nil {
		t.Fatalf("load health: %v", err)
	}
	if health.AccountID != 1 || health.GroupCode != "wecom" || health.HealthScore != 85 || health.RiskLevel != "warning" {
		t.Fatalf("health backfill mismatch: %+v", health)
	}
	if err := (*AdapterAccountsMigration)(nil).Up(ctx); err == nil {
		t.Fatal("nil migration must fail")
	}
	if err := NewAdapterAccountsMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil db must fail")
	}
	if err := NewAdapterAccountsMigration(database).Up(nil); err == nil {
		t.Fatal("nil ctx must fail")
	}
}

func TestAdapterAccountsMigrationFailsClosedOnAdapterAccountConflict(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.AdapterAccountHealth{})
	ctx := context.Background()
	for _, spec := range legacyAdapterAccountTables {
		if err := database.Exec("DROP TABLE IF EXISTS " + quoteIdent(spec.table) + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy table: %v", err)
		}
	}
	if err := database.Exec("DROP TABLE IF EXISTS wecom_account_health CASCADE").Error; err != nil {
		t.Fatalf("drop legacy health table: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Exec("DROP TABLE IF EXISTS telegram_accounts CASCADE").Error
	})
	if err := database.Exec(`CREATE TABLE telegram_accounts (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, owner_user_id bigint DEFAULT 0,
		account_name varchar(100), webhook_enabled boolean, ai_agent_enabled boolean,
		status int DEFAULT 1, created_at timestamptz, updated_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy telegram_accounts: %v", err)
	}
	if err := database.Exec(`INSERT INTO telegram_accounts (id, tenant_id, owner_user_id, account_name, status, created_at, updated_at)
		VALUES (1, 7, 0, 'legacy-tg', 1, now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy telegram account: %v", err)
	}
	existing := model.AdapterAccount{TenantID: 7, GroupCode: "telegram", ID: 1, AccountName: "existing-target", Status: 1}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatalf("seed conflicting target adapter account: %v", err)
	}

	m := NewAdapterAccountsMigration(database)
	err := m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "telegram_accounts") || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("conflicting migration must fail closed, got %v", err)
	}
	if !database.Migrator().HasTable("telegram_accounts") {
		t.Fatal("legacy telegram_accounts must be preserved on conflict")
	}
	var stored model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "telegram", 1).First(&stored).Error; err != nil {
		t.Fatalf("load preserved target row: %v", err)
	}
	if stored.AccountName != "existing-target" {
		t.Fatalf("existing target row overwritten: %+v", stored)
	}
	var count int64
	if err := database.Model(&model.AdapterAccount{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("target rows=%d err=%v want=1", count, err)
	}
	if err := database.Where("group_code = ? AND id = ?", "telegram", 1).Delete(&model.AdapterAccount{}).Error; err != nil {
		t.Fatalf("remove conflicting target row: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration after conflict removal: %v", err)
	}
	if database.Migrator().HasTable("telegram_accounts") {
		t.Fatal("legacy telegram_accounts must be dropped after successful migration")
	}
	if err := database.Where("group_code = ? AND id = ?", "telegram", 1).First(&stored).Error; err != nil {
		t.Fatalf("load migrated target row: %v", err)
	}
	if stored.AccountName != "legacy-tg" {
		t.Fatalf("migrated target row mismatch: %+v", stored)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("idempotent rerun without legacy table: %v", err)
	}
}

func TestAdapterAccountsMigrationFailsClosedOnAccountHealthConflict(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.AdapterAccountHealth{})
	ctx := context.Background()
	for _, spec := range legacyAdapterAccountTables {
		if err := database.Exec("DROP TABLE IF EXISTS " + quoteIdent(spec.table) + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy table: %v", err)
		}
	}
	if err := database.Exec("DROP TABLE IF EXISTS wecom_account_health CASCADE").Error; err != nil {
		t.Fatalf("drop legacy health table: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Exec("DROP TABLE IF EXISTS telegram_accounts CASCADE").Error
		_ = database.Exec("DROP TABLE IF EXISTS wecom_account_health CASCADE").Error
	})
	if err := database.Exec(`CREATE TABLE telegram_accounts (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, owner_user_id bigint DEFAULT 0,
		account_name varchar(100), webhook_enabled boolean, ai_agent_enabled boolean,
		status int DEFAULT 1, created_at timestamptz, updated_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy telegram_accounts: %v", err)
	}
	if err := database.Exec(`INSERT INTO telegram_accounts (id, tenant_id, owner_user_id, account_name, status, created_at, updated_at)
		VALUES (1, 7, 0, 'legacy-tg', 1, now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy telegram account: %v", err)
	}
	if err := database.Exec(`CREATE TABLE wecom_account_health (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint,
		platform varchar(30) DEFAULT 'wecom', health_score int, risk_level varchar(20),
		login_state varchar(20), quota_used int, quota_total int, quota_usage_rate decimal(5,2),
		success_rate decimal(5,2), error_count int, last_error varchar(500), metrics text,
		reported_at timestamptz, created_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy health table: %v", err)
	}
	if err := database.Exec(`INSERT INTO wecom_account_health (id, tenant_id, account_id, platform, health_score, risk_level, login_state, metrics, reported_at, created_at)
		VALUES (3, 7, 1, 'wecom', 85, 'warning', 'online', '{"a":1}', now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy health: %v", err)
	}
	existing := model.AdapterAccountHealth{
		ID: 3, TenantID: 7, AccountID: 55, GroupCode: "wecom", HealthScore: 99,
		RiskLevel: "critical", LoginState: "offline", Metrics: model.JSONMap{"existing": true}, ReportedAt: time.Now(),
	}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatalf("seed conflicting target health: %v", err)
	}

	m := NewAdapterAccountsMigration(database)
	err := m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "wecom_account_health") || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("conflicting health migration must fail closed, got %v", err)
	}
	if !database.Migrator().HasTable("wecom_account_health") {
		t.Fatal("legacy wecom_account_health must be preserved on conflict")
	}
	if !database.Migrator().HasTable("telegram_accounts") {
		t.Fatal("earlier legacy account migration must roll back on health conflict")
	}
	var telegramCount int64
	if err := database.Model(&model.AdapterAccount{}).Count(&telegramCount).Error; err != nil || telegramCount != 0 {
		t.Fatalf("rolled back adapter_accounts rows=%d err=%v want=0", telegramCount, err)
	}
	var storedHealth model.AdapterAccountHealth
	if err := database.Where("id = ?", 3).First(&storedHealth).Error; err != nil {
		t.Fatalf("load preserved target health: %v", err)
	}
	if storedHealth.AccountID != 55 || storedHealth.HealthScore != 99 || storedHealth.RiskLevel != "critical" {
		t.Fatalf("existing target health overwritten: %+v", storedHealth)
	}
	if err := database.Where("id = ?", 3).Delete(&model.AdapterAccountHealth{}).Error; err != nil {
		t.Fatalf("remove conflicting target health: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration after health conflict removal: %v", err)
	}
	if database.Migrator().HasTable("wecom_account_health") || database.Migrator().HasTable("telegram_accounts") {
		t.Fatal("legacy tables must be dropped after successful migration")
	}
	if err := database.Where("id = ?", 3).First(&storedHealth).Error; err != nil {
		t.Fatalf("load migrated health: %v", err)
	}
	if storedHealth.AccountID != 1 || storedHealth.HealthScore != 85 || storedHealth.GroupCode != "wecom" {
		t.Fatalf("migrated health mismatch: %+v", storedHealth)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("idempotent rerun without legacy tables: %v", err)
	}
}
