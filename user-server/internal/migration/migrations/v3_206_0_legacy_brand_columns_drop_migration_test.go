package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyBrandColumnsDropMigrationDropsColumnsAndRebuildsIndexes(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.BridgeAccount{},
		&model.IntegrationAccount{},
		&model.ContactPreference{},
		&model.ReplyDispatchDecision{},
	)
	ctx := context.Background()
	if err := database.Exec(`ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS platform varchar(32)`).Error; err != nil {
		t.Fatalf("add message_hub.platform: %v", err)
	}
	if err := database.Exec(`ALTER TABLE bridge_accounts ADD COLUMN IF NOT EXISTS channel varchar(32)`).Error; err != nil {
		t.Fatalf("add bridge_accounts.channel: %v", err)
	}
	if err := database.Exec(`ALTER TABLE integration_accounts ADD COLUMN IF NOT EXISTS platform varchar(50)`).Error; err != nil {
		t.Fatalf("add integration_accounts.platform: %v", err)
	}
	if err := database.Exec(`ALTER TABLE contact_preferences ADD COLUMN IF NOT EXISTS channel varchar(30)`).Error; err != nil {
		t.Fatalf("add contact_preferences.channel: %v", err)
	}
	if err := database.Exec(`ALTER TABLE reply_dispatch_decisions ADD COLUMN IF NOT EXISTS platform varchar(32)`).Error; err != nil {
		t.Fatalf("add reply_dispatch_decisions.platform: %v", err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS uni_message_hub_platform_msg_conv`).Error; err != nil {
		t.Fatalf("drop message_hub index: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id, platform, account_id, msg_id, conversation_id, direction)`).Error; err != nil {
		t.Fatalf("create legacy message_hub index: %v", err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS uniq_contact_pref`).Error; err != nil {
		t.Fatalf("drop contact preference index: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX uniq_contact_pref ON contact_preferences (tenant_id, one_id, purpose, channel)`).Error; err != nil {
		t.Fatalf("create legacy contact preference index: %v", err)
	}
	message := model.MessageHub{TenantID: 9206, GroupCode: "sagex", MsgID: "v3206-msg-1", Direction: "inbound", AccountID: "v3206-acc", ConversationID: "v3206-conv", Status: "received", MsgType: "text"}
	bridge := model.BridgeAccount{TenantID: 9206, GroupCode: "sagex", AccountID: "v3206-bridge", AccountName: "bridge"}
	integration := model.IntegrationAccount{TenantID: 9206, GroupCode: "custom", AccountName: "integration"}
	preference := model.ContactPreference{TenantID: 9206, OneID: "v3206-one", Purpose: model.ConsentPurposeMarketing, GroupCode: "sagex"}
	decision := model.ReplyDispatchDecision{TenantID: 9206, OutboundHubID: 1, SourceHubID: 2, AccountID: 3, GroupCode: "sagex", Decision: "authorized", Reason: "test", DeliveryStatus: "generated"}
	for _, row := range []any{&message, &bridge, &integration, &preference, &decision} {
		if err := database.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	for _, statement := range []string{
		`UPDATE message_hub SET platform = 'xhs_web', group_code = '' WHERE id = ` + itoaUint(message.ID),
		`UPDATE bridge_accounts SET channel = 'xiaohongshu', group_code = '' WHERE id = ` + itoaUint(bridge.ID),
		`UPDATE integration_accounts SET platform = 'crm_xiaoshouyi', group_code = 'custom' WHERE id = ` + itoaUint(integration.ID),
		`UPDATE contact_preferences SET channel = 'douyin', group_code = '' WHERE id = ` + itoaUint(preference.ID),
		`UPDATE reply_dispatch_decisions SET platform = 'wecom', group_code = '' WHERE id = ` + itoaUint(decision.ID),
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("seed legacy column values: %v", err)
		}
	}

	instance := NewLegacyBrandColumnsDropMigration(database)
	for range 2 {
		if err := instance.Up(ctx); err != nil {
			t.Fatalf("Up: %v", err)
		}
	}

	for _, column := range []struct{ table, name string }{
		{"message_hub", "platform"},
		{"bridge_accounts", "channel"},
		{"integration_accounts", "platform"},
		{"contact_preferences", "channel"},
		{"reply_dispatch_decisions", "platform"},
	} {
		if database.Migrator().HasColumn(column.table, column.name) {
			t.Fatalf("%s.%s must be dropped", column.table, column.name)
		}
	}
	var messageGroup, bridgeGroup, integrationGroup, preferenceGroup, decisionGroup string
	if err := database.Raw(`SELECT group_code FROM message_hub WHERE id = ?`, message.ID).Scan(&messageGroup).Error; err != nil || messageGroup != "sagex" {
		t.Fatalf("message_hub group_code=%q err=%v", messageGroup, err)
	}
	if err := database.Raw(`SELECT group_code FROM bridge_accounts WHERE id = ?`, bridge.ID).Scan(&bridgeGroup).Error; err != nil || bridgeGroup != "sagex" {
		t.Fatalf("bridge_accounts group_code=%q err=%v", bridgeGroup, err)
	}
	if err := database.Raw(`SELECT group_code FROM integration_accounts WHERE id = ?`, integration.ID).Scan(&integrationGroup).Error; err != nil || integrationGroup != "crm_xiaoshouyi" {
		t.Fatalf("integration_accounts group_code=%q err=%v", integrationGroup, err)
	}
	if err := database.Raw(`SELECT group_code FROM contact_preferences WHERE id = ?`, preference.ID).Scan(&preferenceGroup).Error; err != nil || preferenceGroup != "sagex" {
		t.Fatalf("contact_preferences group_code=%q err=%v", preferenceGroup, err)
	}
	if err := database.Raw(`SELECT group_code FROM reply_dispatch_decisions WHERE id = ?`, decision.ID).Scan(&decisionGroup).Error; err != nil || decisionGroup != "wecom" {
		t.Fatalf("reply_dispatch_decisions group_code=%q err=%v", decisionGroup, err)
	}
	for _, index := range []struct{ table, name string }{
		{"message_hub", "uni_message_hub_platform_msg_conv"},
		{"contact_preferences", "uniq_contact_pref"},
	} {
		var definition string
		if err := database.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename = ? AND indexname = ?`, index.table, index.name).Scan(&definition).Error; err != nil {
			t.Fatalf("read index %s: %v", index.name, err)
		}
		if definition == "" || !containsGroupCode(definition) || containsLegacyIndexColumn(definition) {
			t.Fatalf("index %s must be rebuilt on group_code: %s", index.name, definition)
		}
	}

	var nilMigration *LegacyBrandColumnsDropMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewLegacyBrandColumnsDropMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil db must fail closed")
	}
	if err := NewLegacyBrandColumnsDropMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(legacyBrandColumnsDropVersion)
	if _, matches := registered.(*LegacyBrandColumnsDropMigration); !ok || !matches {
		t.Fatalf("v3.206.0 must be registered, exists=%t type=%T", ok, registered)
	}
	if registered.Version() != legacyBrandColumnsDropVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}

func containsGroupCode(definition string) bool {
	return strings.Contains(definition, "group_code")
}

func containsLegacyIndexColumn(definition string) bool {
	return strings.Contains(definition, ", platform,") || strings.Contains(definition, ", channel,") ||
		strings.Contains(definition, "(platform,") || strings.Contains(definition, "(channel,")
}

func itoaUint(value uint) string {
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[index:])
}
