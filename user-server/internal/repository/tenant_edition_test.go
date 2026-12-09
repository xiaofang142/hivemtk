package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

const (
	editionTenantA = uint(91)
	editionTenantB = uint(92)
)

func editionSetupDB(t *testing.T) *gorm.DB {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if db == nil {
		t.Fatal("测试库不可达：版本类型租户隔离无法验证")
	}
	return db
}

func TestTenantEditionRepository_PerTenantAndIsolated(t *testing.T) {
	db := editionSetupDB(t)
	repo := NewTenantEditionRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), editionTenantA)
	ctxB := tenant.WithTenantID(context.Background(), editionTenantB)

	missing, err := repo.Get(ctxA, editionTenantA)
	if err != nil || missing != nil {
		t.Fatalf("未设置时应返回 (nil,nil)：row=%+v err=%v", missing, err)
	}

	if err := repo.Upsert(ctxA, editionTenantA, "custom", 7); err != nil {
		t.Fatalf("租户 A 写入失败: %v", err)
	}
	if err := repo.Upsert(ctxB, editionTenantB, "opensource", 8); err != nil {
		t.Fatalf("租户 B 写入失败: %v", err)
	}
	if err := repo.Upsert(ctxA, editionTenantA, "opensource", 9); err != nil {
		t.Fatalf("租户 A 覆盖写失败: %v", err)
	}

	rowA, err := repo.Get(ctxA, editionTenantA)
	if err != nil || rowA == nil || rowA.VersionType != "opensource" || rowA.UpdatedBy != 9 {
		t.Fatalf("租户 A 读回 %+v err=%v，期望覆盖后的 opensource/9", rowA, err)
	}
	rowB, err := repo.Get(ctxB, editionTenantB)
	if err != nil || rowB == nil || rowB.VersionType != "opensource" || rowB.UpdatedBy != 8 {
		t.Fatalf("租户 B 读回 %+v err=%v，期望自己的 opensource/8", rowB, err)
	}

	crossed, err := repo.Get(ctxA, editionTenantB)
	if err != nil || crossed != nil {
		t.Fatalf("租户 A 不得读到租户 B 的版本类型：row=%+v err=%v", crossed, err)
	}
}
