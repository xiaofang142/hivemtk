package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func retentionClosureDatabase(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	t.Setenv("CI", "true")
	database := testutil.NewTestDB(t, models...)
	var databaseName string
	if err := database.Raw("SELECT current_database()").Scan(&databaseName).Error; err != nil {
		t.Fatalf("核对 DATA03 测试库失败: %v", err)
	}
	if !strings.HasPrefix(databaseName, "user_db_test_") {
		t.Fatalf("DATA03 只允许租赁测试库，实际库名=%q", databaseName)
	}
	t.Logf("DATA03 fixture 实例=127.0.0.1:8217 database=%s", databaseName)
	return database
}

func TestRetentionClosure_OnlyApprovedTablesDeleteExpiredRecords(t *testing.T) {
	retentionTenantMode(t, tenant.ModeOff, nil)
	database := retentionClosureDatabase(t,
		&model.APILog{}, &model.LLMRoutingLog{}, &model.ToolCallAudit{},
		&model.FeatureFlagEvalLog{}, &model.LayerDecisionLog{},
		&model.HandoffDecisionRecord{}, &model.TraceEvent{},
		&model.PlatformLLMUsageRecord{}, &model.OperationLog{},
		&geomodel.GeoCrawlerVisit{}, &model.LeadAnalysisCycle{},
		&model.MessageTrace{}, &model.LeadMiningJudgement{},
		&model.AgentQualityReceipt{}, &model.LeadAnalysisReceipt{})
	specs := retentionTableSpecs()
	expiredAt := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	for index, spec := range specs {
		retentionSeedRow(t, database, tenant.ContextWithDefault(context.Background()), spec.Table, expiredAt, 61000+index)
	}
	results := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), specs).RunOnce(context.Background())
	if len(results) != len(specs) {
		t.Fatalf("保留结果缺失: %+v", results)
	}
	approved := map[string]bool{
		"trace_events": true, "geo_crawler_visits": true, "lead_analysis_cycles": true,
		"message_trace": true, "lead_mining_judgements": true,
		"llm_routing_logs": true, "agent_quality_receipts": true, "lead_analysis_receipts": true,
	}
	for index, spec := range specs {
		result := results[index]
		if approved[spec.Table] {
			if result.Deleted != 1 || result.Err != nil || result.Skipped != "" {
				t.Errorf("表 %s 已批准七天自动清理应删除过期行，结果=%+v", spec.Table, result)
			}
			if remaining := retentionCountAt(t, database, spec, tenant.DefaultTenantID, expiredAt); remaining != 0 {
				t.Errorf("表 %s 已批准自动清理但过期行仍残留=%d", spec.Table, remaining)
			}
			continue
		}
		if result.Deleted != 0 || result.Err != nil || result.Skipped == "" {
			t.Errorf("表 %s 未获明确业务准删契约时必须保留且说明原因，结果=%+v", spec.Table, result)
		}
		if remaining := retentionCountAt(t, database, spec, tenant.DefaultTenantID, expiredAt); remaining != 1 {
			t.Errorf("表 %s 未批准的历史记录被自动删除，剩余=%d", spec.Table, remaining)
		}
	}
}

func TestRetentionClosure_PartialTenantFailurePreservesCommittedCount(t *testing.T) {
	retentionTenantMode(t, tenant.ModeOn, []uint{7311, 7312})
	database := retentionClosureDatabase(t, &model.APILog{})
	expiredAt := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	for _, fixture := range []struct {
		tenantID uint
		rows     int
	}{{7311, 1005}, {7312, 10}} {
		rows := make([]model.APILog, fixture.rows)
		for index := range rows {
			rows[index] = model.APILog{TenantID: fixture.tenantID, Endpoint: "data03-partial-count", CreatedAt: expiredAt}
		}
		if err := database.WithContext(tenant.WithTenantID(context.Background(), fixture.tenantID)).CreateInBatches(&rows, 200).Error; err != nil {
			t.Fatalf("写入 DATA03 自有标记记录失败: %v", err)
		}
	}
	injectedError := errors.New("data03 第二批确定回滚")
	firstTenantBatches := 0
	const callbackName = "data03:partial_tenant_failure"
	if err := database.Callback().Delete().Before("gorm:delete").Register(callbackName, func(transaction *gorm.DB) {
		if transaction.Statement.Table != "api_logs" {
			return
		}
		tenantID, _ := tenant.FromContext(transaction.Statement.Context)
		if tenantID == 7311 {
			firstTenantBatches++
			if firstTenantBatches == 2 {
				transaction.AddError(injectedError)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Delete().Remove(callbackName) })
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
		Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30,
		AutomaticDeletionApproved: true,
		Days:                      func(context.Context) int { return 30 },
	}})
	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Deleted != 1010 || !errors.Is(results[0].Err, injectedError) {
		t.Fatalf("A 已提交1000后失败、B提交10应累计1010并保留错误，实际=%+v", results)
	}
	var remaining int64
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.APILog{}).
		Where("endpoint = ?", "data03-partial-count").Count(&remaining).Error; err != nil || remaining != 5 {
		t.Fatalf("报告必须匹配实际提交，剩余=%d err=%v", remaining, err)
	}
}

func TestRetentionClosure_StopCancelsManualRun(t *testing.T) {
	retentionTenantMode(t, tenant.ModeOff, nil)
	database := retentionClosureDatabase(t, &model.APILog{})
	row := model.APILog{Endpoint: "data03-stop-cancellation", CreatedAt: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	var enteredOnce sync.Once
	var cancelledOnce sync.Once
	const callbackName = "data03:blocked_delete"
	if err := database.Callback().Delete().Before("gorm:delete").Register(callbackName, func(transaction *gorm.DB) {
		if transaction.Statement.Table != "api_logs" {
			return
		}
		enteredOnce.Do(func() { close(entered) })
		select {
		case <-transaction.Statement.Context.Done():
			cancelledOnce.Do(func() { close(cancelled) })
			transaction.AddError(transaction.Statement.Context.Err())
		case <-release:
		}
	}); err != nil {
		t.Fatal(err)
	}
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
		Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30,
		AutomaticDeletionApproved: true,
		Days:                      func(context.Context) int { return 30 },
	}})
	task := NewRetentionCleanupTask(cleaner)
	completed := make(chan []RetentionTableResult, 1)
	utils.SafeGo(context.Background(), "data03.stop_test", func(ctx context.Context) {
		completed <- task.RunOnce(ctx)
	})
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		select {
		case <-completed:
		case <-time.After(2 * time.Second):
			t.Error("DATA03 测试清理时在途调用未结束")
		}
		_ = database.Callback().Delete().Remove(callbackName)
	})
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("未进入待取消的删除批次")
	}
	stopContext, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	task.Stop(stopContext)
	select {
	case <-cancelled:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Stop 必须立即取消当前 RunOnce 的数据库上下文")
	}
}
