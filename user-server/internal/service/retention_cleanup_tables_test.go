package service

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func retentionSeedRow(t *testing.T, db *gorm.DB, ctx context.Context, table string, ts time.Time, n int) {
	t.Helper()
	var err error
	switch table {
	case (model.APILog{}).TableName():
		err = db.WithContext(ctx).Create(&model.APILog{CreatedAt: ts}).Error
	case (model.LLMRoutingLog{}).TableName():
		err = db.WithContext(ctx).Create(&model.LLMRoutingLog{Scenario: "s", Provider: "p", Model: "m", CreatedAt: ts}).Error
	case (model.ToolCallAudit{}).TableName():
		err = db.WithContext(ctx).Create(&model.ToolCallAudit{ToolName: "t", CreatedAt: ts}).Error
	case (model.FeatureFlagEvalLog{}).TableName():
		err = db.WithContext(ctx).Create(&model.FeatureFlagEvalLog{FlagKey: "f", CreatedAt: ts}).Error
	case (model.LayerDecisionLog{}).TableName():
		err = db.WithContext(ctx).Create(&model.LayerDecisionLog{Layer: "l", Reason: "r", CreatedAt: ts}).Error
	case (model.HandoffDecisionRecord{}).TableName():
		err = db.WithContext(ctx).Create(&model.HandoffDecisionRecord{
			DecisionID: fmt.Sprintf("d-%d", n), SessionID: "s", CustomerID: "c",
			Reason: "r", Confidence: 0.5, Threshold: 0.5, IntentType: "i",
			CustomerLevel: "normal", CreatedAt: ts,
		}).Error
	case (model.TraceEvent{}).TableName():
		err = db.WithContext(ctx).Create(&model.TraceEvent{
			TraceID: fmt.Sprintf("tr-%d", n), SpanID: fmt.Sprintf("sp-%d", n),
			Kind: "test", Service: "svc", Operation: "op", Timestamp: ts,
		}).Error
	case (model.PlatformLLMUsageRecord{}).TableName():
		err = db.WithContext(ctx).Create(&model.PlatformLLMUsageRecord{
			RequestID: fmt.Sprintf("rq-%d", n), Provider: "p", Model: "m",
			OccurredAt: ts, CreatedAt: ts,
		}).Error
	case (model.OperationLog{}).TableName():
		err = db.WithContext(ctx).Create(&model.OperationLog{
			UserID: 1, Username: "u", Action: "a", Module: "m", CreatedAt: ts,
		}).Error
	case (geomodel.GeoCrawlerVisit{}).TableName():
		err = db.WithContext(ctx).Create(&geomodel.GeoCrawlerVisit{
			TenantID: tenant.WriteTenantID(ctx),
			Keyword:  fmt.Sprintf("k-%d", n), Source: geomodel.CrawlerSourceActiveUAProbe, CreatedAt: ts,
		}).Error
	case (model.LeadAnalysisCycle{}).TableName():
		err = db.WithContext(ctx).Create(&model.LeadAnalysisCycle{
			CycleID: fmt.Sprintf("cy-%d", n), TenantID: tenant.WriteTenantID(ctx), ScopeID: "scope", Status: "completed",
			LeaseToken: "lease", LeaseUntil: ts, DueAt: ts, CreatedAt: ts, UpdatedAt: ts,
		}).Error
	case (model.MessageTrace{}).TableName():
		err = db.WithContext(ctx).Create(&model.MessageTrace{
			TenantID: tenant.WriteTenantID(ctx),
			TraceID:  fmt.Sprintf("mt-%d", n), Node: "node", CreatedAt: ts,
		}).Error
	case (model.LeadMiningJudgement{}).TableName():
		err = db.WithContext(ctx).Create(&model.LeadMiningJudgement{
			TenantID:    tenant.WriteTenantID(ctx),
			JudgementID: fmt.Sprintf("jm-%d", n), CreatedAt: ts,
		}).Error
	case (model.AgentQualityReceipt{}).TableName():
		err = db.WithContext(ctx).Create(&model.AgentQualityReceipt{
			TenantID: tenant.WriteTenantID(ctx), HubID: uint(100000 + n), Module: fmt.Sprintf("m-%d", n),
			AccountID: 1, GroupCode: "g", IsGroup: true, AgentID: 1, PolicyVersion: 1, Mode: "test",
			Eligibility: "eligible", Reason: "r", InitialPartition: "p", Partition: "p",
			ReceivedAt: ts, ResultCode: "ok", EffectStatus: "done", CreatedAt: ts,
		}).Error
	case (model.LeadAnalysisReceipt{}).TableName():
		err = db.WithContext(ctx).Create(&model.LeadAnalysisReceipt{
			TenantID: tenant.WriteTenantID(ctx), HubID: int64(100000 + n), Module: "lead",
			ScopeID: "scope", State: "consumed", ReceivedAt: ts, CreatedAt: ts,
		}).Error
	default:
		t.Fatalf("未登记表 %s", table)
	}
	if err != nil {
		t.Fatalf("seed %s row %d: %v", table, n, err)
	}
}

func retentionCountAt(t *testing.T, db *gorm.DB, spec RetentionSpec, tenantID uint, ts time.Time) int64 {
	t.Helper()
	var n int64
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).
		Model(spec.Model).
		Where("tenant_id = ? AND "+spec.TimeCol+" = ?", tenantID, ts).
		Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", spec.Table, err)
	}
	return n
}

func TestRetentionTableSpecs_RegisteredTables(t *testing.T) {
	specs := retentionTableSpecs()
	if len(specs) != 15 {
		t.Fatalf("规格数 = %d, want 15", len(specs))
	}
	seen := map[string]bool{}
	for _, s := range specs {
		if s.Model == nil || s.TimeCol == "" || s.Days == nil || s.DefaultDays <= 0 {
			t.Errorf("规格 %s 字段不完整: %+v", s.Table, s)
		}
		if seen[s.Table] {
			t.Errorf("表 %s 重复登记", s.Table)
		}
		seen[s.Table] = true
	}
	for _, want := range []string{
		"api_logs", "llm_routing_logs", "tool_call_audits", "feature_flag_eval_logs",
		"layer_decision_logs", "handoff_decisions", "trace_events",
		"platform_llm_usage_records", "operation_logs",
		"geo_crawler_visits", "lead_analysis_cycles", "message_trace", "lead_mining_judgements",
		"agent_quality_receipts", "lead_analysis_receipts",
	} {
		if !seen[want] {
			t.Errorf("表 %s 未接入", want)
		}
	}
	sevenDayTables := map[string]bool{
		"trace_events": true, "geo_crawler_visits": true, "lead_analysis_cycles": true,
		"message_trace": true, "lead_mining_judgements": true, "lead_analysis_receipts": true,
	}
	for _, s := range specs {
		if s.Table == "trace_events" && s.TimeCol != "timestamp" {
			t.Errorf("trace_events 度量列必须是 timestamp（无 CreatedAt），实际 %q", s.TimeCol)
		}
		if s.Table == "platform_llm_usage_records" && s.DefaultDays != 180 {
			t.Errorf("platform_llm_usage_records 兜底窗口 = %d, want 180（PLT-01 读端已上线仍从宽）", s.DefaultDays)
		}
		if s.Table == "agent_quality_receipts" && (s.DefaultDays != 30 || !s.AutomaticDeletionApproved) {
			t.Errorf("agent_quality_receipts 保留配置不完整: DefaultDays=%d Approved=%v", s.DefaultDays, s.AutomaticDeletionApproved)
		}
		if s.Table == "llm_routing_logs" && (s.DefaultDays != 90 || !s.AutomaticDeletionApproved) {
			t.Errorf("llm_routing_logs 保留配置不完整: DefaultDays=%d Approved=%v", s.DefaultDays, s.AutomaticDeletionApproved)
		}
		if sevenDayTables[s.Table] {
			if s.DefaultDays != 7 || !s.AutomaticDeletionApproved {
				t.Errorf("表 %s 七天保留配置不完整: DefaultDays=%d Approved=%v", s.Table, s.DefaultDays, s.AutomaticDeletionApproved)
			}
		}
	}
}

func TestRetentionCleanupCron_WiredWithAllSpecs(t *testing.T) {
	if retentionCleanupCron == nil || retentionCleanupCron.cleaner == nil {
		t.Fatal("init() 未装配 retentionCleanupCron")
	}
	specs := retentionCleanupCron.cleaner.specs
	if len(specs) != 15 {
		t.Fatalf("cron 规格数 = %d, want 15", len(specs))
	}
	hasOpLog := false
	for _, s := range specs {
		if s.Table == (model.OperationLog{}).TableName() {
			hasOpLog = true
		}
	}
	if !hasOpLog {
		t.Error("cron 规格缺 operation_logs：自动调度未接线（人工端点之外的周期清理路径）")
	}
}

func TestRetentionCleaner_AllTables_TTLBoundaryAndIdempotent(t *testing.T) {
	db := testutil.NewTestDB(t,
		&model.APILog{}, &model.LLMRoutingLog{}, &model.ToolCallAudit{},
		&model.FeatureFlagEvalLog{}, &model.LayerDecisionLog{},
		&model.HandoffDecisionRecord{}, &model.TraceEvent{},
		&model.PlatformLLMUsageRecord{}, &model.OperationLog{},
		&geomodel.GeoCrawlerVisit{}, &model.LeadAnalysisCycle{},
		&model.MessageTrace{}, &model.LeadMiningJudgement{},
		&model.AgentQualityReceipt{}, &model.LeadAnalysisReceipt{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	specs := retentionTableSpecs()
	for index := range specs {
		specs[index].AutomaticDeletionApproved = true
	}
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs)

	now := time.Now()
	outAt := now.Add(-400 * 24 * time.Hour)
	inAt := now.Add(-1 * time.Hour)

	for i, s := range specs {
		retentionSeedRow(t, db, context.Background(), s.Table, outAt, 1000+i)
		retentionSeedRow(t, db, context.Background(), s.Table, inAt, 2000+i)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 15 {
		t.Fatalf("结果数 = %d, want 15", len(results))
	}
	for _, r := range results {
		if r.Err != nil || r.Skipped != "" {
			t.Errorf("表 %s: Err=%v Skipped=%q, want 均空", r.Table, r.Err, r.Skipped)
		}
		if r.Deleted != 1 {
			t.Errorf("表 %s 第一轮删除 = %d, want 1（窗外一行）", r.Table, r.Deleted)
		}
	}
	for _, s := range specs {
		if got := retentionCountAt(t, db, s, 1, inAt); got != 1 {
			t.Errorf("表 %s 窗内行被误删 = %d, want 保留 1（窗内不动）", s.Table, got)
		}
		if got := retentionCountAt(t, db, s, 1, outAt); got != 0 {
			t.Errorf("表 %s 窗外行未删 = %d, want 0（窗外删除）", s.Table, got)
		}
	}

	results2 := cleaner.RunOnce(context.Background())
	for _, r := range results2 {
		if r.Deleted != 0 {
			t.Errorf("表 %s 幂等重跑删除 = %d, want 0", r.Table, r.Deleted)
		}
	}
}

func TestRetentionCleaner_AllTables_TenantScopeNegative(t *testing.T) {
	db := testutil.NewTestDB(t,
		&model.APILog{}, &model.LLMRoutingLog{}, &model.ToolCallAudit{},
		&model.FeatureFlagEvalLog{}, &model.LayerDecisionLog{},
		&model.HandoffDecisionRecord{}, &model.TraceEvent{},
		&model.PlatformLLMUsageRecord{}, &model.OperationLog{},
		&geomodel.GeoCrawlerVisit{}, &model.LeadAnalysisCycle{},
		&model.MessageTrace{}, &model.LeadMiningJudgement{},
		&model.AgentQualityReceipt{}, &model.LeadAnalysisReceipt{})
	if db == nil {
		t.Fatal("测试库不可达")
	}

	const tenantA, tenantB = 2001, 2002
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	tenant.SetActiveTenantLoader(func(ctx context.Context) ([]uint, error) {
		return []uint{tenantB}, nil
	})
	t.Cleanup(func() { tenant.SetActiveTenantLoader(nil) })

	specs := retentionTableSpecs()
	for index := range specs {
		specs[index].AutomaticDeletionApproved = true
	}
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs)
	now := time.Now()
	outAt := now.Add(-400 * 24 * time.Hour)
	inAt := now.Add(-1 * time.Hour)

	for i, s := range specs {
		retentionSeedRow(t, db, tenant.WithTenantID(context.Background(), tenantA), s.Table, outAt, 3000+i)
		retentionSeedRow(t, db, tenant.WithTenantID(context.Background(), tenantB), s.Table, outAt, 4000+i)
		retentionSeedRow(t, db, tenant.WithTenantID(context.Background(), tenantB), s.Table, inAt, 5000+i)
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 15 {
		t.Fatalf("结果数 = %d, want 15", len(results))
	}
	for _, r := range results {
		if r.Err != nil || r.Skipped != "" {
			t.Errorf("表 %s: Err=%v Skipped=%q, want 均空", r.Table, r.Err, r.Skipped)
		}
		if r.Deleted != 1 {
			t.Errorf("表 %s 删除 = %d, want 1（只删本租户窗外行）", r.Table, r.Deleted)
		}
	}
	for _, s := range specs {
		if got := retentionCountAt(t, db, s, tenantA, outAt); got != 1 {
			t.Errorf("表 %s 他租户（A）窗外行被误删 = %d, want 保留 1（逐租户扇出隔离）", s.Table, got)
		}
		if got := retentionCountAt(t, db, s, tenantA, inAt); got != 0 {
			t.Errorf("表 %s 他租户（A）不应有窗内行 = %d, want 0（夹具只种了窗外行）", s.Table, got)
		}
		if got := retentionCountAt(t, db, s, tenantB, outAt); got != 0 {
			t.Errorf("表 %s 本租户窗外行未删 = %d, want 0", s.Table, got)
		}
		if got := retentionCountAt(t, db, s, tenantB, inAt); got != 1 {
			t.Errorf("表 %s 本租户窗内行被误删 = %d, want 保留 1", s.Table, got)
		}
	}
}

func TestRetentionCleaner_NineSpecsRealTableBatchLimitDrains(t *testing.T) {
	db := testutil.NewTestDB(t, &model.APILog{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	specs := retentionTableSpecs()
	specs[0].AutomaticDeletionApproved = true
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs[:1])
	cleaner.batchLimit = 2

	now := time.Now()
	for i := 0; i < 5; i++ {
		if err := db.Create(&model.APILog{CreatedAt: now.Add(-400 * 24 * time.Hour)}).Error; err != nil {
			t.Fatalf("seed row %d: %v", i, err)
		}
	}

	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("结果异常: %+v", results)
	}
	if results[0].Deleted != 5 {
		t.Fatalf("单轮上限触发后应循环删完 = %d, want 5（2+2+1 三条语句）", results[0].Deleted)
	}
	var left int64
	if err := db.Model(&model.APILog{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("残留行数 = %d, want 0", left)
	}
	again := cleaner.RunOnce(context.Background())
	if again[0].Deleted != 0 {
		t.Fatalf("幂等重跑应删 0 行，实际 %d", again[0].Deleted)
	}
}

func TestRetentionSeeds_MatchSpecsParity(t *testing.T) {
	want := map[string]string{
		"api_logs_days":                   "30",
		"llm_routing_logs_days":           "90",
		"tool_call_audits_days":           "90",
		"feature_flag_eval_logs_days":     "30",
		"layer_decision_logs_days":        "30",
		"handoff_decisions_days":          "90",
		"trace_events_days":               "7",
		"geo_crawler_visits_days":         "7",
		"lead_analysis_cycles_days":       "7",
		"message_trace_days":              "7",
		"message_trace_pii_mask_days":     "30",
		"message_trace_body_null_days":    "90",
		"lead_mining_judgements_days":     "7",
		"platform_llm_usage_records_days": "180",
		"browser_audit_retention_days":    "90",
		"operation_logs_days":             "90",
		"agent_quality_receipts_days":     "30",
		"lead_analysis_receipts_days":     "7",
		"message_retention_enabled":       "false",
		"message_retention_dry_run":       "true",
		"message_hub_days":                "7",
		"session_messages_days":           "7",
		"inbox_conversations_days":        "7",
		"webhook_events_days":             "30",
		"retention_archives_days":         "90",
	}
	wantType := map[string]string{"message_retention_enabled": "bool", "message_retention_dry_run": "bool"}
	got := map[string]string{}
	for _, d := range DefaultParamDefs() {
		if d.Group == "retention" {
			got[d.Key] = d.DefaultValue
			expectedType := "int"
			if wantType[d.Key] != "" {
				expectedType = wantType[d.Key]
			}
			if d.ValueType != expectedType {
				t.Errorf("retention.%s ValueType = %q, want %s", d.Key, d.ValueType, expectedType)
			}
		}
	}
	if len(got) != len(want) {
		t.Fatalf("retention 组种子数 = %d, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("retention.%s DefaultValue = %q, want %q", k, got[k], v)
		}
	}
}

func TestRetentionCleaner_GeoSoftDeletedRowsArePhysicallyDeleted(t *testing.T) {
	db := testutil.NewTestDB(t, &geomodel.GeoCrawlerVisit{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	now := time.Now()
	outAt := now.Add(-8 * 24 * time.Hour)
	inAt := now.Add(-1 * time.Hour)
	active := geomodel.GeoCrawlerVisit{Source: geomodel.CrawlerSourceActiveUAProbe, CreatedAt: outAt}
	deleted := geomodel.GeoCrawlerVisit{Source: geomodel.CrawlerSourceActiveUAProbe, CreatedAt: outAt}
	recent := geomodel.GeoCrawlerVisit{Source: geomodel.CrawlerSourceActiveUAProbe, CreatedAt: inAt}
	for _, row := range []*geomodel.GeoCrawlerVisit{&active, &deleted, &recent} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed geo row: %v", err)
		}
	}
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatalf("soft delete geo row: %v", err)
	}
	specs := retentionTableSpecs()
	var geoSpecs []RetentionSpec
	for _, s := range specs {
		if s.Table == (geomodel.GeoCrawlerVisit{}).TableName() {
			geoSpecs = append(geoSpecs, s)
		}
	}
	results := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), geoSpecs).RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil || results[0].Deleted != 2 {
		t.Fatalf("geo 清理应物理删除活跃与已软删的过期行共 2 行，结果=%+v", results)
	}
	var left int64
	if err := db.Unscoped().Model(&geomodel.GeoCrawlerVisit{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != 1 {
		t.Fatalf("剩余 geo 行数 = %d, want 1（窗内行保留）", left)
	}
}

func TestRetentionCleaner_MaxRowsPerRunBudget(t *testing.T) {
	db := testutil.NewTestDB(t, &model.APILog{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	now := time.Now()
	for i := 0; i < 5; i++ {
		if err := db.Create(&model.APILog{CreatedAt: now.Add(-400 * 24 * time.Hour)}).Error; err != nil {
			t.Fatalf("seed row %d: %v", i, err)
		}
	}
	specs := retentionTableSpecs()
	specs[0].AutomaticDeletionApproved = true
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(db), specs[:1])
	cleaner.batchLimit = 2
	cleaner.maxRows = 3
	first := cleaner.RunOnce(context.Background())
	if len(first) != 1 || first[0].Err != nil || first[0].Deleted != 3 {
		t.Fatalf("单轮上限应截断到 3 行，结果=%+v", first)
	}
	second := cleaner.RunOnce(context.Background())
	if len(second) != 1 || second[0].Err != nil || second[0].Deleted != 2 {
		t.Fatalf("下一轮应续删剩余 2 行，结果=%+v", second)
	}
	var left int64
	if err := db.Model(&model.APILog{}).Count(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("残留行数 = %d, want 0", left)
	}
}

func TestRetentionCleanupTask_InitialDelayThenIntervalAndStop(t *testing.T) {
	var runs atomic.Int32
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(nil), []RetentionSpec{{
		Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 7,
		AutomaticDeletionApproved: true,
		Days:                      func(context.Context) int { return 7 },
		Delete: func(context.Context, time.Time, int) (int64, error) {
			runs.Add(1)
			return 0, nil
		},
	}})
	task := NewRetentionCleanupTask(cleaner)
	task.initialDelay = 80 * time.Millisecond
	task.runInterval = 60 * time.Millisecond
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	task.Start(runCtx)
	time.Sleep(30 * time.Millisecond)
	if runs.Load() != 0 {
		t.Fatalf("启动延迟未生效，30ms 时已执行 %d 次", runs.Load())
	}
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() < 2 {
		t.Fatalf("首次补跑与周期触发未完成，当前执行 %d 次", runs.Load())
	}
	cancelRun()
	stopCtx, cancelStop := context.WithTimeout(context.Background(), time.Second)
	defer cancelStop()
	task.Stop(stopCtx)
	stoppedAt := runs.Load()
	time.Sleep(150 * time.Millisecond)
	if runs.Load() != stoppedAt {
		t.Fatalf("Stop 后任务仍在执行：%d -> %d", stoppedAt, runs.Load())
	}
}
