package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelExtendedGroupCodeMigrationBackfillsAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.ProfileBatch{},
		&model.ChannelInteraction{},
		&model.IntegrationAccount{},
		&model.SyncLog{},
		&model.ExternalCustomer{},
		&model.ExternalOrder{},
		&model.ExternalProduct{},
		&model.ReachDeferredOutbound{},
		&model.TenantNotifySender{},
		&model.CustomerSession{},
		&model.LeadMiningJudgement{},
		&model.LeadMiningNotifyRoute{},
		&model.AgentQualityPolicy{},
		&model.ProfileTagReceipt{},
		&model.ProfileTagEvidence{},
		&model.ProfileTagSuggestion{},
		&model.ProfileTagVocabulary{},
	)
	context := context.Background()
	now := time.Now()
	if err := database.Exec(`ALTER TABLE channel_interactions ADD COLUMN IF NOT EXISTS channel varchar(32) NOT NULL DEFAULT ''`).Error; err != nil {
		t.Fatalf("add legacy channel column: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Exec(`ALTER TABLE channel_interactions DROP COLUMN IF EXISTS channel`).Error
	})
	rows := []any{
		&model.ProfileBatch{TenantID: 7, Platform: "douyin", NextAttemptAt: now, WindowStart: now, WindowEnd: now},
		&model.ChannelInteraction{TenantID: 7, InteractionID: "interaction-1"},
		&model.IntegrationAccount{TenantID: 7, Platform: "telegram"},
		&model.SyncLog{TenantID: 7, Platform: "unknown_legacy"},
		&model.ExternalCustomer{TenantID: 7, Platform: "whatsapp", ExternalID: "external-1"},
		&model.ExternalOrder{TenantID: 7, Platform: "xiaohongshu", OrderID: "order-1"},
		&model.ExternalProduct{TenantID: 7, Platform: "wecom_listener", ProductID: "product-1"},
		&model.ReachDeferredOutbound{TenantID: 7, Channel: "douyin"},
		&model.TenantNotifySender{TenantID: 7, Channel: "feishu"},
		&model.CustomerSession{TenantID: 7, SessionID: "session-1", Platform: model.Platform("xiaohongshu")},
		&model.LeadMiningJudgement{TenantID: 7, JudgementID: "judgement-1", Platform: "whatsapp"},
		&model.LeadMiningNotifyRoute{TenantID: 7, RouteID: "route-1", Channel: "wecom_listener"},
		&model.AgentQualityPolicy{TenantID: 7, Platform: "feishu", AccountID: 1, Module: "profile", AgentID: 2, Version: 1, Mode: "observe", IsCurrent: true},
		&model.ProfileTagReceipt{TenantID: 7, HubID: 1, Module: "profile", AccountID: 1, Platform: "telegram", AgentID: 2, Mode: "observe", Reason: "ok", InitialPartition: "p", ReceivedAt: now},
		&model.ProfileTagEvidence{TenantID: 7, CustomerID: "customer-1", Tag: "tag-1", Platform: "wecom_listener", AccountID: 1, AgentID: 2, ConversationID: "conv-1", TriggerHubID: 1, EvidenceHubID: 2, PolicyVersion: 1, EvidenceSHA256: "hash", ProcessedAt: now},
		&model.ProfileTagSuggestion{TenantID: 7, RequestID: "request-1", Platform: "xiaohongshu", AccountID: 1, AgentID: 2, ConversationID: "conv-1", TriggerHubID: 1, Name: "tag", Category: "category", Confidence: 0.9, EvidenceHubIDs: model.JSONInts{1}, EvidenceHashes: model.JSONMap{}, PolicyVersion: 1},
		&model.ProfileTagVocabulary{TenantID: 7, Platform: "douyin", AccountID: 1, Version: 1, Name: "tag", Category: "category", Synonyms: model.JSONStrings{"synonym"}},
	}
	for _, row := range rows {
		if err := database.WithContext(context).Create(row).Error; err != nil {
			t.Fatalf("seed row %T: %v", row, err)
		}
	}
	if err := database.Exec(`UPDATE channel_interactions SET channel = 'xianyu', group_code = '' WHERE interaction_id = 'interaction-1'`).Error; err != nil {
		t.Fatalf("seed legacy interaction channel: %v", err)
	}

	migrationInstance := NewChannelExtendedGroupCodeMigration(database)
	for range 2 {
		if err := migrationInstance.Up(context); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}

	expectations := []struct {
		model any
		query string
		arg   any
		group string
	}{
		{&model.ProfileBatch{}, "tenant_id = ? AND platform = ?", "douyin", "sagex"},
		{&model.ChannelInteraction{}, "tenant_id = ? AND channel = ?", "xianyu", "sagex"},
		{&model.IntegrationAccount{}, "tenant_id = ? AND platform = ?", "telegram", "telegram"},
		{&model.SyncLog{}, "tenant_id = ? AND platform = ?", "unknown_legacy", "unknown_legacy"},
		{&model.ExternalCustomer{}, "tenant_id = ? AND platform = ?", "whatsapp", "whatsapp"},
		{&model.ExternalOrder{}, "tenant_id = ? AND platform = ?", "xiaohongshu", "xiaohongshu"},
		{&model.ExternalProduct{}, "tenant_id = ? AND platform = ?", "wecom_listener", "wecom_listener"},
		{&model.ReachDeferredOutbound{}, "tenant_id = ? AND channel = ?", "douyin", "sagex"},
		{&model.TenantNotifySender{}, "tenant_id = ? AND channel = ?", "feishu", "feishu"},
		{&model.CustomerSession{}, "tenant_id = ? AND platform = ?", "xiaohongshu", "sagex"},
		{&model.LeadMiningJudgement{}, "tenant_id = ? AND platform = ?", "whatsapp", "whatsapp"},
		{&model.LeadMiningNotifyRoute{}, "tenant_id = ? AND channel = ?", "wecom_listener", "sagex"},
		{&model.AgentQualityPolicy{}, "tenant_id = ? AND platform = ?", "feishu", "feishu"},
		{&model.ProfileTagReceipt{}, "tenant_id = ? AND platform = ?", "telegram", "telegram"},
		{&model.ProfileTagEvidence{}, "tenant_id = ? AND platform = ?", "wecom_listener", "sagex"},
		{&model.ProfileTagSuggestion{}, "tenant_id = ? AND platform = ?", "xiaohongshu", "sagex"},
		{&model.ProfileTagVocabulary{}, "tenant_id = ? AND platform = ?", "douyin", "sagex"},
	}
	for _, expectation := range expectations {
		var groupCode string
		if err := database.WithContext(context).Model(expectation.model).
			Where("tenant_id = ? AND "+expectation.query[len("tenant_id = ? AND "):], 7, expectation.arg).
			Select("group_code").Scan(&groupCode).Error; err != nil {
			t.Fatalf("query %T: %v", expectation.model, err)
		}
		if groupCode != expectation.group {
			t.Fatalf("%T group_code=%q want %q", expectation.model, groupCode, expectation.group)
		}
	}

	var nilMigration *ChannelExtendedGroupCodeMigration
	if err := nilMigration.Up(context); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewChannelExtendedGroupCodeMigration(nil).Up(context); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewChannelExtendedGroupCodeMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.199.0")
	if _, matches := registered.(*ChannelExtendedGroupCodeMigration); !ok || !matches {
		t.Fatalf("v3.199.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.199.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", registered.Version(), registered.Name(), registered.Description())
	}
}
