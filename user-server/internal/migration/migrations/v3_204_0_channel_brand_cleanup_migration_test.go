package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelLegacyBrandCleanupMigrationCleansHistoryAndIsIdempotent(t *testing.T) {
	models := []any{
		&model.ChannelAccount{},
		&model.MessageHub{},
		&model.ChannelAgentBinding{},
		&model.BridgeAccount{},
		&model.PlatformChannelAccount{},
	}
	database := testutil.NewTestDB(t, models...)
	ctx := context.Background()
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		_ = database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error
		_ = database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error
		_ = database.Exec(`DROP TYPE IF EXISTS platform_type_enum`).Error
		_ = database.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id`).Error
		_ = database.Exec(`ALTER TABLE message_hub DROP COLUMN IF EXISTS platform`).Error
		_ = database.Exec(`ALTER TABLE channel_agent_bindings DROP COLUMN IF EXISTS channel_type`).Error
		_ = database.Exec(`ALTER TABLE bridge_accounts DROP COLUMN IF EXISTS channel`).Error
		_ = database.Exec(`ALTER TABLE platform_channel_accounts DROP COLUMN IF EXISTS platform`).Error
		testutil.ResetSchema(t, database, &model.MessageHub{}, &model.ChannelAgentBinding{})
	})
	for _, stmt := range []string{
		`ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS channel_id bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS platform varchar(32)`,
		`ALTER TABLE channel_agent_bindings ADD COLUMN IF NOT EXISTS channel_type varchar(32)`,
		`ALTER TABLE bridge_accounts ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`,
		`ALTER TABLE platform_channel_accounts ADD COLUMN IF NOT EXISTS platform varchar(32) NOT NULL DEFAULT ''`,
	} {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("add legacy columns: %v", err)
		}
	}
	if err := database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error; err != nil {
		t.Fatalf("reset channel_type_enum: %v", err)
	}
	if err := database.Exec(`DROP TYPE IF EXISTS platform_type_enum`).Error; err != nil {
		t.Fatalf("reset platform_type_enum: %v", err)
	}

	if err := database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE
	)`).Error; err != nil {
		t.Fatalf("create legacy channels table: %v", err)
	}
	if err := database.Exec(`INSERT INTO channels (id, tenant_id, name, code, type, enabled) VALUES
		(1, 0, '抖音', 'douyin', 'dm', true),
		(2, 0, 'Telegram', 'telegram', 'dm', true)`).Error; err != nil {
		t.Fatalf("seed legacy channels: %v", err)
	}
	douyinID := uint(1)
	accountOne := model.ChannelAccount{TenantID: 77, Name: "account-one", IdentifyCode: "cid-d-204-1", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	accountTwo := model.ChannelAccount{TenantID: 77, GroupCode: "wechat", Name: "account-two", IdentifyCode: "cid-d-204-2", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	for _, account := range []*model.ChannelAccount{&accountOne, &accountTwo} {
		if err := database.WithContext(ctx).Create(account).Error; err != nil {
			t.Fatalf("seed account %s: %v", account.Name, err)
		}
	}
	if err := database.Exec(`UPDATE channel_accounts SET channel_id = ?, group_code = '' WHERE id = ?`, douyinID, accountOne.ID).Error; err != nil {
		t.Fatalf("seed legacy account channel_id: %v", err)
	}
	messageOne := model.MessageHub{TenantID: 77, GroupCode: "xhs_web", MsgID: "msg-d-204-1", Direction: "inbound", AccountID: "m-account-1", ConversationID: "m-conv-1", Status: "pending", MsgType: "text"}
	messageTwo := model.MessageHub{TenantID: 77, GroupCode: "douyin", MsgID: "msg-d-204-2", Direction: "inbound", AccountID: "m-account-2", ConversationID: "m-conv-2", Status: "pending", MsgType: "text"}
	for _, message := range []*model.MessageHub{&messageOne, &messageTwo} {
		if err := database.WithContext(ctx).Create(message).Error; err != nil {
			t.Fatalf("seed message %s: %v", message.MsgID, err)
		}
	}
	if err := database.Exec(`UPDATE message_hub SET platform = 'xhs_web', group_code = '' WHERE id = ?`, messageOne.ID).Error; err != nil {
		t.Fatalf("reset message one: %v", err)
	}
	if err := database.Exec(`UPDATE message_hub SET platform = 'douyin', group_code = 'douyin' WHERE id = ?`, messageTwo.ID).Error; err != nil {
		t.Fatalf("reset message two: %v", err)
	}
	bridgeOne := model.BridgeAccount{TenantID: 77, GroupCode: "xhs_web", AccountID: "bridge-d-204-1", AccountName: "bridge-one"}
	bridgeTwo := model.BridgeAccount{TenantID: 77, GroupCode: "mystery_legacy", AccountID: "bridge-d-204-2", AccountName: "bridge-two"}
	for _, bridge := range []*model.BridgeAccount{&bridgeOne, &bridgeTwo} {
		if err := database.WithContext(ctx).Create(bridge).Error; err != nil {
			t.Fatalf("seed bridge %s: %v", bridge.AccountID, err)
		}
		legacyChannel := "xhs_web"
		if bridge.AccountID == "bridge-d-204-2" {
			legacyChannel = "mystery_legacy"
		}
		if err := database.Exec(`UPDATE bridge_accounts SET channel = ?, group_code = '' WHERE id = ?`, legacyChannel, bridge.ID).Error; err != nil {
			t.Fatalf("reset bridge %s group_code: %v", bridge.AccountID, err)
		}
	}
	binding := model.ChannelAgentBinding{TenantID: 77, GroupCode: "feishu", AccountID: "binding-d-204-1", AgentID: 9}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if err := database.Exec(`UPDATE channel_agent_bindings SET channel_type = 'feishu', group_code = '' WHERE id = ?`, binding.ID).Error; err != nil {
		t.Fatalf("reset binding group_code: %v", err)
	}
	mapping := model.PlatformChannelAccount{TenantID: 77, GroupCode: "wecom", PlatformAccountID: 11, ChannelAccountID: 12}
	if err := database.WithContext(ctx).Create(&mapping).Error; err != nil {
		t.Fatalf("seed mapping: %v", err)
	}
	if err := database.Exec(`UPDATE platform_channel_accounts SET platform = ?, group_code = '' WHERE tenant_id = ? AND platform_account_id = ?`, mapping.GroupCode, mapping.TenantID, mapping.PlatformAccountID).Error; err != nil {
		t.Fatalf("reset mapping group_code: %v", err)
	}

	if err := database.Exec(`CREATE TYPE channel_type_enum AS ENUM ('telegram', 'wecom', 'feishu', 'douyin', 'xhs_web')`).Error; err != nil {
		t.Fatalf("create channel_type_enum: %v", err)
	}
	if err := database.Exec(`CREATE TYPE platform_type_enum AS ENUM ('douyin', 'xhs_web', 'telegram')`).Error; err != nil {
		t.Fatalf("create platform_type_enum: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_agent_bindings ALTER COLUMN channel_type TYPE channel_type_enum USING channel_type::text::channel_type_enum`).Error; err != nil {
		t.Fatalf("convert channel_type enum column: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_agent_bindings ALTER COLUMN channel_type SET DEFAULT 'wecom'::channel_type_enum`).Error; err != nil {
		t.Fatalf("set channel_type enum default: %v", err)
	}
	if err := database.Exec(`ALTER TABLE message_hub ALTER COLUMN platform TYPE platform_type_enum USING platform::text::platform_type_enum`).Error; err != nil {
		t.Fatalf("convert platform enum column: %v", err)
	}
	if err := database.Exec(`ALTER TABLE message_hub ALTER COLUMN platform SET DEFAULT 'douyin'::platform_type_enum`).Error; err != nil {
		t.Fatalf("set platform enum default: %v", err)
	}

	instance := NewChannelLegacyBrandCleanupMigration(database)
	for range 2 {
		if err := instance.Up(ctx); err != nil {
			t.Fatalf("Up: %v", err)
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
	columnCases := []struct {
		table       string
		column      string
		wantType    string
		wantDefault string
	}{
		{table: "channel_agent_bindings", column: "channel_type", wantType: "character varying", wantDefault: "wecom"},
		{table: "message_hub", column: "platform", wantType: "character varying", wantDefault: "douyin"},
	}
	for _, tc := range columnCases {
		var dataType, columnDefault string
		if err := database.Raw(`SELECT data_type, column_default FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = ? AND column_name = ?`, tc.table, tc.column).
			Row().Scan(&dataType, &columnDefault); err != nil {
			t.Fatalf("read %s.%s: %v", tc.table, tc.column, err)
		}
		if dataType != tc.wantType {
			t.Fatalf("%s.%s data_type=%q want %q", tc.table, tc.column, dataType, tc.wantType)
		}
		if !strings.Contains(columnDefault, tc.wantDefault) {
			t.Fatalf("%s.%s default=%q want contains %q", tc.table, tc.column, columnDefault, tc.wantDefault)
		}
	}

	assertAccountGroup := func(name, want string) {
		t.Helper()
		var got string
		if err := database.Raw(`SELECT group_code FROM channel_accounts WHERE name = ?`, name).Scan(&got).Error; err != nil {
			t.Fatalf("read account %s: %v", name, err)
		}
		if got != want {
			t.Fatalf("account %s group_code=%q want %q", name, got, want)
		}
	}
	assertAccountGroup("account-one", "sagex")
	assertAccountGroup("account-two", "wechat_official")

	type messageExpectation struct {
		id        uint
		platform  string
		groupCode string
	}
	for _, expectation := range []messageExpectation{
		{id: messageOne.ID, platform: "xiaohongshu", groupCode: "sagex"},
		{id: messageTwo.ID, platform: "douyin", groupCode: "sagex"},
	} {
		var platform, groupCode string
		if err := database.Raw(`SELECT platform, group_code FROM message_hub WHERE id = ?`, expectation.id).
			Row().Scan(&platform, &groupCode); err != nil {
			t.Fatalf("read message %d: %v", expectation.id, err)
		}
		if platform != expectation.platform || groupCode != expectation.groupCode {
			t.Fatalf("message %d platform=%q group_code=%q want %q/%q", expectation.id, platform, groupCode, expectation.platform, expectation.groupCode)
		}
	}

	for _, expectation := range []struct {
		accountID string
		channel   string
		groupCode string
	}{
		{accountID: "bridge-d-204-1", channel: "xiaohongshu", groupCode: "sagex"},
		{accountID: "bridge-d-204-2", channel: "mystery_legacy", groupCode: "custom"},
	} {
		var channel, groupCode string
		if err := database.Raw(`SELECT channel, group_code FROM bridge_accounts WHERE account_id = ?`, expectation.accountID).
			Row().Scan(&channel, &groupCode); err != nil {
			t.Fatalf("read bridge %s: %v", expectation.accountID, err)
		}
		if channel != expectation.channel || groupCode != expectation.groupCode {
			t.Fatalf("bridge %s channel=%q group_code=%q want %q/%q", expectation.accountID, channel, groupCode, expectation.channel, expectation.groupCode)
		}
	}

	var bindingChannelType, bindingGroupCode string
	if err := database.Raw(`SELECT channel_type, group_code FROM channel_agent_bindings WHERE id = ?`, binding.ID).
		Row().Scan(&bindingChannelType, &bindingGroupCode); err != nil {
		t.Fatalf("read binding: %v", err)
	}
	if bindingChannelType != "feishu" || bindingGroupCode != "feishu" {
		t.Fatalf("binding channel_type=%q group_code=%q", bindingChannelType, bindingGroupCode)
	}
	var mappingGroupCode string
	if err := database.Raw(`SELECT group_code FROM platform_channel_accounts WHERE tenant_id = ? AND platform = ? AND platform_account_id = ?`,
		mapping.TenantID, mapping.GroupCode, mapping.PlatformAccountID).Scan(&mappingGroupCode).Error; err != nil {
		t.Fatalf("read mapping: %v", err)
	}
	if mappingGroupCode != "wecom" {
		t.Fatalf("mapping group_code=%q want wecom", mappingGroupCode)
	}

	for _, enumName := range channelLegacyEnumTypes {
		var status string
		if err := database.Raw(`SELECT details->>'status' FROM channel_migration_audits
			WHERE migration_version = ? AND artifact_kind = 'legacy_enum_type' AND artifact_name = ?`,
			channelBrandCleanupVersion, enumName).Scan(&status).Error; err != nil {
			t.Fatalf("read enum audit %s: %v", enumName, err)
		}
		if status != "dropped" {
			t.Fatalf("enum audit %s status=%q want dropped", enumName, status)
		}
	}
	var labelsText string
	if err := database.Raw(`SELECT details->>'labels' FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = 'legacy_enum_type' AND artifact_name = 'channel_type_enum'`,
		channelBrandCleanupVersion).Scan(&labelsText).Error; err != nil {
		t.Fatalf("read enum labels audit: %v", err)
	}
	if !strings.Contains(labelsText, "wecom") {
		t.Fatalf("enum labels audit=%q missing wecom", labelsText)
	}
	var backfillCount int64
	if err := database.Raw(`SELECT COUNT(*) FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = 'group_code_backfill'`,
		channelBrandCleanupVersion).Scan(&backfillCount).Error; err != nil {
		t.Fatalf("count backfill audits: %v", err)
	}
	if backfillCount == 0 {
		t.Fatal("expected group_code_backfill audit rows")
	}
	if err := instance.Down(ctx); err != nil {
		t.Fatalf("Down: %v", err)
	}
}

func TestChannelLegacyBrandCleanupMigrationSkipsMissingGroupCodeAndFailsClosed(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeAccount{})
	ctx := context.Background()
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error
		testutil.ResetSchema(t, database, &model.BridgeAccount{})
	})
	if err := database.Exec(`ALTER TABLE bridge_accounts ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add legacy bridge channel column: %v", err)
	}
	bridge := model.BridgeAccount{TenantID: 88, GroupCode: "xhs_web", AccountID: "bridge-d-204-pending", AccountName: "pending"}
	if err := database.WithContext(ctx).Create(&bridge).Error; err != nil {
		t.Fatalf("seed bridge: %v", err)
	}
	if err := database.Exec(`UPDATE bridge_accounts SET channel = 'xhs_web', group_code = '' WHERE id = ?`, bridge.ID).Error; err != nil {
		t.Fatalf("reset bridge group_code: %v", err)
	}
	if err := database.Exec(`ALTER TABLE bridge_accounts DROP COLUMN group_code`).Error; err != nil {
		t.Fatalf("drop group_code column: %v", err)
	}

	instance := NewChannelLegacyBrandCleanupMigration(database)
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("Up with missing group_code must skip safely: %v", err)
	}
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("idempotent Up with missing group_code: %v", err)
	}
	var channel string
	if err := database.Raw(`SELECT channel FROM bridge_accounts WHERE account_id = ?`, bridge.AccountID).Scan(&channel).Error; err != nil {
		t.Fatalf("read bridge channel: %v", err)
	}
	if channel != "xiaohongshu" {
		t.Fatalf("bridge channel=%q want normalized xiaohongshu", channel)
	}
	var pendingCount int64
	if err := database.Raw(`SELECT COUNT(*) FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = 'pending_group_code_column' AND artifact_name = 'bridge_accounts.channel'`,
		channelBrandCleanupVersion).Scan(&pendingCount).Error; err != nil {
		t.Fatalf("read pending audit: %v", err)
	}
	if pendingCount != 1 {
		t.Fatalf("pending audit count=%d want 1", pendingCount)
	}

	var nilMigration *ChannelLegacyBrandCleanupMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewChannelLegacyBrandCleanupMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewChannelLegacyBrandCleanupMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(channelBrandCleanupVersion)
	if _, matches := registered.(*ChannelLegacyBrandCleanupMigration); !ok || !matches {
		t.Fatalf("v3.204.0 must be registered, exists=%t type=%T", ok, registered)
	}
	if registered.Version() != channelBrandCleanupVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("invalid v3.204.0 metadata")
	}
}
