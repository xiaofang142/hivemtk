package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestHistoricalOutboundPendingExpiryMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	migrationInstance := NewHistoricalOutboundPendingExpiryMigration(database)
	if migrationInstance.Version() != "v3.226.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	if err := migrationInstance.Down(nil); err == nil {
		t.Fatal("nil context down must fail")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.226.0"); !ok || registered == nil {
		t.Fatalf("v3.226.0 not registered: %v", ok)
	}

	ctx := tenant.WithSystemScope(context.Background())
	beforeCutoff := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	afterCutoff := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	rows := []model.MessageHub{
		{TenantID: 1, GroupCode: "sagex", AccountID: "a1", MsgID: "sagex-out-old", ConversationID: "c1", Direction: "outbound", Status: "pending", MsgType: "text", CreatedAt: beforeCutoff},
		{TenantID: 1, GroupCode: "sagex", AccountID: "a2", MsgID: "qq-out-old", ConversationID: "c2", Direction: "outbound", Status: "pending", MsgType: "text", Extra: model.JSONMap{"source_channel": "qq"}, CreatedAt: beforeCutoff},
		{TenantID: 1, GroupCode: "sagex", AccountID: "a3", MsgID: "sagex-out-new", ConversationID: "c3", Direction: "outbound", Status: "pending", MsgType: "text", CreatedAt: afterCutoff},
		{TenantID: 1, GroupCode: "wecom", AccountID: "a4", MsgID: "wecom-out-old", ConversationID: "c4", Direction: "outbound", Status: "pending", MsgType: "text", CreatedAt: beforeCutoff},
		{TenantID: 1, GroupCode: "sagex", AccountID: "a5", MsgID: "sagex-in-old", ConversationID: "c5", Direction: "inbound", Status: "pending", MsgType: "text", CreatedAt: beforeCutoff},
		{TenantID: 1, GroupCode: "sagex", AccountID: "a6", MsgID: "sagex-out-sent", ConversationID: "c6", Direction: "outbound", Status: "sent", MsgType: "text", CreatedAt: beforeCutoff},
		{TenantID: 1, GroupCode: "sagex", AccountID: "a7", MsgID: "sagex-out-self", ConversationID: "c7", Direction: "outbound", Status: "pending", MsgType: "text", Extra: model.JSONMap{"source_channel": "SageX"}, CreatedAt: beforeCutoff},
	}
	for i := range rows {
		if err := database.WithContext(ctx).Create(&rows[i]).Error; err != nil {
			t.Fatalf("create row %d: %v", i, err)
		}
	}
	if err := migrationInstance.Up(context.Background()); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	expected := []struct {
		index     int
		status    string
		pushError string
	}{
		{0, "expired", "outbound_historical_pending_expired"},
		{1, "pending", ""},
		{2, "pending", ""},
		{3, "pending", ""},
		{4, "pending", ""},
		{5, "sent", ""},
		{6, "expired", "outbound_historical_pending_expired"},
	}
	for _, tc := range expected {
		var stored model.MessageHub
		if err := database.WithContext(ctx).First(&stored, rows[tc.index].ID).Error; err != nil {
			t.Fatalf("load row %d: %v", tc.index, err)
		}
		if stored.Status != tc.status || stored.PushError != tc.pushError {
			t.Fatalf("row %d status=%q push_error=%q want status=%q push_error=%q", tc.index, stored.Status, stored.PushError, tc.status, tc.pushError)
		}
	}
	if err := migrationInstance.Down(context.Background()); err != nil {
		t.Fatalf("migration down: %v", err)
	}
	var stored model.MessageHub
	if err := database.WithContext(ctx).First(&stored, rows[0].ID).Error; err != nil {
		t.Fatalf("load row after down: %v", err)
	}
	if stored.Status != "expired" {
		t.Fatalf("down must be no-op, status=%q", stored.Status)
	}
}
