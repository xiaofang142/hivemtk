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

func TestAgentQualityMigrationPreservesExistingMessages(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.MessageHub{}).WithContext(ctx)
	hub := model.MessageHub{TenantID: 7, GroupCode: "test", AccountID: "42", MsgID: "previous", Direction: "inbound", CreatedAt: time.Unix(1700000000, 0)}
	if err := database.Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	entry, found := registry.Get("v3.140.0")
	if !found {
		t.Fatal("未注册入站资格和策略迁移")
	}
	for range 2 {
		if err := entry.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := entry.Down(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"agent_quality_policies", "agent_quality_receipts"} {
		if !database.Migrator().HasTable(table) {
			t.Fatalf("回退丢失 %s", table)
		}
	}
	var previous model.MessageHub
	if err := database.First(&previous, hub.ID).Error; err != nil || previous.MsgID != hub.MsgID || !previous.CreatedAt.Equal(hub.CreatedAt) {
		t.Fatalf("原始消息被改变 %v", err)
	}
}
