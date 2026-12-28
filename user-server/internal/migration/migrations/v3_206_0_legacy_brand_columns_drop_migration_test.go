package migrations

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyBrandBindingDetectsNormalizedChatCollision(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelAgentBinding{})
	if err := database.Exec(`INSERT INTO channel_agent_bindings (tenant_id,group_code,account_id,chat_id,agent_id,deleted_at)
		VALUES (7,'g','a',NULL,1,NULL),(7,'g','a','',2,now()),(8,'g','a','',3,NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	err := prepareLegacyUniqueIndexRows(database, "channel_agent_bindings", "idx_channel_binding_unique", `CREATE UNIQUE INDEX idx_channel_binding_unique ON channel_agent_bindings (tenant_id,group_code,account_id,COALESCE(chat_id,''::character varying))`)
	if err == nil || !strings.Contains(err.Error(), "1 duplicate key groups") {
		t.Fatalf("expected one normalized conflict including archived rows, got %v", err)
	}
}

func TestLegacyBrandCustomerChannelCollisionAbortsBeforeDroppingLegacyColumn(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CustomerChannel{})
	if err := database.Exec(`ALTER TABLE customer_channels ADD COLUMN IF NOT EXISTS channel varchar(128)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS customer_channels_one_id_channel_key`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX customer_channels_one_id_channel_key ON customer_channels (tenant_id, one_id, channel)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`INSERT INTO customer_channels (tenant_id,one_id,group_code,channel,account_id,channel_user_id,created_at,updated_at)
		VALUES (7,'one-collision','','douyin','account-a','',now(),now()),
		       (7,'one-collision','','xiaohongshu','account-b','',now(),now())`).Error; err != nil {
		t.Fatal(err)
	}

	err := NewLegacyBrandColumnsDropMigration(database).Up(context.Background())
	if err == nil || !strings.Contains(err.Error(), "customer channel key groups") {
		t.Fatalf("expected normalized customer channel collision, got %v", err)
	}
	if !database.Migrator().HasColumn("customer_channels", "channel") {
		t.Fatal("customer_channels.channel must remain after the migration transaction rolls back")
	}
	var groupCodes int64
	if err := database.Raw(`SELECT COUNT(*) FROM customer_channels WHERE group_code <> ''`).Scan(&groupCodes).Error; err != nil {
		t.Fatal(err)
	}
	if groupCodes != 0 {
		t.Fatalf("failed migration must roll back group_code backfill, got %d rows", groupCodes)
	}
}

func TestLegacyBrandColumnsDropMigrationDropsColumnsAndRebuildsIndexes(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.BridgeAccount{},
		&model.IntegrationAccount{},
		&model.ContactPreference{},
		&model.ReplyDispatchDecision{},
		&model.BridgeSelectorHealth{},
		&model.CustomerChannel{},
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
	if err := database.Exec(`DROP INDEX IF EXISTS uk_bridge_sel_health`).Error; err != nil {
		t.Fatalf("drop bridge selector health index: %v", err)
	}
	if err := database.Exec(`ALTER TABLE bridge_selector_health ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add bridge selector health channel: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX uk_bridge_sel_health ON bridge_selector_health (tenant_id, channel, field)`).Error; err != nil {
		t.Fatalf("create legacy bridge selector health index: %v", err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS uniq_contact_pref`).Error; err != nil {
		t.Fatalf("drop contact preference index: %v", err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX uniq_contact_pref ON contact_preferences (tenant_id, one_id, purpose, channel)`).Error; err != nil {
		t.Fatalf("create legacy contact preference index: %v", err)
	}
	message := model.MessageHub{TenantID: 9206, GroupCode: "sagex", MsgID: "v3206-msg-1", Direction: "inbound", AccountID: "v3206-acc", ConversationID: "v3206-conv", Status: "received", MsgType: "text"}
	messageEmpty := model.MessageHub{TenantID: 9206, GroupCode: "", MsgID: "v3206-msg-empty", Direction: "inbound", AccountID: "v3206-acc-empty", ConversationID: "v3206-conv-empty", Status: "received", MsgType: "text"}
	messageKeep := model.MessageHub{TenantID: 9206, GroupCode: "telegram", MsgID: "v3206-msg-keep", Direction: "inbound", AccountID: "v3206-acc-keep", ConversationID: "v3206-conv-keep", Status: "received", MsgType: "text"}
	bridge := model.BridgeAccount{TenantID: 9206, GroupCode: "sagex", AccountID: "v3206-bridge", AccountName: "bridge"}
	bridgeEmpty := model.BridgeAccount{TenantID: 9206, GroupCode: "", AccountID: "v3206-bridge-empty", AccountName: "bridge-empty"}
	integration := model.IntegrationAccount{TenantID: 9206, GroupCode: "custom", AccountName: "integration"}
	integrationEmpty := model.IntegrationAccount{TenantID: 9206, GroupCode: "", AccountName: "integration-empty"}
	preference := model.ContactPreference{TenantID: 9206, OneID: "v3206-one", Purpose: model.ConsentPurposeMarketing, GroupCode: "sagex"}
	preferenceEmpty := model.ContactPreference{TenantID: 9206, OneID: "v3206-one-empty", Purpose: model.ConsentPurposeMarketing, GroupCode: ""}
	decision := model.ReplyDispatchDecision{TenantID: 9206, OutboundHubID: 1, SourceHubID: 2, AccountID: 3, GroupCode: "sagex", Decision: "authorized", Reason: "test", DeliveryStatus: "generated"}
	decisionEmpty := model.ReplyDispatchDecision{TenantID: 9206, OutboundHubID: 4, SourceHubID: 5, AccountID: 6, GroupCode: "", Decision: "authorized", Reason: "test", DeliveryStatus: "generated"}
	firstAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lastAt := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	healthA := model.BridgeSelectorHealth{TenantID: 9206, GroupCode: "sagex", Field: "conversationList", Attempts: 100, Hits: 10, FirstSeenAt: firstAt.Add(time.Hour), LastReportAt: firstAt.Add(2 * time.Hour)}
	healthB := model.BridgeSelectorHealth{TenantID: 9206, GroupCode: "sagex", Field: "conversationList", Attempts: 50, Hits: 5, FirstSeenAt: firstAt, LastReportAt: lastAt}
	for _, row := range []any{&message, &messageEmpty, &messageKeep, &bridge, &bridgeEmpty, &integration, &integrationEmpty, &preference, &preferenceEmpty, &decision, &decisionEmpty} {
		if err := database.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	if err := database.Create(&healthA).Error; err != nil {
		t.Fatalf("seed healthA: %v", err)
	}
	if err := database.Exec(`UPDATE bridge_selector_health SET channel = 'douyin', group_code = '' WHERE id = ?`, healthA.ID).Error; err != nil {
		t.Fatalf("set healthA legacy channel: %v", err)
	}
	if err := database.Create(&healthB).Error; err != nil {
		t.Fatalf("seed healthB: %v", err)
	}
	if err := database.Exec(`UPDATE bridge_selector_health SET channel = 'bilibili', group_code = '' WHERE id = ?`, healthB.ID).Error; err != nil {
		t.Fatalf("set healthB legacy channel: %v", err)
	}
	for _, statement := range []string{
		`UPDATE message_hub SET platform = 'xhs_web', group_code = '' WHERE id = ` + itoaUint(message.ID),
		`UPDATE message_hub SET platform = NULL, group_code = '' WHERE id = ` + itoaUint(messageEmpty.ID),
		`UPDATE message_hub SET platform = NULL, group_code = 'telegram' WHERE id = ` + itoaUint(messageKeep.ID),
		`UPDATE bridge_accounts SET channel = 'xiaohongshu', group_code = '' WHERE id = ` + itoaUint(bridge.ID),
		`UPDATE bridge_accounts SET channel = NULL, group_code = '' WHERE id = ` + itoaUint(bridgeEmpty.ID),
		`UPDATE integration_accounts SET platform = 'crm_xiaoshouyi', group_code = 'custom' WHERE id = ` + itoaUint(integration.ID),
		`UPDATE integration_accounts SET platform = NULL, group_code = '' WHERE id = ` + itoaUint(integrationEmpty.ID),
		`UPDATE contact_preferences SET channel = 'douyin', group_code = '' WHERE id = ` + itoaUint(preference.ID),
		`UPDATE contact_preferences SET channel = NULL, group_code = '' WHERE id = ` + itoaUint(preferenceEmpty.ID),
		`UPDATE reply_dispatch_decisions SET platform = 'wecom', group_code = '' WHERE id = ` + itoaUint(decision.ID),
		`UPDATE reply_dispatch_decisions SET platform = NULL, group_code = '' WHERE id = ` + itoaUint(decisionEmpty.ID),
		`UPDATE bridge_selector_health SET channel = 'douyin', group_code = '' WHERE id = ` + itoaUint(healthA.ID),
		`UPDATE bridge_selector_health SET channel = 'bilibili', group_code = '' WHERE id = ` + itoaUint(healthB.ID),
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
	var mergedHealth []model.BridgeSelectorHealth
	if err := database.Where("tenant_id = ? AND group_code = ? AND field = ?", 9206, "sagex", "conversationList").Find(&mergedHealth).Error; err != nil || len(mergedHealth) != 1 {
		t.Fatalf("bridge selector health rows=%+v err=%v", mergedHealth, err)
	}
	if mergedHealth[0].Attempts != 150 || mergedHealth[0].Hits != 15 || !mergedHealth[0].FirstSeenAt.Equal(firstAt) || !mergedHealth[0].LastReportAt.Equal(lastAt) {
		t.Fatalf("bridge selector health merge=%+v", mergedHealth[0])
	}
	for _, fallback := range []struct {
		table string
		id    uint
		want  string
	}{
		{table: "message_hub", id: messageEmpty.ID, want: "custom"},
		{table: "message_hub", id: messageKeep.ID, want: "telegram"},
		{table: "bridge_accounts", id: bridgeEmpty.ID, want: "custom"},
		{table: "integration_accounts", id: integrationEmpty.ID, want: "custom"},
		{table: "contact_preferences", id: preferenceEmpty.ID, want: "custom"},
		{table: "reply_dispatch_decisions", id: decisionEmpty.ID, want: "custom"},
	} {
		var groupCode string
		if err := database.Raw("SELECT group_code FROM "+fallback.table+" WHERE id = ?", fallback.id).Scan(&groupCode).Error; err != nil || groupCode != fallback.want {
			t.Fatalf("%s id=%d group_code=%q err=%v want=%q", fallback.table, fallback.id, groupCode, err, fallback.want)
		}
	}
	lateEmpty := model.MessageHub{TenantID: 9206, GroupCode: "", MsgID: "v3206-msg-late-empty", Direction: "inbound", AccountID: "v3206-acc-late", ConversationID: "v3206-conv-late", Status: "received", MsgType: "text"}
	if err := database.Create(&lateEmpty).Error; err != nil {
		t.Fatalf("seed late empty message: %v", err)
	}
	if err := database.Exec(`UPDATE message_hub SET group_code = '' WHERE id = ?`, lateEmpty.ID).Error; err != nil {
		t.Fatalf("reset late empty message group_code: %v", err)
	}
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("Up without legacy column: %v", err)
	}
	var lateGroup string
	if err := database.Raw(`SELECT group_code FROM message_hub WHERE id = ?`, lateEmpty.ID).Scan(&lateGroup).Error; err != nil || lateGroup != "custom" {
		t.Fatalf("late empty message group_code=%q err=%v", lateGroup, err)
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
