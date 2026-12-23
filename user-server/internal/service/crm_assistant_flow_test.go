package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type fakeAssistantDispatcher struct {
	requests []llm.DispatchRequest
	answer   string
	refs     []string
	err      error
}

func (f *fakeAssistantDispatcher) DispatchStructured(_ context.Context, req llm.DispatchRequest, schema any) (*llm.DispatchResult, error) {
	f.requests = append(f.requests, req)
	if f.err != nil {
		return nil, f.err
	}
	out, ok := schema.(*crmAssistantModelOutput)
	if !ok {
		return nil, errors.New("schema mismatch")
	}
	out.Answer, out.EvidenceRefs = f.answer, f.refs
	return &llm.DispatchResult{Provider: "test-provider", Model: "test-model", Content: "{}"}, nil
}

type firstEvidenceAssistantModel struct {
	calls int
	err   error
}

func (m *firstEvidenceAssistantModel) Answer(_ context.Context, _ string, evidence []CRMAssistantEvidence) (string, []string, error) {
	m.calls++
	if m.err != nil {
		return "", nil, m.err
	}
	if len(evidence) == 0 {
		return "不应生成", []string{"fake-ref"}, nil
	}
	return "基于授权证据：" + evidence[0].Source, []string{evidence[0].Ref}, nil
}

func TestCRMAssistantRealModelAdapterContract(t *testing.T) {
	dispatcher := &fakeAssistantDispatcher{answer: "客户需要回访", refs: []string{"customer:c-1"}}
	model := NewCRMAssistantLLMModel(dispatcher)
	evidence := []CRMAssistantEvidence{{Ref: "customer:c-1", Source: "customers", AccountID: "acc-a", Snippet: "客户 甲"}}
	text, refs, err := model.Answer(context.Background(), "哪些客户需要回访", evidence)
	if err != nil || text != "客户需要回访" || len(refs) != 1 || refs[0] != "customer:c-1" {
		t.Fatalf("模型封装应解析结构化回答与引用: text=%q refs=%v err=%v", text, refs, err)
	}
	if len(dispatcher.requests) != 1 {
		t.Fatalf("应调用一次结构化模型: %d", len(dispatcher.requests))
	}
	req := dispatcher.requests[0]
	if req.Scenario != llm.ScenarioLowCost || len(req.Messages) != 1 || !strings.Contains(req.Messages[0].Content, "哪些客户需要回访") || !strings.Contains(req.Messages[0].Content, "customer:c-1") {
		t.Fatalf("模型请求应携带问题与授权证据: %+v", req)
	}
	if _, _, err := model.Answer(context.Background(), "无证据", nil); err == nil {
		t.Fatal("无证据时模型封装必须拒绝")
	}
	if len(dispatcher.requests) != 1 {
		t.Fatal("无证据时不得调用模型")
	}
}

func TestCRMAssistant_CitedRefsDeduplicatesValidEvidence(t *testing.T) {
	svc := NewCRMAssistantService()
	svc.SetExecutor(&assistantFakeExecutor{evidence: map[string][]CRMAssistantEvidence{
		"crm.query_customer": {
			{Ref: "ev-1", Source: "customers", Title: "甲客户"},
			{Ref: "ev-2", Source: "customers", Title: "乙客户"},
		},
	}})
	svc.SetModel(&assistantFakeModel{text: "客户甲需要回访", refs: []string{"ev-1", "ev-1", "ev-fake"}})
	ans, err := svc.Ask(context.Background(), assistantScope(), "哪些客户需要回访", []CRMAssistantToolCall{{Name: "crm.query_customer", AccountID: "acc-a"}})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if ans.Status != "ok" || len(ans.CitedRefs) != 1 || ans.CitedRefs[0] != "ev-1" {
		t.Fatalf("有效引用应去重并剔除伪造 ref: %+v", ans)
	}
	if len(ans.Evidence) != 2 {
		t.Fatalf("应保留全部授权证据供回查: %+v", ans.Evidence)
	}
}

func TestCRMAssistantPromptIncludesStructuredEvidenceAndCitationRules(t *testing.T) {
	dispatcher := &fakeAssistantDispatcher{answer: "1. 甲客户有抖音投流需求", refs: []string{"supply_chain_item:i-1"}}
	model := NewCRMAssistantLLMModel(dispatcher)
	evidence := []CRMAssistantEvidence{
		{
			Ref: "supply_chain_item:i-1", Source: "supply_chain_items", ObjectType: "supply_chain_item", Role: "buyer",
			Title: "抖音投流", CustomerName: "甲客户", Specification: `{"location":"上海"}`, Price: "预算8000元/项目",
			ItemState: "当前可见", Snippet: "原始拼接摘要不应覆盖结构化字段",
		},
		{
			Ref: "supply_chain_match:p-1", Source: "supply_chain_matches", ObjectType: "supply_chain_match", Role: "buyer",
			Title: "抖音投流", CustomerName: "甲客户", CounterpartCustomerName: "乙客户", CounterpartTitle: "抖音投流报价",
			CounterpartPrice: "7000元/项目",
		},
	}
	text, refs, err := model.Answer(context.Background(), "谁能承接甲的抖音投流？", evidence)
	if err != nil || text == "" || len(refs) != 1 || refs[0] != "supply_chain_item:i-1" {
		t.Fatalf("模型适配器应返回回答与引用: text=%q refs=%v err=%v", text, refs, err)
	}
	if len(dispatcher.requests) != 1 {
		t.Fatalf("应调用一次模型: %d", len(dispatcher.requests))
	}
	req := dispatcher.requests[0]
	if req.MaxTokens < 2048 {
		t.Fatal("回答预算不得低于 2048，避免推理阶段或长回答被截断")
	}
	if !req.DisableThinking {
		t.Fatal("助手固定结构化回答应关闭推理阶段以避免空回复与高延迟")
	}
	for _, want := range []string{"只能依据", "无关", "禁止编造", "evidence_refs", "不要输出 ref 原串"} {
		if !strings.Contains(req.SystemPrompt, want) {
			t.Fatalf("系统提示缺少约束 %q: %s", want, req.SystemPrompt)
		}
	}
	prompt := req.Messages[0].Content
	for _, want := range []string{`"type":"供需条目"`, `"role":"买方需求"`, `"title":"抖音投流"`, `"customer":"甲客户"`, `"price":"预算8000元/项目"`, `"customer":"乙客户"`, `"title":"抖音投流报价"`, `"price":"7000元/项目"`} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("证据载荷缺少 %q: %s", want, prompt)
		}
	}
}

func TestSupplyChainAssistantLongKeywordRejectsLocationOnlyMatch(t *testing.T) {
	matcher := supplyChainAssistantKeywordMatcherFor("上海美业抖音投流")
	if !matcher.Matches("抖音投流", "上海美业抖音信息流投放") {
		t.Fatal("命中主题词的供给条目应通过相关度过滤")
	}
	if matcher.Matches("小红书达人种草投放", "上海美业短视频剪辑") {
		t.Fatal("仅命中上海/美业等泛化片段的无关撮合不应通过相关度过滤")
	}
	multi := supplyChainAssistantKeywordMatcherFor("上海美业抖音投流 剪辑")
	if !multi.Matches("短视频剪辑", "预算3200元/批") {
		t.Fatal("多主题问题中独立片段命中应保留")
	}
	shortRegion := supplyChainAssistantKeywordMatcherFor("上海家教")
	if !shortRegion.Matches("上海浦东小学英语一对一家教", "预算每小时260元") {
		t.Fatal("地域+主题短问题应命中同时包含地域与主题的条目")
	}
	if shortRegion.Matches("上海餐饮门店小红书封面设计", "预算人民币1800元/套") {
		t.Fatal("仅命中地域的无关条目不应通过短问题相关度过滤")
	}
	if !supplyChainAssistantKeywordMatcherFor("家教服务").Matches("家教服务", "上海浦东") {
		t.Fatal("带通用后缀的短短语应保留主题词命中")
	}
}

func TestCRMAssistantExtractiveFallbackOnModelFailure(t *testing.T) {
	for _, dispatcher := range []*fakeAssistantDispatcher{
		{err: errors.New("provider reasoning only")},
		{answer: "", refs: nil},
		{answer: "模型回答", refs: []string{"not-in-evidence"}},
	} {
		model := NewCRMAssistantLLMModel(dispatcher)
		evidence := []CRMAssistantEvidence{
			{Ref: "item:1", Source: "supply_chain_items", ObjectType: "supply_chain_item", Role: "buyer", Title: "抖音投流", CustomerName: "甲客户", Price: "预算8000元", ItemState: "当前可见"},
			{Ref: "source:1", Source: "message_hub", ObjectType: "source_evidence", Title: "抖音投流", CustomerName: "甲客户", Excerpt: "需要上海抖音投流"},
		}
		text, refs, err := model.Answer(context.Background(), "谁能承接抖音投流", evidence)
		if err != nil || !strings.Contains(text, "授权证据整理") || !strings.Contains(text, "抖音投流") || len(refs) != 2 {
			t.Fatalf("模型失败或空引用时应输出证据化兜底回答: text=%q refs=%v err=%v", text, refs, err)
		}
		for _, line := range strings.Split(text, "\n")[1:] {
			if !strings.HasPrefix(line, "- [") {
				t.Fatalf("兜底证据行应使用项目符号并标注类型: %q", text)
			}
		}
	}
}

func TestCRMAssistantFallbackRespectsCanceledContext(t *testing.T) {
	dispatcher := &fakeAssistantDispatcher{err: context.Canceled}
	model := NewCRMAssistantLLMModel(dispatcher)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	evidence := []CRMAssistantEvidence{{Ref: "item:1", Source: "supply_chain_items", ObjectType: "supply_chain_item", Title: "抖音投流"}}
	if _, _, err := model.Answer(ctx, "谁能承接", evidence); err == nil {
		t.Fatal("请求已取消时不得用兜底摘要伪装成功")
	}
}

func TestCRMAssistantPromptCapsEvidenceAndKeepsSourceExcerpts(t *testing.T) {
	evidence := make([]CRMAssistantEvidence, 0, 16)
	for i := 0; i < 12; i++ {
		evidence = append(evidence, CRMAssistantEvidence{
			Ref: "item:" + string(rune('a'+i)), Source: "supply_chain_items", ObjectType: "supply_chain_item",
			Title: "需求", CustomerName: "客户", Price: "100元", Specification: "规格",
		})
	}
	for i := 0; i < 4; i++ {
		evidence = append(evidence, CRMAssistantEvidence{
			Ref: "source:" + string(rune('a'+i)), Source: "message_hub", ObjectType: "source_evidence",
			Title: "需求", Excerpt: "原话内容",
		})
	}
	prompt, err := crmAssistantModelPrompt("查需求", evidence)
	if err != nil {
		t.Fatalf("构建提示词失败: %v", err)
	}
	if got := strings.Count(prompt, `"ref":`); got != 8 {
		t.Fatalf("提示词证据数应封顶 8，实际 %d", got)
	}
	for _, want := range []string{`"ref":"item:a"`, `"ref":"item:f"`, `"ref":"source:a"`, `"ref":"source:b"`} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("提示词应保留结构化条目与原文摘录 %s: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, `"ref":"item:g"`) || strings.Contains(prompt, `"ref":"item:l"`) || strings.Contains(prompt, `"ref":"source:c"`) {
		t.Fatalf("提示词不应塞入全部证据: %s", prompt)
	}
}

func TestCRMAssistantPromptDiversifiesPrimaryEvidence(t *testing.T) {
	evidence := make([]CRMAssistantEvidence, 0, 15)
	for i := 0; i < 6; i++ {
		suffix := string(rune('a' + i))
		evidence = append(evidence,
			CRMAssistantEvidence{Ref: "item:" + suffix, Source: "supply_chain_items", ObjectType: "supply_chain_item", Title: "需求", Price: "100元"},
			CRMAssistantEvidence{Ref: "match:" + suffix, Source: "supply_chain_matches", ObjectType: "supply_chain_match", Title: "需求", CounterpartTitle: "服务"},
		)
	}
	for i := 0; i < 3; i++ {
		evidence = append(evidence, CRMAssistantEvidence{Ref: "source:" + string(rune('a'+i)), Source: "message_hub", ObjectType: "source_evidence", Excerpt: "原话"})
	}
	prompt, err := crmAssistantModelPrompt("谁能承接需求", evidence)
	if err != nil {
		t.Fatalf("构建提示词失败: %v", err)
	}
	for _, want := range []string{`"ref":"item:a"`, `"ref":"match:a"`, `"ref":"item:b"`, `"ref":"match:b"`, `"ref":"source:a"`, `"ref":"source:b"`} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("提示词应混合条目、匹配与原文证据 %s: %s", want, prompt)
		}
	}
	if got := strings.Count(prompt, `"ref":`); got != 8 {
		t.Fatalf("提示词证据数应封顶 8，实际 %d", got)
	}
}

func TestCRMAssistantScopedToolsDuplicateQuestionAndPersistentAudit(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	const tid = uint(9301)
	db := testutil.NewTestDB(t, &model.Customer{}, &model.FollowUpReminder{}, &model.OperationLog{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	sys := tenant.WithSystemScope(context.Background())
	due := time.Now().Add(3 * time.Hour)
	seed := []any{
		&model.Customer{TenantID: tid, ID: "as-cust-a", UnifiedID: "as-cust-a", Name: "甲客户", SourceAccountID: "acc-a", Industry: "电子", OwnerUserID: crmAIUintPtr(7)},
		&model.Customer{TenantID: tid, ID: "as-cust-b", UnifiedID: "as-cust-b", Name: "乙客户", SourceAccountID: "acc-b", Industry: "电子", OwnerUserID: crmAIUintPtr(8)},
		&model.FollowUpReminder{TenantID: tid, ID: "as-rem-a", CustomerID: "as-cust-a", SourceAccountID: "acc-a", OwnerID: "7", Title: "跟进甲", Status: "pending", DueAt: due},
		&model.FollowUpReminder{TenantID: tid, ID: "as-rem-b", CustomerID: "as-cust-b", SourceAccountID: "acc-b", OwnerID: "8", Title: "跟进乙", Status: "pending", DueAt: due},
	}
	for _, row := range seed {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("准备样本失败 %T: %v", row, err)
		}
	}
	scopeA := CustomerDataScope{OperatorName: "emp-a", UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-a"}, AccountRules: []CustomerAccountRule{{AccountID: "acc-a", SourceAccountIDs: []string{"acc-a"}, Role: "writer"}}}
	scopeB := CustomerDataScope{OperatorName: "emp-b", UserID: 8, RestrictedAccounts: true, AccountIDs: []string{"acc-b"}, AccountRules: []CustomerAccountRule{{AccountID: "acc-b", SourceAccountIDs: []string{"acc-b"}, Role: "writer"}}}
	modelA := &firstEvidenceAssistantModel{}
	svc := NewCRMAssistantService()
	svc.SetExecutor(NewCRMAssistantReadOnlyExecutor())
	svc.SetModel(modelA)
	svc.SetAudit(NewCRMAssistantOperationAudit())
	scope := CRMAssistantScope{TenantID: tid, EmployeeID: 7, SessionID: "session-a", CustomerDataScope: scopeA}
	calls := []CRMAssistantToolCall{{Name: "crm.query_customer"}, {Name: "crm.query_followup"}, {Name: "crm.view_360", Ref: "as-cust-b"}}
	answerA, err := svc.Ask(ctx, scope, "我的客户和待办", calls)
	if err != nil || answerA.Status != "ok" {
		t.Fatalf("助手回答失败: %+v err=%v", answerA, err)
	}
	if len(answerA.Evidence) != 2 {
		t.Fatalf("应仅返回本人授权客户与任务证据: %+v", answerA.Evidence)
	}
	for _, ev := range answerA.Evidence {
		if strings.Contains(ev.Ref, "as-cust-b") || strings.Contains(ev.Ref, "as-rem-b") || ev.AccountID != "acc-a" {
			t.Fatalf("出现权限外证据: %+v", ev)
		}
	}
	if answerA.Text == "" || !strings.Contains(answerA.Text, "customers") {
		t.Fatalf("回答应基于授权证据: %+v", answerA)
	}
	var crossAllowed bool
	for _, record := range answerA.ToolCalls {
		if record.Name == "crm.view_360" && (record.Allowed || record.Reason == "") {
			crossAllowed = true
		}
	}
	if crossAllowed {
		t.Fatalf("越权 360 查询应被拒绝并留痕: %+v", answerA.ToolCalls)
	}
	followUp, err := svc.Ask(ctx, scope, "继续追问即将到期的任务", []CRMAssistantToolCall{{Name: "crm.query_followup"}})
	if err != nil || followUp.Status != "ok" || followUp.SessionID != "session-a" || len(followUp.Evidence) != 1 || !strings.Contains(followUp.Evidence[0].Ref, "as-rem-a") {
		t.Fatalf("同会话追问应继续只返回本人授权证据: %+v err=%v", followUp, err)
	}

	modelB := &firstEvidenceAssistantModel{}
	svcB := NewCRMAssistantService()
	svcB.SetExecutor(NewCRMAssistantReadOnlyExecutor())
	svcB.SetModel(modelB)
	svcB.SetAudit(NewCRMAssistantOperationAudit())
	answerB, err := svcB.Ask(ctx, CRMAssistantScope{TenantID: tid, EmployeeID: 8, SessionID: "session-b", CustomerDataScope: scopeB}, "我的客户和待办", []CRMAssistantToolCall{{Name: "crm.query_customer"}, {Name: "crm.query_followup"}})
	if err != nil || answerB.Status != "ok" || len(answerB.Evidence) != 2 {
		t.Fatalf("员工乙同问题应返回本人证据: %+v err=%v", answerB, err)
	}
	for _, ev := range answerB.Evidence {
		if ev.AccountID != "acc-b" || (!strings.Contains(ev.Ref, "as-cust-b") && !strings.Contains(ev.Ref, "as-rem-b")) {
			t.Fatalf("员工乙出现无关证据: %+v", ev)
		}
	}
	if answerA.Text == "" || answerA.Evidence[0].Ref == answerB.Evidence[0].Ref {
		t.Fatal("两名员工同问题应返回各自客户证据")
	}

	noEvidenceModel := &firstEvidenceAssistantModel{}
	svcNo := NewCRMAssistantService()
	svcNo.SetExecutor(NewCRMAssistantReadOnlyExecutor())
	svcNo.SetModel(noEvidenceModel)
	svcNo.SetAudit(NewCRMAssistantOperationAudit())
	noEv, err := svcNo.Ask(ctx, scope, "无权问题", []CRMAssistantToolCall{{Name: "crm.query_customer", AccountID: "acc-b"}, {Name: "send_message"}})
	if err != nil || noEv.Status != "degraded_no_evidence" || noEv.Text != "" || noEvidenceModel.calls != 0 {
		t.Fatalf("无证据应 fail-closed 不调用模型: %+v calls=%d err=%v", noEv, noEvidenceModel.calls, err)
	}

	var toolLogs, answerLogs []model.OperationLog
	if err := db.WithContext(sys).Where("tenant_id = ? AND module = ? AND action = ?", tid, "crm_assistant", "assistant_tool_call").Find(&toolLogs).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.WithContext(sys).Where("tenant_id = ? AND module = ? AND action = ?", tid, "crm_assistant", "assistant_answer").Find(&answerLogs).Error; err != nil {
		t.Fatal(err)
	}
	if len(toolLogs) < 8 || len(answerLogs) < 4 {
		t.Fatalf("工具调用与回答都应持久化审计: tool=%d answer=%d", len(toolLogs), len(answerLogs))
	}
	foundAnswerAudit := false
	for _, log := range answerLogs {
		if log.ResourceID != "session-a" || log.UserID != 7 || log.TenantID != tid || log.Username != "emp-a" {
			continue
		}
		var detail map[string]any
		if json.Unmarshal([]byte(log.Detail), &detail) != nil {
			t.Fatal("审计明细不是 JSON")
		}
		refs, _ := detail["evidence_refs"].([]any)
		if detail["session_id"] == "session-a" && detail["status"] == "ok" && len(refs) == 2 && detail["operator_id"] == float64(7) && detail["tenant_id"] == float64(tid) && detail["answer_excerpt"] != "" {
			foundAnswerAudit = true
			break
		}
	}
	if !foundAnswerAudit {
		t.Fatalf("回答审计缺少会话/操作人/租户/证据引用/摘录: %+v", answerLogs)
	}
	var foundToolAudit bool
	for _, log := range toolLogs {
		var detail map[string]any
		if json.Unmarshal([]byte(log.Detail), &detail) == nil && detail["session_id"] == "session-a" && detail["name"] == "crm.view_360" && detail["allowed"] == false {
			foundToolAudit = true
			break
		}
	}
	if !foundToolAudit {
		t.Fatalf("工具拒绝调用未持久化审计: %+v", toolLogs)
	}
}

func TestCRMAssistantActionConfirmIdempotentAuditAndZeroWrite(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	const tid = uint(9302)
	db := testutil.NewTestDB(t,
		&model.Customer{}, &model.SystemUser{}, &model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.AIInsightDraft{}, &model.FollowUpReminder{}, &model.FollowupRecord{}, &model.OperationLog{},
		&model.Company{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Opportunity{},
	)
	if db == nil {
		t.Fatal("测试库不可用")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	sys := tenant.WithSystemScope(context.Background())
	seed := []any{
		&model.Customer{TenantID: tid, ID: "act-cust-1", UnifiedID: "act-cust-1", Name: "甲", SourceAccountID: "acc-a", Industry: "电子", OwnerUserID: crmAIUintPtr(7)},
		&model.SystemUser{TenantID: tid, ID: 7, Username: "actor7", Password: "x", Role: model.SystemUserRoleAdmin, Enabled: true, Status: 1},
		&model.SystemUser{TenantID: tid, ID: 8, Username: "owner8", Password: "x", Role: model.SystemUserRoleAdmin, Enabled: true, Status: 1},
		&model.SystemUser{TenantID: tid, ID: 9, Username: "owner9", Password: "x", Role: "staff", Enabled: true, Status: 1},
	}
	for _, row := range seed {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("准备样本失败 %T: %v", row, err)
		}
	}
	scope := CRMAssistantScope{
		TenantID: tid, EmployeeID: 7, SessionID: "sess-action",
		CustomerDataScope: CustomerDataScope{
			OperatorName: "actor7", UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acc-a"},
			AccountRules: []CustomerAccountRule{{AccountID: "acc-a", SourceAccountIDs: []string{"acc-a"}, Role: "writer"}},
		},
	}
	actionSvc := NewCRMAssistantActionService()
	due := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	input := CRMAssistantActionConfirmInput{
		RequestID: "req-001", BusinessType: "followup", CustomerID: "act-cust-1", OwnerID: 8,
		Title: "助手建议回访", Content: "确认报价", DueAt: due, Evidence: []string{"customer:act-cust-1"},
	}
	first, err := actionSvc.Confirm(ctx, scope, input)
	if err != nil || !first.Applied || first.ReminderID == "" || first.Replay {
		t.Fatalf("首次确认应落任务: %+v err=%v", first, err)
	}
	second, err := actionSvc.Confirm(ctx, scope, input)
	if err != nil || !second.Applied || !second.Replay || second.ReminderID != first.ReminderID {
		t.Fatalf("重放同一请求编号应幂等: %+v err=%v", second, err)
	}
	var reminderCount int64
	if err := db.WithContext(sys).Model(&model.FollowUpReminder{}).Where("tenant_id = ? AND action_key = ?", tid, "crm_assistant:9302:7:req-001").Count(&reminderCount).Error; err != nil || reminderCount != 1 {
		t.Fatalf("重放两次只应有一条任务: count=%d err=%v", reminderCount, err)
	}
	var reminder model.FollowUpReminder
	if err := db.WithContext(sys).Where("tenant_id = ? AND id = ?", tid, first.ReminderID).First(&reminder).Error; err != nil {
		t.Fatal(err)
	}
	if reminder.OwnerID != "8" || reminder.CustomerID != "act-cust-1" || reminder.SourceAccountID != "acc-a" || reminder.Status != "pending" || reminder.Title != "助手建议回访" {
		t.Fatalf("任务归属或内容异常: %+v", reminder)
	}
	pending, err := NewFollowUpServiceWithStore(nil, repository.NewFollowUpReminderRepository()).GetDailyCalendarWithError(ctx, "8", due)
	if err != nil || len(pending) != 1 || pending[0].ID != first.ReminderID {
		t.Fatalf("确认后的任务应出现在负责人今日跟进: %+v err=%v", pending, err)
	}
	ownerScope := CustomerDataScope{UserID: 8, AllAccounts: true}
	if err := NewFollowupRecordService().CompleteScoped(ctx, ownerScope, first.ReminderID, FollowUpResultQuoted, "已确认报价"); err != nil {
		t.Fatalf("负责人完成任务失败: %v", err)
	}
	var records []model.FollowupRecord
	if err := db.WithContext(sys).Where("tenant_id = ? AND reminder_id = ?", tid, first.ReminderID).Find(&records).Error; err != nil || len(records) != 1 || records[0].Result != "quoted" {
		t.Fatalf("完成任务应输出唯一跟进记录: %+v err=%v", records, err)
	}

	var auditLogs []model.OperationLog
	if err := db.WithContext(sys).Where("tenant_id = ? AND module = ? AND action = ? AND resource_id = ?", tid, "crm_assistant", "assistant_action_confirm", "req-001").Find(&auditLogs).Error; err != nil {
		t.Fatal(err)
	}
	if len(auditLogs) < 2 {
		t.Fatalf("首次与重放确认都应有持久化审计: %d", len(auditLogs))
	}
	var successAudit bool
	for _, log := range auditLogs {
		var detail map[string]any
		if json.Unmarshal([]byte(log.Detail), &detail) != nil {
			t.Fatal("行动审计明细非法")
		}
		if detail["success"] == true && detail["reminder_id"] == first.ReminderID && detail["request_id"] == "req-001" && detail["session_id"] == "sess-action" && detail["operator_id"] == float64(7) && detail["tenant_id"] == float64(tid) {
			successAudit = true
		}
	}
	if !successAudit {
		t.Fatalf("任务确认审计未记录操作人/租户/会话/任务编号: %+v", auditLogs)
	}

	for _, tc := range []struct {
		name  string
		input CRMAssistantActionConfirmInput
		scope CRMAssistantScope
		want  error
	}{
		{name: "missing_evidence", input: CRMAssistantActionConfirmInput{RequestID: "req-no-evidence", CustomerID: "act-cust-1", OwnerID: 8, DueAt: due}, scope: scope, want: ErrAssistantActionNoEvidence},
		{name: "expired_due", input: CRMAssistantActionConfirmInput{RequestID: "req-expired", CustomerID: "act-cust-1", OwnerID: 8, DueAt: time.Now().Add(-time.Hour), Evidence: []string{"customer:act-cust-1"}}, scope: scope, want: ErrAssistantActionExpired},
		{name: "unauthorized_owner", input: CRMAssistantActionConfirmInput{RequestID: "req-owner-denied", CustomerID: "act-cust-1", OwnerID: 9, DueAt: due, Evidence: []string{"customer:act-cust-1"}}, scope: scope, want: ErrCRMActionOwnerForbidden},
		{name: "unsupported_type", input: CRMAssistantActionConfirmInput{RequestID: "req-bad-type", BusinessType: "opportunity", CustomerID: "act-cust-1", OwnerID: 8, DueAt: due, Evidence: []string{"customer:act-cust-1"}}, scope: scope, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := reminderCountAt(t, db, tid)
			_, err := actionSvc.Confirm(ctx, tc.scope, tc.input)
			if err == nil {
				t.Fatalf("%s 应被拒绝", tc.name)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("%s 错误类型不符: %v want=%v", tc.name, err, tc.want)
			}
			if after := reminderCountAt(t, db, tid); after != before {
				t.Fatalf("%s 错误路径不得写任务: before=%d after=%d", tc.name, before, after)
			}
		})
	}
	revoked := scope
	revoked.AccountIDs = []string{"acc-b"}
	revoked.AccountRules = []CustomerAccountRule{{AccountID: "acc-b", SourceAccountIDs: []string{"acc-b"}, Role: "writer"}}
	before := reminderCountAt(t, db, tid)
	if _, err := actionSvc.Confirm(ctx, revoked, CRMAssistantActionConfirmInput{RequestID: "req-revoked", CustomerID: "act-cust-1", OwnerID: 8, DueAt: due, Evidence: []string{"customer:act-cust-1"}}); !errors.Is(err, ErrAssistantForbidden) {
		t.Fatalf("撤权后确认应拒绝: %v", err)
	}
	if _, err := actionSvc.Confirm(ctx, revoked, input); !errors.Is(err, ErrAssistantForbidden) {
		t.Fatalf("撤权后重放既有请求也应拒绝: %v", err)
	}
	if after := reminderCountAt(t, db, tid); after != before {
		t.Fatalf("撤权后不得新增任务: before=%d after=%d", before, after)
	}
}

func reminderCountAt(t *testing.T, db *gorm.DB, tid uint) int64 {
	t.Helper()
	var count int64
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.FollowUpReminder{}).Where("tenant_id = ?", tid).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}
