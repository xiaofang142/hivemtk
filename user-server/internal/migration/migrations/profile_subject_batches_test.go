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

func TestProfileSubjectBatchesMigrationReappliesAndKeepsData(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.MessageHub{}).WithContext(ctx)
	hub := model.MessageHub{TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: "profile-batch-migration", ConversationID: "room", Direction: "inbound", MsgType: model.MsgTypeText, Content: "hello", CreatedAt: time.Now()}
	if err := database.Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	entry, found := registry.Get("v3.147.0")
	if !found {
		t.Fatal("v3.147.0 migration not registered")
	}
	for range 2 {
		if err := entry.Up(ctx); err != nil {
			t.Fatalf("up: %v", err)
		}
	}
	for _, table := range []string{"profile_subject_progress", "profile_batches", "profile_batch_members", "customer_profile_tasks"} {
		if !database.Migrator().HasTable(table) {
			t.Fatalf("missing table %s", table)
		}
	}
	for _, column := range []string{"batch_id", "subject_key", "partition", "policy_version", "received_at"} {
		if !database.Migrator().HasColumn(&model.CustomerProfileTask{}, column) {
			t.Fatalf("missing task column %s", column)
		}
	}
	if err := entry.Down(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"profile_subject_progress", "profile_batches", "profile_batch_members"} {
		if !database.Migrator().HasTable(table) {
			t.Fatalf("rollback dropped %s", table)
		}
	}
	var preserved model.MessageHub
	if err := database.First(&preserved, hub.ID).Error; err != nil || preserved.MsgID != hub.MsgID || preserved.Content != hub.Content {
		t.Fatalf("existing message changed: %+v err=%v", preserved, err)
	}
}
