package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestT03_GetByCode_SeesGlobalGroupUnderTenantScope(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.SetMode(tenant.ModeOff)
		tenant.ResetRegistryForTest()
	})

	db := testutil.NewTestDB(t, &model.ChannelGroup{})
	if db == nil {
		t.Fatal("测试库不可达：本测试不 Skip（跳过等于没锁 409 回归）")
	}

	const code = "t03_global_preset_code"
	sysCtx := tenant.WithSystemScope(context.Background())
	if err := db.WithContext(sysCtx).Exec(
		`INSERT INTO channel_groups (tenant_id, code, name, enabled) VALUES (0, ?, '全局预设', true)`, code,
	).Error; err != nil {
		t.Fatalf("播种全局分组行失败: %v", err)
	}

	repo := NewChannelGroupRepositoryWithDB(db)
	tenantCtx := tenant.WithTenantID(context.Background(), 18)
	got, err := repo.GetByCode(tenantCtx, code)
	if err != nil {
		t.Fatalf("GetByCode 不应报错: %v", err)
	}
	if got == nil {
		t.Fatal("租户上下文下 GetByCode 必须读到 tenant_id=0 的全局分组行；返回 nil 说明漏了系统作用域")
	}
	if got.Code != code || got.TenantID != 0 {
		t.Fatalf("读到的不是全局分组行: %+v", got)
	}
}
