package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestTenantConfigParam_HistoryBoundaryCannotBeResetOrOverwritten(t *testing.T) {
	database := testutil.NewTestDB(t, &model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{}, &model.ConfigParam{})
	ctx := tenant.OnlyTenant(context.Background(), 7)
	repo := NewTenantConfigParamRepository(database)
	value := `{"version":1,"phase":"frozen","max_hub_id":"123"}`
	if err := database.WithContext(ctx).Create(&model.TenantConfigParam{TenantID: 7, Group: "smart_cs", Key: "reply_recovery_history_boundary", Value: value}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertOverride(ctx, 7, "smart_cs", "reply_recovery_history_boundary", `{}`, value, 1); err == nil {
		t.Fatal("generic update must reject immutable boundary")
	}
	if _, err := repo.DeleteOverride(ctx, 7, "smart_cs", "reply_recovery_history_boundary", value, `{}`, 1); err == nil {
		t.Fatal("single reset must reject immutable boundary")
	}
	if _, err := repo.BulkDeleteGroup(ctx, 7, "smart_cs", 1); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetByGroupKey(ctx, 7, "smart_cs", "reply_recovery_history_boundary")
	if err != nil || stored.Value != value {
		t.Fatalf("group reset removed boundary: %+v %v", stored, err)
	}
}
