package migrations

import (
	"context"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestSupplyChainAccountGroupsMigrationDefinesVersionedTables(t *testing.T) {
	migration := NewSupplyChainAccountGroupsMigration(nil)
	if migration.Version() != "v3.167.0" {
		t.Fatalf("migration version should be v3.167.0, got %s", migration.Version())
	}
	parser := &sync.Map{}
	for _, entry := range []struct {
		model  any
		table  string
		fields []string
	}{{&model.SupplyChainAccountNotificationGroup{}, "supply_chain_account_notification_groups", []string{"TenantID", "GroupID", "Version"}}, {&model.SupplyChainAccountGroupAssignment{}, "supply_chain_account_group_assignments", []string{"TenantID", "ChannelAccountID", "GroupID", "GroupVersion"}}, {&model.SupplyChainAccountGroupSnapshot{}, "supply_chain_account_group_snapshots", []string{"TenantID", "ChannelAccountID", "GroupID", "GroupVersion", "EmployeeUserID"}}, {&model.SupplyChainAccountGroupAudit{}, "supply_chain_account_group_audits", []string{"TenantID", "ActorUserID", "Action", "Reason", "AccountIDsJSON", "OldGroupVersion", "NewGroupVersion"}}} {
		parsed, err := schema.Parse(entry.model, parser, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		if parsed.Table != entry.table {
			t.Fatalf("expected table %s, got %s", entry.table, parsed.Table)
		}
		for _, field := range entry.fields {
			if parsed.LookUpField(field) == nil {
				t.Fatalf("model %s missing field %s", parsed.Table, field)
			}
		}
	}
}

func TestSupplyChainAccountGroupsMigrationRejectsNilDatabase(t *testing.T) {
	if err := NewSupplyChainAccountGroupsMigration(nil).Up(context.Background()); err == nil {
		t.Fatal("migration should reject a nil database")
	}
}

func TestSupplyChainAccountGroupsMigrationEnforcesTenantCompositeReferences(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912008)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: 912008, GroupID: "existing-tenant-group", Version: 1, CreatedBy: 23}
	if err := database.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	orphanAssignment := model.SupplyChainAccountGroupAssignment{TenantID: 912008, ChannelAccountID: "orphan-assignment-account", GroupID: "missing-group", GroupVersion: 1}
	supplyChainAssertReferenceRejected(t, database, &orphanAssignment, "assignment must not reference a missing notification group")
	crossTenantAssignment := model.SupplyChainAccountGroupAssignment{TenantID: 912009, ChannelAccountID: "cross-tenant-account", GroupID: group.GroupID, GroupVersion: 1}
	supplyChainAssertReferenceRejected(t, database, &crossTenantAssignment, "assignment must not reference another tenant's notification group")
	orphanSnapshot := model.SupplyChainAccountGroupSnapshot{TenantID: 912008, ChannelAccountID: "orphan-snapshot-account", GroupID: "missing-group", GroupVersion: 1, EmployeeUserID: 24, ChannelIdentity: "synthetic", IdentitySource: "wecom"}
	supplyChainAssertReferenceRejected(t, database, &orphanSnapshot, "member snapshot must not reference a missing notification group")
	crossTenantSnapshot := model.SupplyChainAccountGroupSnapshot{TenantID: 912009, ChannelAccountID: "cross-tenant-snapshot-account", GroupID: group.GroupID, GroupVersion: 1, EmployeeUserID: 24, ChannelIdentity: "synthetic", IdentitySource: "wecom"}
	supplyChainAssertReferenceRejected(t, database, &crossTenantSnapshot, "member snapshot must not reference another tenant's notification group")
	orphanAudit := model.SupplyChainAccountGroupAudit{TenantID: 912008, GroupID: "missing-group", ActorUserID: 23, Action: "members_replace", Reason: "synthetic", AccountIDsJSON: `["1"]`, OldMemberIDsJSON: `[]`, NewMemberIDsJSON: `[23]`, OldGroupVersion: 0, NewGroupVersion: 1}
	supplyChainAssertReferenceRejected(t, database, &orphanAudit, "audit record must not reference a missing notification group")
}

func supplyChainAssertReferenceRejected(t *testing.T, database *gorm.DB, value any, message string) {
	t.Helper()
	insertError := database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		return transaction.Create(value).Error
	})
	if insertError == nil {
		t.Fatal(message)
	}
}

func TestSupplyChainAccountGroupsMigrationCreatesVersionedGroupSchema(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912004)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainAccountGroupsMigration(database)
	for range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{
		"supply_chain_account_notification_groups",
		"supply_chain_account_group_assignments",
		"supply_chain_account_group_snapshots",
		"supply_chain_account_group_audits",
	} {
		if !database.Migrator().HasTable(table) {
			t.Errorf("versioned account-group table missing: %s", table)
		}
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: 912004, GroupID: "synthetic-shared-group", Version: 1, CreatedBy: 23}
	if err := database.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	assignment := model.SupplyChainAccountGroupAssignment{TenantID: 912004, ChannelAccountID: "31", GroupID: group.GroupID, GroupVersion: group.Version}
	if err := database.Create(&assignment).Error; err != nil {
		t.Fatal(err)
	}
	duplicateAccountAssignment := model.SupplyChainAccountGroupAssignment{TenantID: 912004, ChannelAccountID: "31", GroupID: group.GroupID, GroupVersion: group.Version}
	if err := database.Create(&duplicateAccountAssignment).Error; err == nil {
		t.Fatal("an account must map to at most one notification group per tenant")
	}
	duplicateGroup := model.SupplyChainAccountNotificationGroup{TenantID: 912004, GroupID: group.GroupID, Version: 1, CreatedBy: 23}
	if err := database.Create(&duplicateGroup).Error; err == nil {
		t.Fatal("group identity must be unique within a tenant")
	}
	snapshot := model.SupplyChainAccountGroupSnapshot{TenantID: 912004, ChannelAccountID: "31", GroupID: group.GroupID, GroupVersion: 1, EmployeeUserID: 23, ChannelIdentity: "synthetic-employee", IdentitySource: "wecom"}
	if err := database.Create(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	duplicateSnapshot := snapshot
	duplicateSnapshot.ID = 0
	if err := database.Create(&duplicateSnapshot).Error; err == nil {
		t.Fatal("a member identity snapshot must be unique per account-group version")
	}
	audit := model.SupplyChainAccountGroupAudit{TenantID: 912004, GroupID: group.GroupID, ActorUserID: 23, Action: "members_replace", Reason: "synthetic test", AccountIDsJSON: `["31"]`, OldMemberIDsJSON: `[]`, NewMemberIDsJSON: `[23]`, OldGroupVersion: 0, NewGroupVersion: 1}
	if err := database.Create(&audit).Error; err != nil {
		t.Fatal(err)
	}
	var triggerCount int64
	if err := database.Raw("SELECT COUNT(*) FROM pg_trigger WHERE tgname = ? AND tgrelid = 'supply_chain_account_group_audits'::regclass", "tr_supply_chain_group_audit_immutable").Scan(&triggerCount).Error; err != nil {
		t.Fatal(err)
	}
	if triggerCount != 1 {
		t.Fatalf("expected immutable account-group audit trigger, found %d", triggerCount)
	}
	var triggerEnabled string
	if err := database.Raw("SELECT tgenabled FROM pg_trigger WHERE tgname = ? AND tgrelid = 'supply_chain_account_group_audits'::regclass", "tr_supply_chain_group_audit_immutable").Scan(&triggerEnabled).Error; err != nil {
		t.Fatal(err)
	}
	if triggerEnabled != "O" {
		t.Fatalf("account-group audit trigger must be enabled, state=%q", triggerEnabled)
	}
	if err := database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		return transaction.Exec("UPDATE supply_chain_account_group_audits SET reason = ? WHERE id = ?", "changed", audit.ID).Error
	}); err == nil {
		t.Fatal("account-group audit history must be immutable")
	}
}
