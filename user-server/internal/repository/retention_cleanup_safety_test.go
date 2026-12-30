//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	retentionSafetyTenantID      uint = 7311
	retentionSafetyOtherTenantID uint = 7312
	retentionSafetyBatchCeiling       = 1000
)

type retentionSafetyAPILogImpersonator model.APILog

func (retentionSafetyAPILogImpersonator) TableName() string { return "api_logs" }

type retentionSafetyModelCase struct {
	name       string
	value      any
	pointer    any
	typedNil   any
	timeColumn string
}

func retentionSafetyModels() []retentionSafetyModelCase {
	return []retentionSafetyModelCase{
		{"api_logs", model.APILog{}, &model.APILog{}, (*model.APILog)(nil), "created_at"},
		{"llm_routing_logs", model.LLMRoutingLog{}, &model.LLMRoutingLog{}, (*model.LLMRoutingLog)(nil), "created_at"},
		{"tool_call_audits", model.ToolCallAudit{}, &model.ToolCallAudit{}, (*model.ToolCallAudit)(nil), "created_at"},
		{"feature_flag_eval_logs", model.FeatureFlagEvalLog{}, &model.FeatureFlagEvalLog{}, (*model.FeatureFlagEvalLog)(nil), "created_at"},
		{"layer_decision_logs", model.LayerDecisionLog{}, &model.LayerDecisionLog{}, (*model.LayerDecisionLog)(nil), "created_at"},
		{"handoff_decisions", model.HandoffDecisionRecord{}, &model.HandoffDecisionRecord{}, (*model.HandoffDecisionRecord)(nil), "created_at"},
		{"trace_events", model.TraceEvent{}, &model.TraceEvent{}, (*model.TraceEvent)(nil), "timestamp"},
		{"platform_llm_usage_records", model.PlatformLLMUsageRecord{}, &model.PlatformLLMUsageRecord{}, (*model.PlatformLLMUsageRecord)(nil), "created_at"},
		{"operation_logs", model.OperationLog{}, &model.OperationLog{}, (*model.OperationLog)(nil), "created_at"},
		{"geo_crawler_visits", geomodel.GeoCrawlerVisit{}, &geomodel.GeoCrawlerVisit{}, (*geomodel.GeoCrawlerVisit)(nil), "created_at"},
		{"lead_analysis_cycles", model.LeadAnalysisCycle{}, &model.LeadAnalysisCycle{}, (*model.LeadAnalysisCycle)(nil), "created_at"},
		{"message_trace", model.MessageTrace{}, &model.MessageTrace{}, (*model.MessageTrace)(nil), "created_at"},
		{"lead_mining_judgements", model.LeadMiningJudgement{}, &model.LeadMiningJudgement{}, (*model.LeadMiningJudgement)(nil), "created_at"},
		{"agent_quality_receipts", model.AgentQualityReceipt{}, &model.AgentQualityReceipt{}, (*model.AgentQualityReceipt)(nil), "created_at"},
		{"lead_analysis_receipts", model.LeadAnalysisReceipt{}, &model.LeadAnalysisReceipt{}, (*model.LeadAnalysisReceipt)(nil), "created_at"},
		{"retention_archives", model.RetentionArchive{}, &model.RetentionArchive{}, (*model.RetentionArchive)(nil), "archived_at"},
	}
}

type retentionSafetySQLStatement struct {
	query     string
	arguments []any
}

type retentionSafetyRecordingPool struct {
	gorm.ConnPool
	statements []retentionSafetySQLStatement
}

func (pool *retentionSafetyRecordingPool) record(query string, arguments []any) {
	pool.statements = append(pool.statements, retentionSafetySQLStatement{query, append([]any(nil), arguments...)})
}

func (pool *retentionSafetyRecordingPool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	pool.record(query, nil)
	return pool.ConnPool.PrepareContext(ctx, query)
}

func (pool *retentionSafetyRecordingPool) ExecContext(ctx context.Context, query string, arguments ...any) (sql.Result, error) {
	pool.record(query, arguments)
	return pool.ConnPool.ExecContext(ctx, query, arguments...)
}

func (pool *retentionSafetyRecordingPool) QueryContext(ctx context.Context, query string, arguments ...any) (*sql.Rows, error) {
	pool.record(query, arguments)
	return pool.ConnPool.QueryContext(ctx, query, arguments...)
}

func (pool *retentionSafetyRecordingPool) QueryRowContext(ctx context.Context, query string, arguments ...any) *sql.Row {
	pool.record(query, arguments)
	return pool.ConnPool.QueryRowContext(ctx, query, arguments...)
}

func newRetentionSafetyFixture(t *testing.T) *gorm.DB {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	t.Setenv("CI", "true")
	return testutil.NewTestDB(t, &model.APILog{}, &model.TraceEvent{})
}

func newRetentionSafetyCallbackFreeDB(t *testing.T, fixture *gorm.DB) (*gorm.DB, *retentionSafetyRecordingPool) {
	t.Helper()
	leasedPool, err := fixture.DB()
	if err != nil {
		t.Fatalf("读取 testutil 租赁连接池失败：%v", err)
	}
	recorder := &retentionSafetyRecordingPool{ConnPool: leasedPool}
	database, err := gorm.Open(postgres.New(postgres.Config{Conn: recorder}), &gorm.Config{
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("从租赁池创建独立 GORM 句柄失败：%v", err)
	}
	if database.Callback().Query().Get("tenant:scope_query") != nil ||
		database.Callback().Create().Get("tenant:fill_create") != nil ||
		database.Callback().Update().Get("tenant:scope_update") != nil ||
		database.Callback().Delete().Get("tenant:scope_delete") != nil ||
		database.Callback().Row().Get("tenant:scope_row") != nil ||
		database.Callback().Raw().Get("tenant:guard_raw") != nil {
		t.Fatal("独立句柄意外继承了租户 callback，不能证明原语自身边界")
	}
	if len(recorder.statements) != 0 {
		t.Fatalf("独立句柄初始化不应执行 SQL，实际=%v", recorder.statements)
	}
	return database, recorder
}

func retentionSafetyCutoff() time.Time {
	return time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
}

func assertRetentionSafetyRejectedBeforeSQL(t *testing.T, fixture *gorm.DB, ctx context.Context, candidate any, timeColumn string) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("不安全入参应返回错误而非 panic：%v", recovered)
		}
	}()
	database, recorder := newRetentionSafetyCallbackFreeDB(t, fixture)
	deleted, err := NewRetentionCleanupRepoWithDB(database).DeleteBeforeBatch(ctx, candidate, timeColumn, retentionSafetyCutoff(), 10)
	if len(recorder.statements) != 0 {
		t.Errorf("不安全入参应在 SQL 前拒绝，实际语句=%v，删除=%d，错误=%v", recorder.statements, deleted, err)
	}
	if err == nil || deleted != 0 {
		t.Errorf("不安全入参应返回错误且删除 0 行，实际删除=%d，错误=%v", deleted, err)
	}
}

func TestRetentionDeleteSafety_RejectsUntrustedModelBeforeSQL(t *testing.T) {
	fixture := newRetentionSafetyFixture(t)
	tenant.SetMode(tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), retentionSafetyTenantID)
	for _, scenario := range []struct {
		name      string
		candidate any
	}{
		{"nil", nil},
		{"unlisted_real_model_value", model.VisitLog{}},
		{"unlisted_real_model_pointer", &model.VisitLog{}},
		{"same_table_different_type_value", retentionSafetyAPILogImpersonator{}},
		{"same_table_different_type_pointer", &retentionSafetyAPILogImpersonator{}},
		{"table_name_string", "api_logs"},
		{"map", map[string]any{"tenant_id": retentionSafetyTenantID}},
		{"model_slice", []model.APILog{{TenantID: retentionSafetyTenantID}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			assertRetentionSafetyRejectedBeforeSQL(t, fixture, ctx, scenario.candidate, "created_at")
		})
	}
}

func TestRetentionDeleteSafety_RejectsWrongTimeColumnBeforeSQL(t *testing.T) {
	fixture := newRetentionSafetyFixture(t)
	tenant.SetMode(tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), retentionSafetyTenantID)
	for _, candidate := range retentionSafetyModels() {
		t.Run(candidate.name, func(t *testing.T) {
			wrongColumn := "timestamp"
			if candidate.timeColumn == "timestamp" {
				wrongColumn = "created_at"
			}
			assertRetentionSafetyRejectedBeforeSQL(t, fixture, ctx, candidate.value, wrongColumn)
		})
	}
	for _, scenario := range []struct {
		name   string
		column string
	}{
		{"empty", ""},
		{"whitespace", " "},
		{"primary_key", "id"},
		{"qualified_identifier", "api_logs.created_at"},
		{"cast_expression", "created_at::timestamp"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			assertRetentionSafetyRejectedBeforeSQL(t, fixture, ctx, model.APILog{}, scenario.column)
		})
	}
}

func TestRetentionDeleteSafety_RejectsTypedNilBeforeSQL(t *testing.T) {
	fixture := newRetentionSafetyFixture(t)
	tenant.SetMode(tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), retentionSafetyTenantID)
	for _, candidate := range retentionSafetyModels() {
		t.Run(candidate.name, func(t *testing.T) {
			assertRetentionSafetyRejectedBeforeSQL(t, fixture, ctx, candidate.typedNil, candidate.timeColumn)
		})
	}
}

func TestRetentionDeleteSafety_RejectsUnsafeTenantBeforeSQL(t *testing.T) {
	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			fixture := newRetentionSafetyFixture(t)
			tenant.SetMode(mode)
			for _, scenario := range []struct {
				name string
				ctx  context.Context
			}{
				{"missing", context.Background()},
				{"zero_binding", tenant.WithTenantID(context.Background(), 0)},
				{"system_without_tenant", tenant.WithSystemScope(context.Background())},
				{"system_with_tenant", tenant.WithSystemScope(tenant.WithTenantID(context.Background(), retentionSafetyTenantID))},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					assertRetentionSafetyRejectedBeforeSQL(t, fixture, scenario.ctx, model.APILog{}, "created_at")
				})
			}
		})
	}
}

func retentionSafetyDeleteStatement(t *testing.T, recorder *retentionSafetyRecordingPool) retentionSafetySQLStatement {
	t.Helper()
	var deletes []retentionSafetySQLStatement
	for _, statement := range recorder.statements {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(statement.query)), "delete from ") {
			deletes = append(deletes, statement)
		}
	}
	if len(deletes) != 1 {
		t.Fatalf("一次原语调用应执行一条 DELETE，实际=%v", recorder.statements)
	}
	return deletes[0]
}

func retentionSafetyDeleteFragments(t *testing.T, query string) (string, string) {
	t.Helper()
	normalized := strings.ToLower(strings.ReplaceAll(query, `"`, ""))
	match := regexp.MustCompile(`\bid\s+in\s*\(\s*select\b`).FindStringIndex(normalized)
	if match == nil {
		t.Fatalf("DELETE 缺少带 LIMIT 的候选 ID 子查询：%s", query)
	}
	opening := match[0] + strings.IndexByte(normalized[match[0]:match[1]], '(')
	depth := 0
	for position := opening; position < len(normalized); position++ {
		switch normalized[position] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return normalized[:opening] + " candidate_ids " + normalized[position+1:], normalized[opening+1 : position]
			}
		}
	}
	t.Fatalf("DELETE 候选子查询括号未闭合：%s", query)
	return "", ""
}

func retentionSafetyBoundArgument(t *testing.T, statement retentionSafetySQLStatement, ordinal string) any {
	t.Helper()
	index, err := strconv.Atoi(ordinal)
	if err != nil || index < 1 || index > len(statement.arguments) {
		t.Fatalf("SQL 占位符没有有效绑定：$%s，参数=%v", ordinal, statement.arguments)
	}
	return statement.arguments[index-1]
}

func assertRetentionSafetyTenantPredicate(t *testing.T, statement retentionSafetySQLStatement, fragment, scope string) {
	t.Helper()
	matches := regexp.MustCompile(`\btenant_id\s*=\s*\$([0-9]+)\b`).FindAllStringSubmatch(fragment, -1)
	if len(matches) == 0 {
		t.Errorf("%s 缺少显式绑定的 tenant_id 谓词：%s", scope, statement.query)
	}
	for _, match := range matches {
		bound := retentionSafetyBoundArgument(t, statement, match[1])
		if fmt.Sprint(bound) != strconv.FormatUint(uint64(retentionSafetyTenantID), 10) {
			t.Errorf("%s 租户绑定错误：实际=%v，期望=%d", scope, bound, retentionSafetyTenantID)
		}
	}
}

func retentionSafetySQLLimit(t *testing.T, statement retentionSafetySQLStatement) int {
	t.Helper()
	_, inner := retentionSafetyDeleteFragments(t, statement.query)
	match := regexp.MustCompile(`\blimit\s+(\$[0-9]+|[0-9]+)\b`).FindStringSubmatch(inner)
	if match == nil {
		t.Fatalf("候选子查询缺少 LIMIT：%s", statement.query)
	}
	value := match[1]
	if strings.HasPrefix(value, "$") {
		value = fmt.Sprint(retentionSafetyBoundArgument(t, statement, strings.TrimPrefix(value, "$")))
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit <= 0 {
		t.Fatalf("候选子查询 LIMIT 必须是正整数，实际=%s", value)
	}
	return limit
}

func TestRetentionDeleteSafety_ExplicitTenantPredicatesWithoutCallbacks(t *testing.T) {
	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		for _, candidate := range retentionSafetyModels() {
			if candidate.name != "api_logs" && candidate.name != "trace_events" {
				continue
			}
			for _, representation := range []struct {
				name  string
				model any
			}{{"value", candidate.value}, {"pointer", candidate.pointer}} {
				t.Run(string(mode)+"/"+candidate.name+"/"+representation.name, func(t *testing.T) {
					fixture := newRetentionSafetyFixture(t)
					cutoff := retentionSafetyCutoff()
					timestamps := []time.Time{cutoff.Add(-time.Microsecond), cutoff.Add(-time.Hour), cutoff, cutoff.Add(time.Microsecond)}
					tenants := []uint{retentionSafetyTenantID, retentionSafetyOtherTenantID, retentionSafetyTenantID, retentionSafetyTenantID}
					for index, timestamp := range timestamps {
						var row any
						if candidate.name == "trace_events" {
							row = &model.TraceEvent{
								ID:        uint64(index + 1),
								TenantID:  tenants[index],
								TraceID:   "retention-safety",
								SpanID:    fmt.Sprintf("retention-safety-%d", index),
								Kind:      model.TraceSpanKindLog,
								Service:   "retention-safety",
								Operation: "boundary",
								Timestamp: timestamp,
							}
						} else {
							row = &model.APILog{ID: uint(index + 1), TenantID: tenants[index], CreatedAt: timestamp}
						}
						if err := fixture.Create(row).Error; err != nil {
							t.Fatalf("写入真实模型边界 fixture 失败：%v", err)
						}
					}
					database, recorder := newRetentionSafetyCallbackFreeDB(t, fixture)
					tenant.SetMode(mode)
					ctx := tenant.WithTenantID(context.Background(), retentionSafetyTenantID)
					deleted, err := NewRetentionCleanupRepoWithDB(database).DeleteBeforeBatch(ctx, representation.model, candidate.timeColumn, cutoff, 10)
					if err != nil {
						t.Fatalf("合法真实模型清理应成功：%v", err)
					}
					if deleted != 1 {
						t.Errorf("只应删除当前租户一条过期记录，实际=%d", deleted)
					}
					statement := retentionSafetyDeleteStatement(t, recorder)
					outer, inner := retentionSafetyDeleteFragments(t, statement.query)
					assertRetentionSafetyTenantPredicate(t, statement, outer, "外层 DELETE")
					assertRetentionSafetyTenantPredicate(t, statement, inner, "内层候选 SELECT")
					if limit := retentionSafetySQLLimit(t, statement); limit > 10 {
						t.Errorf("候选 LIMIT 超过调用者上限：%d", limit)
					}
					var remaining []uint64
					inspection := database.WithContext(tenant.WithTenantID(context.Background(), retentionSafetyTenantID))
					if err := inspection.Model(candidate.value).Order("id").Pluck("id", &remaining).Error; err != nil {
						t.Fatalf("读取租赁库剩余行失败：%v", err)
					}
					if !reflect.DeepEqual(remaining, []uint64{2, 3, 4}) {
						t.Errorf("其他租户旧行、cutoff 等值行与新行必须保留，实际 ID=%v", remaining)
					}
				})
			}
		}
	}
}

func TestRetentionDeleteSafety_BatchLimitIsBounded(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		requested int
		total     int
	}{
		{"negative_noop", -1, 8},
		{"zero_noop", 0, 8},
		{"caller_limit", 3, 8},
		{"at_ceiling", retentionSafetyBatchCeiling, retentionSafetyBatchCeiling + 2},
		{"ceiling_plus_one", retentionSafetyBatchCeiling + 1, retentionSafetyBatchCeiling + 2},
		{"max_int", int(^uint(0) >> 1), retentionSafetyBatchCeiling + 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newRetentionSafetyFixture(t)
			rows := make([]model.APILog, scenario.total)
			for index := range rows {
				rows[index] = model.APILog{TenantID: retentionSafetyTenantID, CreatedAt: retentionSafetyCutoff().Add(-time.Hour)}
			}
			if err := fixture.CreateInBatches(&rows, 200).Error; err != nil {
				t.Fatalf("写入 batch fixture 失败：%v", err)
			}
			database, recorder := newRetentionSafetyCallbackFreeDB(t, fixture)
			ctx := tenant.WithTenantID(context.Background(), retentionSafetyTenantID)
			deleted, err := NewRetentionCleanupRepoWithDB(database).DeleteBeforeBatch(ctx, model.APILog{}, "created_at", retentionSafetyCutoff(), scenario.requested)
			switch {
			case scenario.requested <= 0:
				if err != nil || deleted != 0 || len(recorder.statements) != 0 {
					t.Errorf("非正 batch 应无 SQL、无错误且删除 0 行，实际删除=%d，错误=%v，SQL=%v", deleted, err, recorder.statements)
				}
			case err != nil:
				if scenario.requested <= retentionSafetyBatchCeiling || deleted != 0 || len(recorder.statements) != 0 {
					t.Errorf("仅超限请求允许在 SQL 前拒绝，实际删除=%d，错误=%v，SQL=%v", deleted, err, recorder.statements)
				}
			default:
				if deleted <= 0 || deleted > int64(retentionSafetyBatchCeiling) || deleted > int64(scenario.requested) {
					t.Errorf("单语句必须有调用者上限和代码硬上限，实际删除=%d，请求=%d，硬上限=%d", deleted, scenario.requested, retentionSafetyBatchCeiling)
				}
				if scenario.requested <= retentionSafetyBatchCeiling && deleted != int64(scenario.requested) {
					t.Errorf("充足过期行下应使用合法 batch，期望=%d，实际=%d", scenario.requested, deleted)
				}
				statement := retentionSafetyDeleteStatement(t, recorder)
				if limit := retentionSafetySQLLimit(t, statement); limit > retentionSafetyBatchCeiling || limit > scenario.requested {
					t.Errorf("SQL LIMIT 未受双重上限约束，实际=%d，请求=%d", limit, scenario.requested)
				}
			}
			var remaining int64
			if countErr := database.WithContext(ctx).Model(&model.APILog{}).Count(&remaining).Error; countErr != nil {
				t.Fatalf("读取 batch fixture 剩余行失败：%v", countErr)
			}
			if remaining != int64(scenario.total)-deleted {
				t.Errorf("删除返回计数与实际行数不符：原始=%d，删除=%d，剩余=%d", scenario.total, deleted, remaining)
			}
		})
	}
}
