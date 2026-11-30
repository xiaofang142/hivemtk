// obs_config_tenant_default_test.go F-S019-04 的仓储层回归腿：
// 库级守卫改为「每租户最多一条默认」之后，两个租户各自 SetDefault 都必须成功，
// GetDefault 只返回本租户那一条。直接按生产 DDL 建索引（testutil 不跑 post-migrate）。
package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestObsConfigSetDefault_PerTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.ObsConfig{})
	if db == nil {
		t.Fatal("测试库不可达：每租户默认判不了（不 Skip）")
	}
	sys := tenant.WithSystemScope(context.Background())
	if err := db.WithContext(sys).Exec(`DROP INDEX IF EXISTS idx_obs_config_single_default`).Error; err != nil {
		t.Fatalf("清理旧索引失败: %v", err)
	}
	// 与 db.postMigrateObsDefaultUniqueIndex 生产 DDL 同形。
	if err := db.WithContext(sys).Exec(
		`CREATE UNIQUE INDEX idx_obs_config_single_default ON obs_config (tenant_id) WHERE is_default`).Error; err != nil {
		t.Fatalf("建每租户默认索引失败: %v", err)
	}
	// 共享快测库不会被 TRUNCATE 回滚 DDL；不清理会漏给同包的旧用例
	// （obs_config_upload_test.go 用“停用默认”种子 + 新默认，撞 23505）。
	t.Cleanup(func() {
		_ = db.WithContext(sys).Exec(`DROP INDEX IF EXISTS idx_obs_config_single_default`).Error
	})

	repo := NewObsConfigRepositoryWithDB(db)
	const tenantA, tenantB = uint(911), uint(912)
	seed := func(tenantID uint, name string) string {
		row := &model.ObsConfig{
			TenantID: tenantID, Name: name, Provider: model.ObsProviderLocal,
			AccessKey: "ak", SecretKey: "sk", Bucket: "bucket-" + name,
			Status: model.ObsStatusActive,
		}
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("预置租户 %d 的存储配置失败: %v", tenantID, err)
		}
		return row.ID
	}
	idA := seed(tenantA, "s019-tenant-a")
	idB := seed(tenantB, "s019-tenant-b")

	ctxA := tenant.WithTenantID(context.Background(), tenantA)
	ctxB := tenant.WithTenantID(context.Background(), tenantB)
	if err := repo.SetDefault(ctxA, idA); err != nil {
		t.Fatalf("租户 A SetDefault 失败: %v", err)
	}
	// 旧全局索引下这一句会撞 23505 回滚：全实例只允许一个默认。
	if err := repo.SetDefault(ctxB, idB); err != nil {
		t.Fatalf("租户 B SetDefault 失败（索引仍是实例级）: %v", err)
	}

	gotA, err := repo.GetDefault(ctxA)
	if err != nil {
		t.Fatalf("租户 A GetDefault 失败: %v", err)
	}
	if gotA.ID != idA || gotA.TenantID != tenantA {
		t.Errorf("租户 A 默认 = id %s / tenant %d，期望 %s / %d", gotA.ID, gotA.TenantID, idA, tenantA)
	}
	gotB, err := repo.GetDefault(ctxB)
	if err != nil {
		t.Fatalf("租户 B GetDefault 失败: %v", err)
	}
	if gotB.ID != idB || gotB.TenantID != tenantB {
		t.Errorf("租户 B 默认 = id %s / tenant %d，期望 %s / %d", gotB.ID, gotB.TenantID, idB, tenantB)
	}

	// 同一租户内再设第二条默认：旧默认被摘掉，守卫仍是一租户一条。
	idA2 := seed(tenantA, "s019-tenant-a2")
	if err := repo.SetDefault(ctxA, idA2); err != nil {
		t.Fatalf("租户 A 切换默认失败: %v", err)
	}
	var defaultsA int64
	if err := db.WithContext(sys).Model(&model.ObsConfig{}).
		Where("tenant_id = ? AND is_default = ?", tenantA, true).Count(&defaultsA).Error; err != nil {
		t.Fatal(err)
	}
	if defaultsA != 1 {
		t.Errorf("租户 A 默认行数 = %d，期望 1", defaultsA)
	}
}
