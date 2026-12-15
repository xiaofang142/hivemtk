package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

type staticProfileReportScopeResolver struct {
	scope *CustomerDataScope
}

func (r *staticProfileReportScopeResolver) Resolve(context.Context, uint) (CustomerDataScope, error) {
	return *r.scope, nil
}

func profileReportScopeFixture() CustomerDataScope {
	return CustomerDataScope{
		UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-a"},
		AccountRules: []CustomerAccountRule{{AccountID: "acc-a", SourceAccountIDs: []string{"acc-a"}, Role: "writer"}},
	}
}

func TestProfileReportServiceScopedDataTasksAndDownloads(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	const tid = uint(9201)
	db := testutil.NewTestDB(t, &model.Customer{}, &model.AIInsightDraft{}, &model.FollowUpReminder{}, &model.FollowupRecord{}, &model.OperationLog{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	sys := tenant.WithSystemScope(context.Background())
	completedAt := time.Now().Add(-time.Hour)
	due := time.Now().Add(24 * time.Hour)
	seed := []any{
		&model.Customer{TenantID: tid, ID: "pr-a1", UnifiedID: "pr-a1", Name: "甲", SourceAccountID: "acc-a", Industry: "电子", OwnerUserID: crmAIUintPtr(7)},
		&model.Customer{TenantID: tid, ID: "pr-a2", UnifiedID: "pr-a2", Name: "乙", SourceAccountID: "acc-a", Industry: "食品", OwnerUserID: crmAIUintPtr(7)},
		&model.Customer{TenantID: tid, ID: "pr-b", UnifiedID: "pr-b", Name: "丙", SourceAccountID: "acc-b", Industry: "电子", OwnerUserID: crmAIUintPtr(8)},
		&model.FollowUpReminder{TenantID: tid, ID: "rem-done", CustomerID: "pr-a1", SourceAccountID: "acc-a", OwnerID: "7", Title: "已完成任务", Status: "done", CompletedAt: &completedAt, DueAt: due},
		&model.FollowUpReminder{TenantID: tid, ID: "rem-pending", CustomerID: "pr-a1", SourceAccountID: "acc-a", OwnerID: "7", Title: "待处理任务", Status: "pending", DueAt: due},
		&model.FollowUpReminder{TenantID: tid, ID: "rem-other", CustomerID: "pr-b", SourceAccountID: "acc-b", OwnerID: "8", Title: "他人任务", Status: "pending", DueAt: due},
		&model.FollowupRecord{TenantID: tid, RecordID: "fr-done", CustomerID: "pr-a1", SourceAccountID: "acc-a", ReminderID: "rem-done", OwnerID: 7, Result: "quoted", Content: "客户已确认报价 13812345678"},
	}
	for _, row := range seed {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("准备样本失败 %T: %v", row, err)
		}
	}
	contentA1, _ := json.Marshal(map[string]any{"suggestions": []map[string]any{{"kind": "profile", "content": "客户 13812345678 的电子画像", "confidence": 0.8, "confidence_source": "model_estimate", "rule_score": 1.0}}, "model": "test-model", "prompt_version": "v-test"})
	evidenceA1, _ := json.Marshal([]AIEvidence{{Type: "customer_field", Ref: "industry", Source: "customers", Snippet: "电子", OccurredAt: completedAt.UTC().Format(time.RFC3339)}})
	contentRejected, _ := json.Marshal(map[string]any{"suggestions": []map[string]any{{"kind": "profile", "content": "不应出现的拒绝建议", "confidence": 0.9}}})
	drafts := []*model.AIInsightDraft{
		{TenantID: tid, DraftID: "pr-draft-a1", EntityType: "customer", EntityID: "pr-a1", InsightType: "profile_action", Title: "A1建议", ContentJSON: contentA1, EvidenceJSON: evidenceA1, SourceRefsJSON: json.RawMessage("[]"), ProposedActionJSON: json.RawMessage(`{}`), AppliedActionJSON: json.RawMessage(`{}`), Status: "applied", ModelName: "test-model", PromptVersion: "v-test", Confidence: 0.8},
		{TenantID: tid, DraftID: "pr-draft-rejected", EntityType: "customer", EntityID: "pr-a2", InsightType: "profile_action", Title: "拒绝建议", ContentJSON: contentRejected, EvidenceJSON: evidenceA1, SourceRefsJSON: json.RawMessage("[]"), ProposedActionJSON: json.RawMessage(`{}`), AppliedActionJSON: json.RawMessage(`{}`), Status: "rejected", Confidence: 0.9},
	}
	if err := db.WithContext(sys).Create(&drafts).Error; err != nil {
		t.Fatalf("准备 AI 草稿失败: %v", err)
	}
	scope := profileReportScopeFixture()
	resolver := &staticProfileReportScopeResolver{scope: &scope}
	svc := NewProfileReportService()
	svc.scopeReader = resolver
	stages := map[string]string{"pr-a1": "quoted", "pr-a2": "lead", "pr-b": "quoted"}
	svc.stageOf = func(_ context.Context, id string) string { return stages[id] }

	created, err := svc.Create(ctx, 7, ProfileReportQuery{Format: "csv"})
	if err != nil {
		t.Fatalf("生成报告失败: %v", err)
	}
	report := created.Report
	if report.Count != 3 || report.EntryCount != 1 || report.TaskCount != 2 {
		t.Fatalf("报告数量应与受权来源一致: count=%d entries=%d tasks=%d", report.Count, report.EntryCount, report.TaskCount)
	}
	if len(report.Entries) != 1 || report.Entries[0].CustomerID != "pr-a1" || len(report.Entries[0].Evidence) == 0 {
		t.Fatalf("画像结论应仅含受权客户并保留证据: %+v", report.Entries)
	}
	statusByTask := map[string]ProfileReportTask{}
	for _, task := range report.Tasks {
		statusByTask[task.TaskID] = task
	}
	if statusByTask["rem-done"].Status != "done" || statusByTask["rem-done"].Result != "quoted" || statusByTask["rem-done"].FollowupRecordID != "fr-done" {
		t.Fatalf("已完成任务应回读结果与记录: %+v", statusByTask["rem-done"])
	}
	if statusByTask["rem-pending"].Status != "pending" || statusByTask["rem-pending"].OwnerID != "7" {
		t.Fatalf("待处理任务归属缺失: %+v", statusByTask["rem-pending"])
	}
	if _, exists := statusByTask["rem-other"]; exists {
		t.Fatal("权限外账号的任务不得进入报告")
	}
	if !created.Masked {
		t.Fatalf("受限账号导出应标记脱敏: %+v", created)
	}
	csvRows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(created.Snapshot.Content, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil || len(csvRows) != report.Count+1 {
		t.Fatalf("CSV 行数应与报告总数一致: rows=%d err=%v", len(csvRows), err)
	}
	if csvRows[0][0] != "row_type" || csvRows[2][0] != "task" {
		t.Fatalf("CSV 应包含任务行: %v", csvRows)
	}
	if strings.Contains(string(created.Snapshot.Content), "13812345678") {
		t.Fatal("CSV 含未脱敏手机号")
	}

	downloaded, err := svc.Download(ctx, 7, created.Key)
	if err != nil || downloaded.Format != "csv" || len(downloaded.Content) == 0 {
		t.Fatalf("创建者受限下载失败: %+v err=%v", downloaded, err)
	}
	otherActorScope := CustomerDataScope{UserID: 8, RestrictedAccounts: true, AccountIDs: []string{"acc-a"}, AccountRules: []CustomerAccountRule{{AccountID: "acc-a", SourceAccountIDs: []string{"acc-a"}, Role: "writer"}}}
	resolver.scope = &otherActorScope
	if _, err := svc.Download(ctx, 8, created.Key); !errors.Is(err, ErrProfileReportForbidden) {
		t.Fatalf("其他操作者下载应拒绝: %v", err)
	}
	resolver.scope = &scope
	if _, err := svc.Create(ctx, 7, ProfileReportQuery{Accounts: []string{"acc-b"}}); !errors.Is(err, ErrProfileReportForbidden) {
		t.Fatalf("权限外账号导出应拒绝: %v", err)
	}
	narrowed := &CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-other"}, AccountRules: []CustomerAccountRule{{AccountID: "acc-other", SourceAccountIDs: []string{"acc-other"}, Role: "writer"}}}
	narrowedResolver := &staticProfileReportScopeResolver{scope: narrowed}
	svc.scopeReader = narrowedResolver
	if _, err := svc.Download(ctx, 7, created.Key); !errors.Is(err, ErrProfileReportForbidden) {
		t.Fatalf("范围收窄后下载应拒绝: %v", err)
	}
	svc.scopeReader = resolver
	svc.store.nowFn = func() time.Time { return time.Now().Add(48 * time.Hour) }
	if _, err := svc.Download(ctx, 7, created.Key); !errors.Is(err, ErrProfileReportExpired) {
		t.Fatalf("过期报告下载应拒绝: %v", err)
	}
	svc.store.nowFn = nil

	xlsx, err := svc.Create(ctx, 7, ProfileReportQuery{Format: "xlsx"})
	if err != nil || xlsx.Format != "xlsx" || !strings.Contains(xlsx.Key, "|xlsx") {
		t.Fatalf("生成 XLSX 失败: %+v err=%v", xlsx, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(xlsx.Snapshot.Content), int64(len(xlsx.Snapshot.Content)))
	if err != nil {
		t.Fatalf("XLSX 不是有效 zip: %v", err)
	}
	var sheet string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			sheet = string(raw)
		}
	}
	if strings.Count(sheet, "<row ") != xlsx.Report.Count+1 {
		t.Fatalf("XLSX 行数应与报告总数一致: rows=%d want=%d", strings.Count(sheet, "<row "), xlsx.Report.Count+1)
	}
	if strings.Contains(sheet, "13812345678") {
		t.Fatal("XLSX 含未脱敏手机号")
	}

	filtered, err := svc.Create(ctx, 7, ProfileReportQuery{Stages: []string{"quoted"}, Industries: []string{"电子"}})
	if err != nil || filtered.Report.TaskCount != 2 || filtered.Report.EntryCount != 1 {
		t.Fatalf("三维度筛选应 AND 收敛: %+v err=%v", filtered.Report, err)
	}
	if _, err := svc.Create(ctx, 7, ProfileReportQuery{Stages: []string{"won"}}); err != nil || len(stages) == 0 {
		t.Fatalf("无匹配阶段应返回空报告: %v", err)
	}
}
