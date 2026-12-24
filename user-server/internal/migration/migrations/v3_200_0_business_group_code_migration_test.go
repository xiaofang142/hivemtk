package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestBusinessGroupCodeMigrationBackfillsAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.ReplyGroupGrant{},
		&model.CustomerChannel{},
		&model.LeadNoticeEvent{},
		&model.LeadNotifyOutbox{},
		&model.LeadNotifyDelivery{},
		&model.IntegrationTemplate{},
		&model.ReachPipeline{},
		&model.ReachJob{},
		&model.LLMSessionState{},
		&model.LLMUsageDaily{},
		&model.PlatformAccount{},
		&model.AfterSale{},
		&model.ChannelRouteRule{},
		&model.ContactConsentEvent{},
		&model.ContactPreference{},
		&model.CustomerDoNotContact{},
		&model.CustomerProfileTask{},
		&model.UserBlacklist{},
		&model.BridgeSelectorHealth{},
		&model.SupplyChainNotificationEvent{},
		&model.BusinessAccountAuthorization{},
	)
	context := context.Background()
	now := time.Now()
	rows := []any{
		&model.ReplyGroupGrant{TenantID: 7, AccountID: 1, Platform: "douyin", GroupID: "group-1", AgentID: 2, Version: 1, Topics: model.JSONStrings{}, HelpExpressions: model.JSONStrings{}, Exclusions: model.JSONStrings{}},
		&model.CustomerChannel{TenantID: 7, OneID: "one-1", Channel: "xiaohongshu", AccountID: "account-1"},
		&model.LeadNoticeEvent{TenantID: 7, EventID: "event-1", DemandID: "demand-1", EventType: "first_qualified", Channel: "feishu", RecipientDigest: "digest-1"},
		&model.LeadNotifyOutbox{TenantID: 7, IdempotencyKey: "outbox-1", Channel: "in_app", NextAttemptAt: now},
		&model.LeadNotifyDelivery{TenantID: 7, DeliveryKey: "delivery-1", Channel: "wecom"},
		&model.IntegrationTemplate{TenantID: 7, Code: "template-1", Platform: "dingtalk", Name: "template"},
		&model.ReachPipeline{TenantID: 7, Name: "pipeline", Channel: "douyin", Steps: model.JSONArray{}},
		&model.ReachJob{TenantID: 7, PipelineID: 1, Channel: "wecom_listener", Payload: model.JSONMap{}},
		&model.LLMSessionState{TenantID: 7, Platform: "whatsapp", ChannelAccountID: 1, LLMConversationID: "conversation-1", ScopeHash: "scope-1", BusLLMSessionIDEnc: []byte("enc"), BusLLMSessionIDBlind: "blind-1", ExecutionScenarioID: "scenario-1", Provider: "provider", Model: "model", Protocol: "protocol", Region: "region", PromptPrefixVersion: "v1", ContextSchemaVersion: "v1", CapabilityFingerprint: "fingerprint", ExpiresAt: now, LastUsedAt: now},
		&model.LLMUsageDaily{TenantID: 7, StatDate: "2026-12-24", Channel: "web"},
		&model.PlatformAccount{TenantID: 7, Platform: "feishu"},
		&model.AfterSale{TenantID: 7, Platform: "taobao", OrderID: "order-1"},
		&model.ChannelRouteRule{TenantID: 7, Channel: "douyin"},
		&model.ContactConsentEvent{TenantID: 7, OneID: "one-2", Purpose: "marketing", ChannelScope: "email", Decision: "grant", OccurredAt: now},
		&model.ContactPreference{TenantID: 7, OneID: "one-2", Purpose: "marketing", Channel: "wecom"},
		&model.CustomerDoNotContact{TenantID: 7, OneID: "one-3", Channel: "telegram"},
		&model.CustomerProfileTask{TenantID: 7, HubID: 1, SessionKey: "session-1", Platform: "xiaohongshu", NextAttemptAt: now},
		&model.UserBlacklist{TenantID: 7, UserID: "user-1", Platform: "telegram"},
		&model.BridgeSelectorHealth{TenantID: 7, Channel: "douyin", Field: "text", FirstSeenAt: now, LastReportAt: now},
		&model.SupplyChainNotificationEvent{ID: "notification-1", TenantID: 7, PairID: "pair-1", ChannelAccountID: "account-2", Channel: "wecom_listener"},
		&model.BusinessAccountAuthorization{TenantID: 7, UserID: 9, Channel: "wechat", AccountID: "account-3"},
	}
	for _, row := range rows {
		if err := database.Session(&gorm.Session{SkipHooks: true}).WithContext(context).Create(row).Error; err != nil {
			t.Fatalf("seed row %T: %v", row, err)
		}
	}

	migrationInstance := NewBusinessGroupCodeMigration(database)
	for range 2 {
		if err := migrationInstance.Up(context); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}

	expectations := []struct {
		model       any
		legacyQuery string
		legacyArg   any
		group       string
	}{
		{&model.ReplyGroupGrant{}, "platform = ?", "douyin", "sagex"},
		{&model.CustomerChannel{}, "channel = ?", "xiaohongshu", "sagex"},
		{&model.LeadNoticeEvent{}, "channel = ?", "feishu", "feishu"},
		{&model.LeadNotifyOutbox{}, "channel = ?", "in_app", "custom"},
		{&model.LeadNotifyDelivery{}, "channel = ?", "wecom", "wecom"},
		{&model.IntegrationTemplate{}, "platform = ?", "dingtalk", "dingtalk"},
		{&model.ReachPipeline{}, "channel = ?", "douyin", "sagex"},
		{&model.ReachJob{}, "channel = ?", "wecom_listener", "sagex"},
		{&model.LLMSessionState{}, "platform = ?", "whatsapp", "whatsapp"},
		{&model.LLMUsageDaily{}, "channel = ?", "web", "web"},
		{&model.PlatformAccount{}, "platform = ?", "feishu", "feishu"},
		{&model.AfterSale{}, "platform = ?", "taobao", "sagex"},
		{&model.ChannelRouteRule{}, "channel = ?", "douyin", "sagex"},
		{&model.ContactConsentEvent{}, "channel_scope = ?", "email", "email"},
		{&model.ContactPreference{}, "channel = ?", "wecom", "wecom"},
		{&model.CustomerDoNotContact{}, "channel = ?", "telegram", "telegram"},
		{&model.CustomerProfileTask{}, "platform = ?", "xiaohongshu", "sagex"},
		{&model.UserBlacklist{}, "platform = ?", "telegram", "telegram"},
		{&model.BridgeSelectorHealth{}, "channel = ?", "douyin", "sagex"},
		{&model.SupplyChainNotificationEvent{}, "channel = ?", "wecom_listener", "sagex"},
		{&model.BusinessAccountAuthorization{}, "channel = ?", "wechat", "wechat_official"},
	}
	for _, expectation := range expectations {
		var groupCode string
		if err := database.WithContext(context).Model(expectation.model).
			Where("tenant_id = ? AND "+expectation.legacyQuery, 7, expectation.legacyArg).
			Select("group_code").Scan(&groupCode).Error; err != nil {
			t.Fatalf("query %T: %v", expectation.model, err)
		}
		if groupCode != expectation.group {
			t.Fatalf("%T group_code=%q want %q", expectation.model, groupCode, expectation.group)
		}
	}

	var nilMigration *BusinessGroupCodeMigration
	if err := nilMigration.Up(context); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewBusinessGroupCodeMigration(nil).Up(context); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewBusinessGroupCodeMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.200.0")
	if _, matches := registered.(*BusinessGroupCodeMigration); !ok || !matches {
		t.Fatalf("v3.200.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.200.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
