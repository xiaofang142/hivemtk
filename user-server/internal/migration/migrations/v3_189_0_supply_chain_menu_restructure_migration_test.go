package migrations

import (
	"context"
	"sort"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainMenuRestructureMigration_CleansLegacyAndGrantsExistingRoles(t *testing.T) {
	database := testutil.NewTestDB(t, &model.RoleMenuPermission{})
	rows := []model.RoleMenuPermission{
		{TenantID: 1, RoleCode: model.SystemRoleCodeCustomerService, MenuKey: "customer360"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeCustomerService, MenuKey: "inbox"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeCustomerService, MenuKey: "permissionManage"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeStaff, MenuKey: "customer360"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeStaff, MenuKey: "businessAccountAuth"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeStaff, MenuKey: "supplyChain"},
		{TenantID: 1, RoleCode: "viewer", MenuKey: "customer360"},
		{TenantID: 1, RoleCode: "viewer", MenuKey: "permissionManage"},
		{TenantID: 1, RoleCode: model.SystemRoleCodeAdmin, MenuKey: "permissionManage"},
		{TenantID: 1, RoleCode: "manager", MenuKey: "supplyChain"},
		{TenantID: 1, RoleCode: "manager", MenuKey: "keepMe"},
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatalf("seed role_menu_permissions: %v", err)
	}
	m := NewSupplyChainMenuRestructureMigration(database)
	for attempt := 1; attempt <= 2; attempt++ {
		if err := m.Up(context.Background()); err != nil {
			t.Fatalf("migration Up attempt %d: %v", attempt, err)
		}
	}
	var stored []model.RoleMenuPermission
	if err := database.Order("role_code, menu_key").Find(&stored).Error; err != nil {
		t.Fatalf("load grants: %v", err)
	}
	got := make([]string, 0, len(stored))
	for _, row := range stored {
		got = append(got, row.RoleCode+"|"+row.MenuKey)
	}
	sort.Strings(got)
	want := []string{
		"customer_service|customer360",
		"customer_service|customer360SupplyChain",
		"customer_service|inbox",
		"customer_service|supplyChainWorkspace",
		"manager|keepMe",
		"staff|customer360",
		"staff|customer360SupplyChain",
		"staff|supplyChainWorkspace",
		"viewer|customer360",
	}
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("grants after migration mismatch: got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("grants after migration mismatch at %d: got=%v want=%v", i, got, want)
		}
	}
	for _, key := range []string{"customer360SupplyChain", "supplyChainConfig", "supplyChainWorkspace"} {
		if _, ok := model.EligibleMenuKeys(model.SystemRoleCodeAdmin)[key]; !ok {
			t.Fatalf("admin should remain eligible for %s", key)
		}
	}
}

func TestSupplyChainMenuRestructureMigration_EmptyTableLeavesSeedingPath(t *testing.T) {
	database := testutil.NewTestDB(t, &model.RoleMenuPermission{})
	m := NewSupplyChainMenuRestructureMigration(database)
	if err := m.Up(context.Background()); err != nil {
		t.Fatalf("migration Up on empty table: %v", err)
	}
	var count int64
	if err := database.Model(&model.RoleMenuPermission{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("empty table must remain empty so default seeding still runs, got %d rows", count)
	}
}

func TestSupplyChainMenuRestructureMigration_MissingTableIsNoop(t *testing.T) {
	database := testutil.NewTestDB(t, &model.RoleMenuPermission{})
	if err := database.Migrator().DropTable(&model.RoleMenuPermission{}); err != nil {
		t.Fatal(err)
	}
	if err := NewSupplyChainMenuRestructureMigration(database).Up(context.Background()); err != nil {
		t.Fatalf("missing table should be a noop: %v", err)
	}
}

func TestSupplyChainMenuRestructureMigration_RegisteredAndMeta(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.189.0")
	if !ok {
		t.Fatal("v3.189.0 is not registered")
	}
	if _, ok := registered.(*SupplyChainMenuRestructureMigration); !ok {
		t.Fatalf("v3.189.0 has unexpected type %T", registered)
	}
	m := NewSupplyChainMenuRestructureMigration(nil)
	if m.Version() != "v3.189.0" || m.Name() == "" || m.Description() == "" {
		t.Fatalf("migration metadata invalid: %v %v %v", m.Version(), m.Name(), m.Description())
	}
	if err := m.Up(context.Background()); err == nil {
		t.Fatal("nil db must be rejected")
	}
}
