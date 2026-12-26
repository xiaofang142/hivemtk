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

func TestSalesCockpit_UnavailableDatabaseDoesNotProduceZeroStatistics(t *testing.T) {
	svc := &SalesCockpitService{repo: repository.NewSalesCockpitRepositoryWithDB(nil)}
	statistics, err := svc.GetCockpit(context.Background())
	if err == nil || statistics != nil {
		t.Fatalf("数据库未装配必须失败且不返回统计，实际统计=%v 错误=%v", statistics, err)
	}
}

func newSalesCockpitTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	return testutil.NewTestDB(t, &model.LLMRoutingLog{}, &model.SOPExecution{}, &model.RagQueryLog{},
		&model.ReachJob{}, &model.AdapterAccount{}, &model.IntentRecord{}, &model.MessageTrace{})
}

func TestSalesCockpit_QueryFailureDoesNotReturnPartialStatistics(t *testing.T) {
	for index, statistic := range []string{"react", "sop", "rag", "reach", "llmRoutes", "channelHealth", "intentDistribution", "topTools"} {
		t.Run(statistic, func(t *testing.T) {
			database := newSalesCockpitTestDB(t)
			queryFailure := errors.New("injected cockpit query failure")
			queries := 0
			failQuery := func(query *gorm.DB) {
				queries++
				if queries == index+1 {
					query.AddError(queryFailure)
				}
			}
			if err := database.Callback().Query().Before("gorm:query").Register("test:cockpit_query_failure", failQuery); err != nil {
				t.Fatal(err)
			}
			if err := database.Callback().Row().Before("gorm:row").Register("test:cockpit_row_failure", failQuery); err != nil {
				t.Fatal(err)
			}
			svc := &SalesCockpitService{repo: repository.NewSalesCockpitRepositoryWithDB(database)}
			statistics, err := svc.GetCockpit(tenant.WithTenantID(context.Background(), 861))
			if !errors.Is(err, queryFailure) || statistics != nil {
				t.Fatalf("查询失败必须保留错误链且不返回部分统计，统计=%v 错误=%v", statistics, err)
			}
			if queries != index+1 {
				t.Fatalf("失败后不应继续查询，期望 %d 次，实际 %d", index+1, queries)
			}
		})
	}
}

func TestSalesCockpit_CanceledOrMissingTenantDoesNotProduceStatistics(t *testing.T) {
	database := newSalesCockpitTestDB(t)
	svc := &SalesCockpitService{repo: repository.NewSalesCockpitRepositoryWithDB(database)}
	ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), 861))
	cancel()
	if statistics, err := svc.GetCockpit(ctx); !errors.Is(err, context.Canceled) || statistics != nil {
		t.Fatalf("取消请求必须保留取消错误且不返回统计，统计=%v 错误=%v", statistics, err)
	}
	if statistics, err := svc.GetCockpit(context.Background()); err == nil || statistics != nil {
		t.Fatalf("缺少租户必须失败且不返回统计，统计=%v 错误=%v", statistics, err)
	}
}

func TestSalesCockpit_ValidEmptyDatabaseReturnsZeroAndEmptyLists(t *testing.T) {
	database := newSalesCockpitTestDB(t)
	svc := &SalesCockpitService{repo: repository.NewSalesCockpitRepositoryWithDB(database)}
	statistics, err := svc.GetCockpit(tenant.WithTenantID(context.Background(), 861))
	if err != nil {
		t.Fatal(err)
	}
	for section, field := range map[string]string{"react": "totalRuns", "sop": "executions", "rag": "queries", "reach": "sentToday"} {
		if got := statistics[section].(map[string]any)[field]; got != int64(0) {
			t.Fatalf("空库 %s.%s 期望 0，实际 %v", section, field, got)
		}
	}
	for _, section := range []string{"llmRoutes", "channelHealth", "intentDistribution", "topTools"} {
		rows, ok := statistics[section].([]map[string]any)
		if !ok || rows == nil || len(rows) != 0 {
			t.Fatalf("空库 %s 必须返回非 nil 空列表，实际 %v", section, statistics[section])
		}
	}
}

func TestSalesCockpit_SuccessPreservesTenantAndSOPFilters(t *testing.T) {
	database := newSalesCockpitTestDB(t)
	now := time.Now()
	for _, tenantID := range []uint{861, 862} {
		ctx := tenant.WithTenantID(context.Background(), tenantID)
		for _, record := range []any{
			&model.LLMRoutingLog{Scenario: "local", Provider: "test", Cost: 0.25, LatencyMs: 12, CreatedAt: now},
			&model.SOPExecution{SOPID: 1, CustomerID: "test", Status: "running", CreatedAt: now},
			&model.RagQueryLog{Query: "test", CreatedAt: now},
			&model.ReachJob{PipelineID: 1, Payload: model.JSONMap{}, State: "pending", CreatedAt: now},
			&model.AdapterAccount{GroupCode: "test", ID: tenantID, Status: 1},
			&model.IntentRecord{SessionID: "test", RawText: "test", IntentType: "buy", Source: "fine_grained", CreatedAt: now},
			&model.MessageTrace{Node: "test_tool", CreatedAt: now},
		} {
			if err := database.WithContext(ctx).Create(record).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx := tenant.WithTenantID(context.Background(), 861)
	for _, execution := range []*model.SOPExecution{
		{SOPID: 1, CustomerID: "test", Status: "failed", CreatedAt: now},
		{SOPID: 1, CustomerID: "test", Status: "running", CreatedAt: now.AddDate(0, 0, -2)},
		{SOPID: 1, CustomerID: "test", Status: "running", CreatedAt: now, DeletedAt: gorm.DeletedAt{Time: now, Valid: true}},
	} {
		if err := database.WithContext(ctx).Create(execution).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &SalesCockpitService{repo: repository.NewSalesCockpitRepositoryWithDB(database)}
	statistics, err := svc.GetCockpit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for section, field := range map[string]string{"react": "totalRuns", "sop": "executions", "rag": "queries", "reach": "sentToday"} {
		if got := statistics[section].(map[string]any)[field]; got != int64(1) {
			t.Fatalf("%s.%s 必须只统计租户内有效记录，实际 %v", section, field, got)
		}
	}
	for section, field := range map[string]string{"llmRoutes": "calls", "channelHealth": "cnt", "intentDistribution": "cnt", "topTools": "calls"} {
		rows := statistics[section].([]map[string]any)
		if len(rows) != 1 || rows[0][field] != int64(1) {
			t.Fatalf("%s 必须只聚合当前租户记录，实际 %v", section, rows)
		}
	}
}
