package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainNotificationTemplateCreateActionMigrationIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantID := uint(912187)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := NewSupplyChainMigration(database).Up(tenant.WithSystemScope(ctx)); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainNotificationTemplateCreateActionMigration(database)
	for attempt := range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatalf("migration Up attempt %d: %v", attempt+1, err)
		}
	}
	var definition string
	if err := database.Raw(
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'ck_supply_chain_template_release_action' AND conrelid = 'supply_chain_notification_template_releases'::regclass`,
	).Scan(&definition).Error; err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"create", "publish", "rollback", "disable"} {
		if !strings.Contains(definition, "'"+action+"'") {
			t.Fatalf("release action constraint definition %q missing %s", definition, action)
		}
	}
	validRelease := model.SupplyChainNotificationTemplateRelease{
		ID: "migration-create-valid", TenantID: tenantID, TemplateKey: "wecom",
		Action: "create", FromVersion: 0, ToVersion: 1, ActorUserID: 9, Reason: "draft creation",
	}
	if err := database.WithContext(ctx).Create(&validRelease).Error; err != nil {
		t.Fatalf("create action must satisfy release constraint: %v", err)
	}
	invalidRelease := model.SupplyChainNotificationTemplateRelease{
		ID: "migration-create-invalid", TenantID: tenantID, TemplateKey: "wecom",
		Action: "archive", FromVersion: 0, ToVersion: 1, ActorUserID: 9, Reason: "illegal action",
	}
	if err := database.WithContext(ctx).Create(&invalidRelease).Error; err == nil {
		t.Fatal("illegal release action must be rejected by constraint")
	}
}
