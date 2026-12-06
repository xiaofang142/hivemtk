package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func setupRetentionSvcTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.NewTestDB(t, &model.APILog{}, &model.LLMRoutingLog{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	return db
}

func TestRetentionCleaner_RunOnce_MultiSpecWindows(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
		{Table: "llm_routing_logs", Model: model.LLMRoutingLog{}, TimeCol: "created_at", Days: func(context.Context) int { return 90 }, DefaultDays: 90, AutomaticDeletionApproved: true},
	})

	now := time.Now()
	seedA := []model.APILog{
		{CreatedAt: now.Add(-31 * 24 * time.Hour)},
		{CreatedAt: now.Add(-10 * 24 * time.Hour)},
	}
	seedB := []model.LLMRoutingLog{
		{CreatedAt: now.Add(-31 * 24 * time.Hour)},
		{CreatedAt: now.Add(-91 * 24 * time.Hour)},
	}
	if err := db.Create(&seedA).Error; err != nil {
		t.Fatalf("seed rows A: %v", err)
	}
	if err := db.Create(&seedB).Error; err != nil {
		t.Fatalf("seed rows B: %v", err)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 2 {
		t.Fatalf("结果数 = %d, want 2", len(results))
	}
	byTable := map[string]RetentionTableResult{}
	for _, r := range results {
		byTable[r.Table] = r
	}
	if ra := byTable["api_logs"]; ra.Deleted != 1 || ra.Err != nil || ra.Skipped != "" {
		t.Errorf("api_logs = %+v, want Deleted=1 Err=nil Skipped=\"\"", ra)
	}
	if rb := byTable["llm_routing_logs"]; rb.Deleted != 1 || rb.Err != nil || rb.Skipped != "" {
		t.Errorf("llm_routing_logs = %+v, want Deleted=1 Err=nil Skipped=\"\"", rb)
	}

	var aKeep, bKeep int64
	if err := db.Model(&model.APILog{}).Count(&aKeep).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.LLMRoutingLog{}).Count(&bKeep).Error; err != nil {
		t.Fatal(err)
	}
	if aKeep != 1 || bKeep != 1 {
		t.Fatalf("窗内存活 = a:%d b:%d, want 各 1", aKeep, bKeep)
	}
}

func TestRetentionCleaner_InvalidSpecsSkippedNotErrored(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "no_timecol", Model: model.APILog{}, Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
		{Table: "no_model", TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
		{Table: "no_days", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30, AutomaticDeletionApproved: true},
	})

	results := cleaner.RunOnce(context.Background())
	if len(results) != 3 {
		t.Fatalf("结果数 = %d, want 3", len(results))
	}
	for _, r := range results {
		if r.Skipped == "" {
			t.Errorf("表 %s 规格非法应记跳过原因，实际 Skipped=\"\"", r.Table)
		}
		if r.Err != nil {
			t.Errorf("表 %s 跳过不应带 Err: %v", r.Table, r.Err)
		}
		if r.Deleted != 0 {
			t.Errorf("表 %s 跳过不应删行，实际 %d", r.Table, r.Deleted)
		}
	}
}

func TestRetentionCleaner_DaysNonPositiveFallsBackToDefault(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", Days: func(context.Context) int { return 0 }, DefaultDays: 30, AutomaticDeletionApproved: true},
	})

	now := time.Now()
	if err := db.Create(&model.APILog{CreatedAt: now.Add(-31 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed row: %v", err)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("结果异常: %+v", results)
	}
	if results[0].Deleted != 1 {
		t.Fatalf("days=0 应回落兜底 30 天并删除窗外行，实际 Deleted=%d", results[0].Deleted)
	}
}

func TestRetentionCleaner_EmptySpecsNoop(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), nil)
	if got := cleaner.RunOnce(context.Background()); got != nil {
		t.Fatalf("空 specs 应 no-op 返回 nil，实际 %+v", got)
	}
}

func TestRetentionCleaner_OnModeTenantScopeNegative(t *testing.T) {
	db := setupRetentionSvcTestDB(t)

	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	tenant.SetActiveTenantLoader(func(ctx context.Context) ([]uint, error) {
		return []uint{2002}, nil
	})
	t.Cleanup(func() { tenant.SetActiveTenantLoader(nil) })

	now := time.Now()
	if err := db.WithContext(tenant.WithTenantID(context.Background(), 2001)).
		Create(&model.APILog{CreatedAt: now.Add(-40 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed tenant 2001 row: %v", err)
	}
	if err := db.WithContext(tenant.WithTenantID(context.Background(), 2002)).
		Create(&model.APILog{CreatedAt: now.Add(-40 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed tenant 2002 row: %v", err)
	}
	if err := db.WithContext(tenant.WithTenantID(context.Background(), 2002)).
		Create(&model.APILog{CreatedAt: now.Add(-1 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed tenant 2002 in-window row: %v", err)
	}

	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
	})
	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("结果异常: %+v", results)
	}

	sysCtx := tenant.WithSystemScope(context.Background())
	var aRows, bOut, bIn int64
	if err := db.WithContext(sysCtx).Model(&model.APILog{}).Where("tenant_id = ?", 2001).Count(&aRows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.WithContext(sysCtx).Model(&model.APILog{}).Where("tenant_id = ? AND created_at < ?", 2002, now.Add(-30*24*time.Hour)).Count(&bOut).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.WithContext(sysCtx).Model(&model.APILog{}).Where("tenant_id = ? AND created_at >= ?", 2002, now.Add(-30*24*time.Hour)).Count(&bIn).Error; err != nil {
		t.Fatal(err)
	}
	if aRows != 1 {
		t.Errorf("他租户（2001）窗外行本轮被误删 = %d, want 保留 1（逐租户扇出结构隔离）", aRows)
	}
	if bOut != 0 {
		t.Errorf("本租户（2002）窗外行未删 = %d, want 0", bOut)
	}
	if bIn != 1 {
		t.Errorf("本租户（2002）窗内行被误删 = %d, want 保留 1", bIn)
	}
	if results[0].Deleted != 1 {
		t.Errorf("本轮删除数 = %d, want 1（只删本租户窗外行）", results[0].Deleted)
	}
}

func TestRetentionCleaner_BatchLimitDrainsInOneRun(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
	})
	cleaner.batchLimit = 4

	now := time.Now()
	const total = 11
	rows := make([]model.APILog, 0, total)
	for i := 0; i < total; i++ {
		rows = append(rows, model.APILog{CreatedAt: now.Add(-45 * 24 * time.Hour)})
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("结果异常: %+v", results)
	}
	if results[0].Deleted != total {
		t.Fatalf("单轮清理应循环批删至收敛 = %d, want %d", results[0].Deleted, total)
	}
	var left int64
	if err := db.Model(&model.APILog{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("残留行数 = %d, want 0", left)
	}

	results2 := cleaner.RunOnce(context.Background())
	if results2[0].Deleted != 0 {
		t.Fatalf("幂等重跑应删 0 行，实际 %d", results2[0].Deleted)
	}
}

func TestRetentionCleaner_OneTableErrorDoesNotBlockOthers(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	injectedError := errors.New("模拟审计表清理失败")
	injectedCount := 0
	const callbackName = "retention_test:tool_audit_delete_failure"
	if err := db.Callback().Delete().Before("gorm:delete").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "tool_call_audits" {
			injectedCount++
			tx.AddError(injectedError)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Callback().Delete().Remove(callbackName); err != nil {
			t.Error(err)
		}
	})
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), []RetentionSpec{
		{Table: "tool_call_audits", Model: model.ToolCallAudit{}, TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
		{Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", Days: func(context.Context) int { return 30 }, DefaultDays: 30, AutomaticDeletionApproved: true},
	})

	now := time.Now()
	if err := db.Create(&model.APILog{CreatedAt: now.Add(-40 * 24 * time.Hour)}).Error; err != nil {
		t.Fatalf("seed row: %v", err)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 2 {
		t.Fatalf("结果数 = %d, want 2", len(results))
	}
	byTable := map[string]RetentionTableResult{}
	for _, r := range results {
		byTable[r.Table] = r
	}
	if !errors.Is(byTable["tool_call_audits"].Err, injectedError) || injectedCount != 1 {
		t.Errorf("单表错误未按预期注入并保留: err=%v 次数=%d", byTable["tool_call_audits"].Err, injectedCount)
	}
	if byTable["tool_call_audits"].Deleted != 0 {
		t.Errorf("错误表删除数 = %d, want 0", byTable["tool_call_audits"].Deleted)
	}
	if byTable["api_logs"].Err != nil || byTable["api_logs"].Deleted != 1 {
		t.Errorf("他表不应被错误阻断: api_logs = %+v, want Deleted=1 Err=nil", byTable["api_logs"])
	}
}

func TestRetentionCleanupTask_RunOncePassesThrough(t *testing.T) {
	db := setupRetentionSvcTestDB(t)
	task := NewRetentionCleanupTask(NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), nil))
	if got := task.RunOnce(context.Background()); got != nil {
		t.Fatalf("空 specs 应 no-op，实际 %+v", got)
	}
}
