package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupRetentionRepoTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.NewTestDB(t, &model.APILog{}, &model.LayerDecisionLog{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	return db
}

func TestDeleteBeforeBatch_TTLBoundary(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	cutoff := time.Now().Add(-30 * 24 * time.Hour).Truncate(time.Microsecond)
	rows := []model.APILog{
		{CreatedAt: cutoff},
		{CreatedAt: cutoff.Add(time.Microsecond)},
		{CreatedAt: cutoff.Add(-time.Microsecond)},
		{CreatedAt: cutoff.Add(-24 * time.Hour)},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	n, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", cutoff, 100)
	if err != nil {
		t.Fatalf("DeleteBeforeBatch: %v", err)
	}
	if n != 2 {
		t.Fatalf("删除行数 = %d, want 2（窗外两行；恰在 cutoff 的行必须保留）", n)
	}
	var kept int64
	if err := db.Model(&model.APILog{}).Count(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if kept != 2 {
		t.Fatalf("存活行数 = %d, want 2（cutoff 当行 + 窗内行）", kept)
	}
	var atCutoff int64
	if err := db.Model(&model.APILog{}).Where("created_at = ?", cutoff).Count(&atCutoff).Error; err != nil {
		t.Fatal(err)
	}
	if atCutoff != 1 {
		t.Fatalf("恰在窗上沿的行被误删 = %d, want 保留 1", atCutoff)
	}
}

func TestDeleteBeforeBatch_BatchCapPerStatement(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	now := time.Now()
	total := 8
	rows := make([]model.APILog, 0, total)
	for i := 0; i < total; i++ {
		rows = append(rows, model.APILog{CreatedAt: now.Add(-40 * 24 * time.Hour)})
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	const batchLimit = 3
	n, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", now.Add(-30*24*time.Hour), batchLimit)
	if err != nil {
		t.Fatalf("DeleteBeforeBatch: %v", err)
	}
	if n != batchLimit {
		t.Fatalf("单语句删除行数 = %d, want %d（单轮上限必须生效，防长事务锁）", n, batchLimit)
	}
	var left int64
	if err := db.Model(&model.APILog{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != int64(total-batchLimit) {
		t.Fatalf("剩余行数 = %d, want %d", left, total-batchLimit)
	}
}

func TestDeleteBeforeBatch_IdempotentRerun(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	now := time.Now()
	cutoff := now.Add(-30 * 24 * time.Hour)
	old := []model.APILog{{CreatedAt: now.Add(-31 * 24 * time.Hour)}, {CreatedAt: now.Add(-32 * 24 * time.Hour)}}
	if err := db.Create(&old).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	if _, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", cutoff, 100); err != nil {
		t.Fatalf("首轮: %v", err)
	}
	n2, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", cutoff, 100)
	if err != nil {
		t.Fatalf("重跑: %v", err)
	}
	if n2 != 0 {
		t.Fatalf("幂等重跑应删 0 行，实际 %d", n2)
	}
}

func TestDeleteBeforeBatch_OffModePreservesOtherTenants(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previous) })
	now := time.Now()
	rows := []model.APILog{
		{TenantID: 7, CreatedAt: now.Add(-10 * 24 * time.Hour)},
		{TenantID: 7, CreatedAt: now.Add(-40 * 24 * time.Hour)},
		{TenantID: 8, CreatedAt: now.Add(-40 * 24 * time.Hour)},
		{TenantID: 8, CreatedAt: now.Add(-10 * 24 * time.Hour)},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	if n, err := repo.DeleteBeforeBatch(tenant.WithTenantID(context.Background(), 7), model.APILog{}, "created_at", now.Add(-30*24*time.Hour), 100); err != nil || n != 1 {
		t.Fatalf("本租户窗外删除数=%d，错误=%v，预期1行且无错", n, err)
	}

	var aIn, bIn int64
	if err := db.Model(&model.APILog{}).Where("tenant_id = ? AND created_at >= ?", 7, now.Add(-30*24*time.Hour)).Count(&aIn).Error; err != nil {
		t.Fatal(err)
	}
	if aIn != 1 {
		t.Fatalf("A 租户窗内行被误删 = %d, want 保留 1", aIn)
	}
	if err := db.Model(&model.APILog{}).Where("tenant_id = ? AND created_at >= ?", 8, now.Add(-30*24*time.Hour)).Count(&bIn).Error; err != nil {
		t.Fatal(err)
	}
	if bIn != 1 {
		t.Fatalf("B 租户窗内行被误删 = %d, want 保留 1", bIn)
	}
	var bOut int64
	if err := db.Unscoped().Model(&model.APILog{}).Where("tenant_id = ? AND created_at < ?", 8, now.Add(-30*24*time.Hour)).Count(&bOut).Error; err != nil {
		t.Fatal(err)
	}
	if bOut != 1 {
		t.Fatalf("B 租户窗外行被误删，存留=%d，预期1", bOut)
	}
}

func TestDeleteBeforeBatch_UnscopedPhysicalDelete(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	now := time.Now()
	if err := db.Create(&model.LayerDecisionLog{CreatedAt: now.Add(-40 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed row: %v", err)
	}

	if _, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.LayerDecisionLog{}, "created_at", now.Add(-30*24*time.Hour), 100); err != nil {
		t.Fatalf("DeleteBeforeBatch: %v", err)
	}

	var physical int64
	if err := db.Unscoped().Model(&model.LayerDecisionLog{}).Count(&physical).Error; err != nil {
		t.Fatal(err)
	}
	if physical != 0 {
		t.Fatalf("软删列表应被物理删除（保留清理回收空间），残留 %d 行", physical)
	}
}

func TestDeleteBeforeBatch_ZeroBatchLimitDeletesNothing(t *testing.T) {
	db := setupRetentionRepoTestDB(t)
	repo := NewRetentionCleanupRepoWithDB(db)

	now := time.Now()
	if err := db.Create(&model.APILog{CreatedAt: now.Add(-40 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed row: %v", err)
	}

	n, err := repo.DeleteBeforeBatch(tenant.ContextWithDefault(context.Background()), model.APILog{}, "created_at", now.Add(-30*24*time.Hour), 0)
	if err != nil {
		t.Fatalf("batchLimit=0: %v", err)
	}
	if n != 0 {
		t.Fatalf("batchLimit=0 应不删任何行（配置错误不无界删除），实际 %d", n)
	}
	var kept int64
	if err := db.Model(&model.APILog{}).Count(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if kept != 1 {
		t.Fatalf("行被误删 = %d, want 保留 1", kept)
	}
}
