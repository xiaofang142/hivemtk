package migrations

import (
	"context"
	"reflect"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestBridgeLeadTaskGroupCodeMigrationBackfillsAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeLeadTask{})
	if err := database.Exec("ALTER TABLE bridge_lead_tasks ADD COLUMN channel varchar(30) NOT NULL DEFAULT ''").Error; err != nil {
		t.Fatalf("add legacy channel column: %v", err)
	}
	rows := []struct {
		hubID        uint
		channel      string
		accountID    string
		conversation string
	}{
		{1, "douyin", "a1", "c1"},
		{2, "telegram", "a2", "c2"},
		{3, "unknown_legacy", "a3", "c3"},
	}
	for _, row := range rows {
		if err := database.Exec("INSERT INTO bridge_lead_tasks (tenant_id, hub_id, channel, account_id, conversation_id, status) VALUES (7, ?, ?, ?, ?, 'pending')", row.hubID, row.channel, row.accountID, row.conversation).Error; err != nil {
			t.Fatalf("seed bridge lead task: %v", err)
		}
	}
	m := NewBridgeLeadTaskGroupCodeMigration(database)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up second run: %v", err)
	}
	want := map[uint]string{1: "sagex", 2: "telegram", 3: "custom"}
	for hubID, expected := range want {
		var groupCode string
		if err := database.Model(&model.BridgeLeadTask{}).Where("tenant_id = 7 AND hub_id = ?", hubID).Select("group_code").Scan(&groupCode).Error; err != nil {
			t.Fatalf("read group_code hub %d: %v", hubID, err)
		}
		if groupCode != expected {
			t.Fatalf("hub %d group_code=%q want=%q", hubID, groupCode, expected)
		}
	}
	var legacyColumnCount int64
	if err := database.Raw("SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'bridge_lead_tasks' AND column_name = 'channel'").Scan(&legacyColumnCount).Error; err != nil {
		t.Fatalf("query legacy column count: %v", err)
	}
	if legacyColumnCount != 0 {
		t.Fatalf("legacy channel column remains, count=%d", legacyColumnCount)
	}
	var nilMigration *BridgeLeadTaskGroupCodeMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewBridgeLeadTaskGroupCodeMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewBridgeLeadTaskGroupCodeMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.207.0")
	if _, matches := registered.(*BridgeLeadTaskGroupCodeMigration); !ok || !matches {
		t.Fatalf("v3.207.0 must be registered, got exists=%t type=%T", ok, registered)
	}
	if registered.Version() != "v3.207.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %#v", registered)
	}
	if reflect.TypeOf(registered).String() != "*migrations.BridgeLeadTaskGroupCodeMigration" {
		t.Fatalf("unexpected registered type: %T", registered)
	}
}
