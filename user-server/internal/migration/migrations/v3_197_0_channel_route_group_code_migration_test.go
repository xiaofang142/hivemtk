package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelRouteGroupCodeMigrationBackfillsCoreRouteTables(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.InboxConversation{}, &model.WebhookEvent{},
		&model.ChannelAgentBinding{}, &model.BridgeAccount{}, &model.PlatformChannelAccount{},
		&model.DelayedOutboundReply{},
	)
	context := context.Background()
	rows := []any{
		&model.MessageHub{TenantID: 7, GroupCode: "douyin", MsgID: "m1", Direction: "inbound", AccountID: "a1", ConversationID: "c1", Status: "pending", MsgType: "text"},
		&model.InboxConversation{TenantID: 7, GroupCode: "telegram", AccountID: "a1", CustomerID: "cust1", ConversationID: "conv1", Status: "open"},
		&model.WebhookEvent{TenantID: 7, GroupCode: "unknown_legacy", EventID: "event1", EventType: "message"},
		&model.ChannelAgentBinding{TenantID: 7, GroupCode: "wecom_listener", AccountID: "a1", AgentID: 2},
		&model.BridgeAccount{TenantID: 7, GroupCode: "xiaohongshu", AccountID: "bridge1"},
		&model.PlatformChannelAccount{TenantID: 7, GroupCode: "feishu", PlatformAccountID: 11, ChannelAccountID: 12},
		&model.DelayedOutboundReply{TenantID: 7, GroupCode: "xiaohongshu", AccountID: "a1", ConversationID: "c1", Status: "pending"},
	}
	for _, row := range rows {
		if err := database.WithContext(context).Create(row).Error; err != nil {
			t.Fatalf("seed migration fixture %T: %v", row, err)
		}
	}
	migrationInstance := NewChannelRouteGroupCodeMigration(database)
	for range 2 {
		if err := migrationInstance.Up(context); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}
	expectations := []struct {
		model any
		query string
		args  []any
		want  string
	}{
		{&model.MessageHub{}, "tenant_id = ? AND msg_id = ?", []any{7, "m1"}, "sagex"},
		{&model.InboxConversation{}, "tenant_id = ? AND conversation_id = ?", []any{7, "conv1"}, "telegram"},
		{&model.WebhookEvent{}, "tenant_id = ? AND event_id = ?", []any{7, "event1"}, "unknown_legacy"},
		{&model.ChannelAgentBinding{}, "tenant_id = ? AND account_id = ?", []any{7, "a1"}, "sagex"},
		{&model.BridgeAccount{}, "tenant_id = ? AND account_id = ?", []any{7, "bridge1"}, "sagex"},
		{&model.PlatformChannelAccount{}, "tenant_id = ? AND platform_account_id = ?", []any{7, 11}, "feishu"},
		{&model.DelayedOutboundReply{}, "tenant_id = ? AND conversation_id = ?", []any{7, "c1"}, "sagex"},
	}
	for _, expectation := range expectations {
		var groupCode string
		if err := database.WithContext(context).Model(expectation.model).
			Where(expectation.query, expectation.args...).Select("group_code").Scan(&groupCode).Error; err != nil {
			t.Fatalf("query %T: %v", expectation.model, err)
		}
		if groupCode != expectation.want {
			t.Fatalf("%T group_code=%q want %q", expectation.model, groupCode, expectation.want)
		}
	}
	var nilMigration *ChannelRouteGroupCodeMigration
	if err := nilMigration.Up(context); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewChannelRouteGroupCodeMigration(nil).Up(context); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewChannelRouteGroupCodeMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.197.0")
	if _, matches := registered.(*ChannelRouteGroupCodeMigration); !ok || !matches {
		t.Fatalf("v3.197.0 must be registered, exists=%t type=%T", ok, registered)
	}
}

func TestChannelRouteGroupCodeMigrationBackfillsEnumChannelType(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelAgentBinding{})
	ctx := context.Background()
	t.Cleanup(func() {
		_ = database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error
		_ = database.Exec(`ALTER TABLE channel_agent_bindings DROP COLUMN IF EXISTS channel_type`).Error
		testutil.ResetSchema(t, database, &model.ChannelAgentBinding{})
	})
	if err := database.Exec(`DROP TYPE IF EXISTS channel_type_enum`).Error; err != nil {
		t.Fatalf("reset channel_type_enum: %v", err)
	}
	binding := model.ChannelAgentBinding{TenantID: 79, GroupCode: "feishu", AccountID: "enum-binding-1", AgentID: 3}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if err := database.Exec(`UPDATE channel_agent_bindings SET group_code = '' WHERE id = ?`, binding.ID).Error; err != nil {
		t.Fatalf("reset group_code: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_agent_bindings ADD COLUMN channel_type varchar(32)`).Error; err != nil {
		t.Fatalf("add legacy channel_type column: %v", err)
	}
	if err := database.Exec(`UPDATE channel_agent_bindings SET channel_type = 'feishu' WHERE id = ?`, binding.ID).Error; err != nil {
		t.Fatalf("seed legacy channel_type: %v", err)
	}
	if err := database.Exec(`CREATE TYPE channel_type_enum AS ENUM ('feishu', 'wecom')`).Error; err != nil {
		t.Fatalf("create channel_type_enum: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_agent_bindings ALTER COLUMN channel_type TYPE channel_type_enum USING channel_type::text::channel_type_enum`).Error; err != nil {
		t.Fatalf("convert channel_type to enum: %v", err)
	}
	instance := NewChannelRouteGroupCodeMigration(database)
	if err := instance.Up(ctx); err != nil {
		t.Fatalf("Up with enum channel_type: %v", err)
	}
	var groupCode string
	if err := database.Raw(`SELECT group_code FROM channel_agent_bindings WHERE id = ?`, binding.ID).Scan(&groupCode).Error; err != nil {
		t.Fatalf("read group_code: %v", err)
	}
	if groupCode != "feishu" {
		t.Fatalf("group_code=%q want feishu", groupCode)
	}
}
