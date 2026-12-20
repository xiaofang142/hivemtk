package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainAccountGroupSnapshotIdentityIndexMigrationRepairsUniqueIndex(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912181)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`DROP INDEX IF EXISTS uq_supply_chain_group_snapshot`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`CREATE UNIQUE INDEX uq_supply_chain_group_snapshot ON supply_chain_account_group_snapshots (tenant_id, channel_account_id, group_id, group_version, employee_user_id)`).Error; err != nil {
		t.Fatal(err)
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: 912181, GroupID: "snapshot-index-group", Version: 1, CreatedBy: 23}
	if err := database.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainAccountGroupSnapshotIdentityIndexMigration(database)
	for range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var indexedColumns string
	if err := database.Raw(`SELECT string_agg(a.attname, ',' ORDER BY array_position(i.indkey, a.attnum))
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = 'supply_chain_account_group_snapshots'::regclass
		AND i.indexrelid = 'uq_supply_chain_group_snapshot'::regclass`).Scan(&indexedColumns).Error; err != nil {
		t.Fatal(err)
	}
	expected := "tenant_id,channel_account_id,group_id,group_version,employee_user_id,identity_source"
	if indexedColumns != expected {
		t.Fatalf("snapshot unique index columns=%q, want %q", indexedColumns, expected)
	}
	for _, source := range []string{"wecom", "feishu"} {
		snapshot := model.SupplyChainAccountGroupSnapshot{
			TenantID: 912181, ChannelAccountID: "4", GroupID: group.GroupID, GroupVersion: 1,
			EmployeeUserID: 18, ChannelIdentity: "synthetic-" + source, IdentitySource: source,
		}
		if err := database.Create(&snapshot).Error; err != nil {
			t.Fatalf("insert snapshot for identity source %s: %v", source, err)
		}
	}
}
