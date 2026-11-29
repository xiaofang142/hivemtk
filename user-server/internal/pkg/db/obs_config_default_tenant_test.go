// obs_config_default_tenant_test.go F-S019-04：obs_config 的「单默认」守卫必须是
// 租户维度 —— 每个租户各允许一条 is_default=true，同租户第二条仍被库拒绝；
// 存量清重也按租户各留 GetDefault 会选中的最早一条；旧的全局索引在钩子里升级掉。
package db

import (
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func s019InsertObs(t *testing.T, gdb *gorm.DB, tenantID uint, name string, isDefault bool, createdAt time.Time) {
	t.Helper()
	row := model.ObsConfig{
		TenantID: tenantID, Name: name, Provider: model.ObsProviderLocal,
		AccessKey: "ak", SecretKey: "sk", Bucket: "b",
		Status: model.ObsStatusActive, MaxSize: 1 << 20, MaxCount: 10,
		IsDefault: isDefault, CreatedAt: createdAt,
	}
	if err := gdb.Create(&row).Error; err != nil {
		t.Fatalf("插入 %s(tenant=%d) 失败: %v", name, tenantID, err)
	}
}

func TestS019ObsDefaultIndex_OneDefaultPerTenant(t *testing.T) {
	gdb := testutil.NewTestDB(t)
	if gdb == nil {
		t.Fatal("测试库不可达")
	}
	batchMObsConfigTable(t, gdb)
	postMigrateObsDefaultUniqueIndex(gdb)

	now := time.Now()
	s019InsertObs(t, gdb, 101, "s019-a", true, now)
	// 第二个租户的默认：全局唯一索引下会 23505，这里必须成功。
	s019InsertObs(t, gdb, 102, "s019-b", true, now)

	// 同一租户内第二条默认仍要被库拒绝（插入侧 + 提升侧）。
	if err := gdb.Create(&model.ObsConfig{
		TenantID: 101, Name: "s019-a-second", Provider: model.ObsProviderLocal,
		AccessKey: "ak", SecretKey: "sk", Bucket: "b",
		Status: model.ObsStatusActive, MaxSize: 1 << 20,
		IsDefault: true, CreatedAt: now,
	}).Error; err == nil {
		t.Error("同一租户的第二条 is_default=true 插入成功 —— 租户内唯一没有生效")
	}
	s019InsertObs(t, gdb, 102, "s019-b-other", false, now)
	if err := gdb.Model(&model.ObsConfig{}).Where("name = ?", "s019-b-other").
		Update("is_default", true).Error; err == nil {
		t.Error("同一租户内把非默认行提成默认成功 —— 唯一索引对 UPDATE 没生效")
	}

	var defs int64
	if err := gdb.Model(&model.ObsConfig{}).Where("is_default = ?", true).Count(&defs).Error; err != nil {
		t.Fatal(err)
	}
	if defs != 2 {
		t.Errorf("默认行总数 = %d，期望 2（两个租户各一条）", defs)
	}
}

func TestS019ObsDefaultIndex_DedupKeepsOldestPerTenant(t *testing.T) {
	gdb := testutil.NewTestDB(t)
	if gdb == nil {
		t.Fatal("测试库不可达")
	}
	batchMObsConfigTable(t, gdb)

	base := time.Now().Add(-time.Hour)
	// 每个租户各有两条默认，且插入顺序与 created_at 顺序相反。
	s019InsertObs(t, gdb, 201, "s019-201-newest", true, base.Add(20*time.Minute))
	s019InsertObs(t, gdb, 201, "s019-201-oldest", true, base)
	s019InsertObs(t, gdb, 202, "s019-202-newest", true, base.Add(20*time.Minute))
	s019InsertObs(t, gdb, 202, "s019-202-oldest", true, base)

	postMigrateObsDefaultUniqueIndex(gdb)

	if got := batchMDefaults(t, gdb); len(got) != 2 ||
		got[0] != "s019-201-oldest" || got[1] != "s019-202-oldest" {
		t.Errorf("清重后默认行 = %v，期望每个租户各保留自己的最早一条 [s019-201-oldest s019-202-oldest]", got)
	}
	var total int64
	if err := gdb.Model(&model.ObsConfig{}).Count(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Errorf("清重后总行数 = %d，期望 4（只降级、不删行）", total)
	}
}

func TestS019ObsDefaultIndex_UpgradesLegacyGlobalIndex(t *testing.T) {
	gdb := testutil.NewTestDB(t)
	if gdb == nil {
		t.Fatal("测试库不可达")
	}
	batchMObsConfigTable(t, gdb)
	// 旧版钩子留下的全局索引（TENANT_MODE=on 的客户升级前就是它）。
	if err := gdb.Exec(`CREATE UNIQUE INDEX idx_obs_config_single_default
		ON obs_config (is_default) WHERE is_default`).Error; err != nil {
		t.Fatalf("建旧版全局索引失败: %v", err)
	}
	now := time.Now()
	s019InsertObs(t, gdb, 301, "s019-301", true, now)

	postMigrateObsDefaultUniqueIndex(gdb)

	s019InsertObs(t, gdb, 302, "s019-302", true, now)
	var def string
	row := gdb.Raw(`SELECT pg_get_indexdef(i.indexrelid)
		FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid
		WHERE ic.relname = 'idx_obs_config_single_default'`).Row()
	if err := row.Scan(&def); err != nil {
		t.Fatalf("读取索引定义失败: %v", err)
	}
	if !strings.Contains(def, "tenant_id") {
		t.Errorf("升级后索引定义仍不含 tenant_id: %s", def)
	}
}
