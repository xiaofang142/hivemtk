package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func newTenantEditionRepoFixture(t *testing.T) (*gorm.DB, *TenantEditionRepository) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if database == nil {
		t.Fatal("测试库不可用")
	}
	return database, NewTenantEditionRepository(database)
}

func TestTenantEditionRepositoryRoundTrip(t *testing.T) {
	_, repo := newTenantEditionRepoFixture(t)
	ctx := tenant.WithTenantID(context.Background(), 21)

	if _, found, err := repo.Get(ctx, 21); err != nil || found {
		t.Fatalf("初始应为空: found=%v err=%v", found, err)
	}
	if err := repo.Upsert(ctx, 21, "custom", 7); err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	if v, found, err := repo.Get(ctx, 21); err != nil || !found || v != "custom" {
		t.Fatalf("应读到 custom: v=%s found=%v err=%v", v, found, err)
	}
	if err := repo.Upsert(ctx, 21, "opensource", 8); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if v, found, err := repo.Get(ctx, 21); err != nil || !found || v != "opensource" {
		t.Fatalf("更新后应读到 opensource: v=%s found=%v err=%v", v, found, err)
	}
	deleted, err := repo.Delete(ctx, 21)
	if err != nil || !deleted {
		t.Fatalf("删除失败: deleted=%v err=%v", deleted, err)
	}
	if deleted, err := repo.Delete(ctx, 21); err != nil || deleted {
		t.Fatalf("重复删除应为空操作: deleted=%v err=%v", deleted, err)
	}
	if _, found, err := repo.Get(ctx, 21); err != nil || found {
		t.Fatalf("删除后应为空: found=%v err=%v", found, err)
	}
}

func TestTenantEditionRepositoryRequiresTenantInMultiTenantMode(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	database, repo := newTenantEditionRepoFixture(t)
	ctx7 := tenant.WithTenantID(context.Background(), 7)
	ctx8 := tenant.WithTenantID(context.Background(), 8)

	if err := repo.Upsert(ctx7, 7, "custom", 1); err != nil {
		t.Fatalf("租户7写入失败: %v", err)
	}
	if v, found, err := repo.Get(ctx7, 7); err != nil || !found || v != "custom" {
		t.Fatalf("租户7应读到 custom: v=%s found=%v err=%v", v, found, err)
	}
	if _, found, err := repo.Get(ctx8, 8); err != nil || found {
		t.Fatalf("租户8不应读到租户7的设置: found=%v err=%v", found, err)
	}
	if _, _, err := repo.Get(context.Background(), 7); err == nil {
		t.Fatal("多租户下无租户 ctx 必须 fail-closed")
	}

	inspectCtx := tenant.WithSystemScope(context.Background())
	var rows []model.TenantEditionSetting
	if err := database.WithContext(inspectCtx).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].TenantID != 7 {
		t.Fatalf("应只有租户7一行，实际 %+v", rows)
	}
}
