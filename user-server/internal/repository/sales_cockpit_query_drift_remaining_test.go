package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func TestRemainingStatDrift_SalesCockpitCountsSOPStatusWithoutChangingReachState(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.SOPExecution{}, &model.ReachJob{})
	ctx := tenant.WithTenantID(context.Background(), 851)
	foreignCtx := tenant.WithTenantID(context.Background(), 852)
	now := time.Now().UTC().Truncate(time.Microsecond)
	since := now.Add(-time.Hour)
	for _, fixture := range []struct {
		ctx       context.Context
		status    string
		createdAt time.Time
		deleted   bool
	}{
		{ctx, "running", now, false},
		{ctx, "pending", now, false},
		{ctx, "completed", since, false},
		{ctx, "failed", now, false},
		{ctx, "running", since.Add(-time.Second), false},
		{ctx, "running", now, true},
		{foreignCtx, "running", now, false},
	} {
		execution := &model.SOPExecution{SOPID: 1, CustomerID: "customer", Status: fixture.status, CreatedAt: fixture.createdAt}
		if fixture.deleted {
			execution.DeletedAt = gorm.DeletedAt{Time: now, Valid: true}
		}
		if err := database.WithContext(fixture.ctx).Create(execution).Error; err != nil {
			t.Fatalf("写入 SOP 执行失败: %v", err)
		}
	}
	for _, rowCtx := range []context.Context{ctx, foreignCtx} {
		if err := database.WithContext(rowCtx).Create(&model.ReachJob{
			PipelineID: 1, Payload: model.JSONMap{}, State: "pending", CreatedAt: now,
		}).Error; err != nil {
			t.Fatalf("写入触达任务失败: %v", err)
		}
	}
	repo := NewSalesCockpitRepositoryWithDB(database)
	legacyCondition := "created_at >= ? AND (state IN ('running','pending','completed') OR status IN ('running','pending','completed'))"
	if got := repo.CountWhere(ctx, "sop_executions", legacyCondition, since); got != 3 {
		t.Fatalf("旧调用方 SOP 计数期望 3，实际 %d", got)
	}
	got, err := repo.CountWhereWithError(ctx, "sop_executions", "created_at >= ? AND status IN ?", since, []string{"running", "pending", "completed"})
	if err != nil || got != 3 {
		t.Fatalf("真实状态条件期望 3，实际 %d，错误 %v", got, err)
	}
	if got := repo.CountWhere(ctx, "reach_jobs", "created_at >= ? AND state IS NOT NULL", since); got != 1 {
		t.Fatalf("触达任务仍应使用 state 且隔离租户，期望 1，实际 %d", got)
	}
	if _, err := repo.CountWhereWithError(context.Background(), "sop_executions", legacyCondition, since); err == nil {
		t.Fatal("缺少租户上下文时必须返回错误")
	}
	if _, err := repo.CountWhereWithError(ctx, "sop_executions", "unknown_state = ?", "running"); err == nil {
		t.Fatal("非兼容谓词的字段错误必须返回")
	}
	if _, err := NewSalesCockpitRepositoryWithDB(nil).CountWhereWithError(ctx, "sop_executions", ""); err == nil {
		t.Fatal("数据库未装配时必须返回错误")
	}
}
