package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestModelDispatchOutcome_LogicalRequestsAndVersionedAuthorization(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.LLMProvider{}, &model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	migration := migrations.NewModelDispatchOutcomesMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var initialOutcomes, initialAttempts int64
	if err := database.WithContext(ctx).Model(&model.ModelDispatchOutcome{}).Count(&initialOutcomes).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.ModelDispatchAttempt{}).Count(&initialAttempts).Error; err != nil {
		t.Fatal(err)
	}
	if initialOutcomes != 0 || initialAttempts != 0 {
		t.Fatalf("本夹具必须声明并清空两个调度表，outcomes=%d attempts=%d", initialOutcomes, initialAttempts)
	}
	repo := repository.NewModelDispatchOutcomeRepositoryWithDB(database)
	service := NewModelDispatchOutcomeService(repo)
	meta := ModelDispatchMeta{AccountID: 21, AgentID: 42, Module: "profile", TaskID: "task-7", Stage: "judge", PolicyVersion: 8}
	request := llm.DispatchRequest{Scenario: llm.ScenarioLowCost, Model: " target ", Prompt: "sample"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first/v1/chat/completions" {
			http.Error(w, "timeout", http.StatusRequestTimeout)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	for _, p := range dispatcher.GetProviderList() {
		dispatcher.RemoveProvider(p.Name)
	}
	for _, provider := range []string{"first", "second", "backup"} {
		modelName := "target"
		if provider == "backup" {
			modelName = "other"
		}
		dispatcher.AddProvider(llm.ProviderConfig{Name: provider, Model: modelName, Enabled: true, APIKey: "fixture", BaseURL: server.URL + "/" + provider + "/v1", AllowPrivateBaseURL: true})
	}
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLowCost, Provider: "backup"})
	valid := func(result *llm.DispatchResult) error {
		if result.Content != "ok" {
			return errors.New("缺少判定")
		}
		return nil
	}
	read := func(requestID string) model.ModelDispatchOutcome {
		t.Helper()
		var outcome model.ModelDispatchOutcome
		if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, requestID).Take(&outcome).Error; err != nil {
			t.Fatal(err)
		}
		return outcome
	}
	meta.RequestID = "A"
	invoke := func(ctx context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		pending := read("A")
		if pending.FinishedAt != nil || pending.RequestedModel != "target" || pending.TaskID != "task-7" || pending.Stage != "judge" || pending.Module != "profile" || pending.AgentID != 42 || pending.PolicyVersion != 8 {
			t.Fatalf("推理前应登记完整请求，实际 %+v", pending)
		}
		return dispatcher.Dispatch(ctx, req)
	}
	if _, err := service.Dispatch(ctx, meta, request, invoke, valid); err != nil {
		t.Fatal(err)
	}
	if got := read("A"); got.AttemptCount != 2 || !got.RequestedSuccess || !got.Effective || got.IsFallback || !got.StructureValid || got.FinishedAt == nil {
		t.Fatalf("同名重试只算一次成功，实际 %+v", got)
	}
	var attempts []model.ModelDispatchAttempt
	if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, "A").Order("sequence").Find(&attempts).Error; err != nil || len(attempts) != 2 || attempts[0].Failure != "timeout" || attempts[1].Failure != "" {
		t.Fatalf("应保存两次尝试及超时，实际 %+v %v", attempts, err)
	}
	if _, err := service.Dispatch(ctx, meta, request, invoke, valid); err == nil {
		t.Fatal("重复请求不得再次推理")
	}
	meta.RequestID, request.Model = "B", "absent"
	meta.AllowedFallbacks = map[string]uint64{"other": 8}
	if _, err := service.Dispatch(ctx, meta, request, dispatcher.Dispatch, valid); err != nil {
		t.Fatal(err)
	}
	if got := read("B"); !got.Effective || got.RequestedSuccess || !got.IsFallback || got.ActualModel != "other" || got.SelectionReason != "unregistered" || got.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("已授权备用应仅算有效分析，实际 %+v", got)
	}
	meta.RequestID, request.Scenario = "C", "absent"
	if _, err := service.Dispatch(ctx, meta, request, dispatcher.Dispatch, valid); err == nil {
		t.Fatal("无路由不得放行")
	}
	if got := read("C"); !got.NoResponse || got.Failure != "no_route" || got.AttemptCount != 0 || got.Effective || got.FinishedAt == nil {
		t.Fatalf("无路由仍需结算，实际 %+v", got)
	}
	meta.RequestID, request.Model, request.Scenario = "D", "target", llm.ScenarioLowCost
	meta.AllowedFallbacks = map[string]uint64{"target": 8}
	override := func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		return &llm.DispatchResult{Model: "target", Content: "ok", ModelFallbackReason: "global_override"}, nil
	}
	if _, err := service.Dispatch(ctx, meta, request, override, valid); err == nil {
		t.Fatal("同名覆盖不得放行")
	}
	if got := read("D"); !got.Overridden || got.RequestedSuccess || got.Effective || got.Failure != "global_override" {
		t.Fatalf("覆盖必须独立记录，实际 %+v", got)
	}
	meta.RequestID, request.Model = "E", " "
	if _, err := service.Dispatch(ctx, meta, request, dispatcher.Dispatch, valid); err != nil {
		t.Fatal(err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migration.Down(ctx); err != nil {
		t.Fatal(err)
	}
	counts, err := repo.Summary(ctx, 21, 42, "profile", "target", time.Time{})
	if err != nil || counts.Denominator != 4 || counts.Numerator != 1 || counts.Unspecified != 1 || counts.Overridden != 1 || counts.NoResponse != 1 || counts.TargetDenominator != 2 || counts.TargetNumerator != 1 || counts.Pending != 0 || counts.Attempts != 4 || counts.Effective != 3 || counts.Fallback != 2 {
		t.Fatalf("A-D 应为 1/4，E 单列，当前目标 1/2，实际 %+v %v", counts, err)
	}
	for _, tc := range []struct {
		id, actual, finish, content string
		version                     uint64
	}{
		{"wrong-version", "other", "stop", "ok", 7}, {"zero-version", "other", "stop", "ok", 0},
		{"wrong-name", "Other", "stop", "ok", 8}, {"degraded", "other", "degraded", "ok", 8},
		{"truncated", "other", "length", "ok", 8}, {"invalid", "other", "stop", "incomplete", 8},
		{"invalid-direct", "target", "stop", "incomplete", 8},
	} {
		meta.RequestID, request.Model = tc.id, "target"
		meta.AllowedFallbacks = map[string]uint64{"other": tc.version}
		call := func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
			return &llm.DispatchResult{Model: tc.actual, FinishReason: tc.finish, Content: tc.content}, nil
		}
		if _, err := service.Dispatch(ctx, meta, request, call, valid); err == nil {
			t.Fatalf("%s 不得放行", tc.id)
		}
		if got := read(tc.id); got.Effective || got.RequestedSuccess || got.Failure == "" {
			t.Fatalf("不合格结果必须记录失败，实际 %+v", got)
		}
	}
	meta.RequestID, request.Model = "invalid-retry-exhausted", "target"
	_, err = service.Dispatch(ctx, meta, request, func(_ context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		req.Trace.SelectionReason = "unselectable"
		req.Trace.Attempts = append(req.Trace.Attempts, llm.ModelAttempt{Provider: "first", Model: "target", Failure: "invalid_response"})
		return &llm.DispatchResult{Provider: "first", Model: "target", Content: "not json", FinishReason: "stop"}, llm.ErrLLMOutputInvalid
	}, valid)
	if got := read("invalid-retry-exhausted"); err == nil || got.NoResponse || got.Failure != "invalid_response" || got.AttemptCount != 1 {
		t.Fatalf("收到结构无效响应后重试失败仍应记录为响应失败，实际 %+v %v", got, err)
	}
	meta.RequestID = "cancelled"
	cancelled, cancel := context.WithCancel(ctx)
	_, err = service.Dispatch(cancelled, meta, request, func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		cancel()
		return nil, context.DeadlineExceeded
	}, valid)
	if got := read("cancelled"); err == nil || got.Failure != "timeout" || !got.NoResponse || got.FinishedAt == nil {
		t.Fatalf("超时后仍应结算，实际 %+v %v", got, err)
	}
}

func TestModelDispatchOutcomeDoesNotEraseEarlierInvalidResponseOnRetryFailure(t *testing.T) {
	trace := &llm.ModelDispatchTrace{Attempts: []llm.ModelAttempt{
		{Provider: "first", Model: "target", Failure: "invalid_response"},
		{Provider: "second", Model: "target", Failure: "timeout"},
	}}
	outcome := model.ModelDispatchOutcome{RequestedModel: "target"}
	err := evaluateModelResponse(&outcome, trace, nil, context.DeadlineExceeded, func(*llm.DispatchResult) error { return nil })
	if err == nil || outcome.NoResponse || outcome.Failure != "timeout" {
		t.Fatalf("重试超时不得抹去首次无效响应：no_response=%t failure=%q err=%v", outcome.NoResponse, outcome.Failure, err)
	}
}

func TestModelDispatchOutcome_StatusIsScopedAndReadOnly(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.ChannelAccount{}, &model.AIAgent{}, &model.LLMProvider{}, &model.ModelDispatchOutcome{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	agent := model.AIAgent{TenantID: 7, AgentCode: "test-profile", AgentType: "customer_profile", LLMModel: " target "}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 7, CustomerProfileAgentID: &agent.ID, ChannelID: 1, Name: "fixture", DataScope: "{}"}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []model.LLMProvider{
		{TenantID: 7, Name: "local", Model: "target", Enabled: false},
		{TenantID: 1, Name: "shared", Model: "target", Enabled: true},
		{TenantID: 8, Name: "private-record", Model: "target", Enabled: true, APIKey: "private-value"},
	} {
		if err := database.WithContext(tenant.WithTenantID(ctx, row.TenantID)).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewModelDispatchOutcomeRepositoryWithDB(database)
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	dispatcher.AddProvider(llm.ProviderConfig{TenantID: 8, Name: "private-record", Model: "target", Enabled: true, APIKey: "private-value"})
	svc := NewAgentModelStatusService(repo, dispatcher, func(_ context.Context, userID uint) (CustomerDataScope, error) {
		return CustomerDataScope{AllAccounts: userID == 10}, nil
	})
	query := AgentModelStatusQuery{AccountID: account.ID, AgentID: agent.ID, Module: "profile", UserID: 10, Role: "admin"}
	status, err := svc.Status(ctx, query)
	if err != nil || status.RequestedModel != "target" || status.Registered != 2 || status.Enabled != 1 || status.Loaded != 0 || status.Matching != 0 || status.Reason != "not_loaded" || status.RatePct != nil || status.LoadVersion == "" {
		t.Fatalf("只读诊断应区分登记和加载，实际 %+v %v", status, err)
	}
	encoded, err := json.Marshal(status)
	if err != nil || strings.Contains(string(encoded), "private-") || strings.Contains(string(encoded), "api_key") {
		t.Fatalf("诊断泄露提供者或凭据 %s", encoded)
	}
	dispatcher.AddProvider(llm.ProviderConfig{TenantID: 1, Name: "shared", Model: "target", QualityScore: 1, Enabled: true})
	loaded, err := svc.Status(ctx, query)
	if err != nil || loaded.Matching != 1 || loaded.LoadVersion == status.LoadVersion || loaded.Reason != "available" {
		t.Fatalf("加载后应显示一个匹配，实际 %+v %v", loaded, err)
	}
	for _, restricted := range []AgentModelStatusQuery{
		{AccountID: account.ID, AgentID: agent.ID, Module: "profile", UserID: 10, Role: "staff"},
		{AccountID: account.ID, AgentID: agent.ID, Module: "profile", UserID: 11, Role: "admin"},
		{AccountID: account.ID, AgentID: agent.ID + 1, Module: "profile", UserID: 10, Role: "admin"},
		{AccountID: account.ID, AgentID: agent.ID, Module: "lead", UserID: 10, Role: "admin"},
	} {
		if got, err := svc.Status(ctx, restricted); err == nil || got != nil {
			t.Fatalf("越权或绑定不符必须拒绝，实际 %+v", got)
		}
	}
	for _, invalid := range []context.Context{t.Context(), tenant.WithTenantID(ctx, 8), tenant.WithSystemScope(ctx)} {
		if got, err := svc.Status(invalid, query); err == nil || got != nil {
			t.Fatalf("租户不符必须拒绝，实际 %+v", got)
		}
	}
}

func TestModelDispatchOutcome_LeadVerdictAndReplyGeneration(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.LLMProvider{}, &model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	if err := migrations.NewModelDispatchOutcomesMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewModelDispatchOutcomeRepositoryWithDB(database)
	outcomeService := NewModelDispatchOutcomeService(repo)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := "您好，已为您处理。"
		if strings.Contains(r.URL.Path, "/lead/") {
			content = `{\"is_lead\":true,\"intent_type\":\"询价\",\"urgency\":\"high\",\"summary\":\"采购咨询\",\"evidence_msg_ids\":[\"hub:1\"],\"missing_info\":[]}`
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"`+content+`"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	for _, p := range dispatcher.GetProviderList() {
		dispatcher.RemoveProvider(p.Name)
	}
	dispatcher.AddProvider(llm.ProviderConfig{Name: "target-provider", Model: "target", Enabled: true, APIKey: "fixture", BaseURL: server.URL + "/lead/v1", AllowPrivateBaseURL: true})
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLowCost, Provider: "target-provider"})
	leadJudge := &leadReactDispatcherJudge{dispatcher: dispatcher, outcomeService: outcomeService}
	jctx := &LeadJudgeContext{
		JudgementID: "cycle-1", ChannelAccountID: 21, PolicyVersion: 3,
		AgentSnapshot: &LeadMiningConfigSnapshot{LeadAgentID: 42, Model: "target"},
		Messages:      []DetectionMessage{{MessageID: "hub:1", Content: "想采购设备", Role: "user", SenderID: "u1"}},
	}
	verdict, err := leadJudge.JudgeVerdict(ctx, jctx, LeadRecallResult{Matched: true})
	if err != nil || verdict == nil || !verdict.IsLead {
		t.Fatalf("线索判定走调度记录失败: verdict=%+v err=%v", verdict, err)
	}
	var leadOutcome model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND module = ?", 7, "lead").Take(&leadOutcome).Error; err != nil {
		t.Fatal(err)
	}
	if leadOutcome.RequestID == "" || leadOutcome.TaskID != "cycle-1" || leadOutcome.Stage != "lead_verdict" || leadOutcome.AccountID != 21 || leadOutcome.AgentID != 42 ||
		leadOutcome.PolicyVersion != 3 || leadOutcome.RequestedModel != "target" || leadOutcome.ActualModel != "target" || !leadOutcome.RequestedSuccess || !leadOutcome.Effective || leadOutcome.FinishedAt == nil || leadOutcome.AttemptCount != 1 {
		t.Fatalf("线索调度记录不完整: %+v", leadOutcome)
	}
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioSOPReply, Provider: "target-provider"})
	engine := &SalesEngine{dispatcher: dispatcher}
	engine.SetModelDispatchOutcomeService(outcomeService)
	replyReq := &SalesRequest{
		SessionID: "sess-1", MessageID: "msg-1", UserMessage: "你好，请问怎么办理", Platform: "qq",
		Config: &SalesEngineConfig{MaxTokens: 128}, AccountID: 21, PolicyVersion: 4,
		AgentContext: &AgentContext{AgentID: 42, LLMModel: "target"},
	}
	reply, _, _, err := engine.generateCandidate(ctx, replyReq, nil, nil, nil, "", nil, nil, nil)
	if err != nil || reply == "" {
		t.Fatalf("回复生成走调度记录失败: reply=%q err=%v", reply, err)
	}
	var replyOutcome model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND module = ?", 7, "reply").Take(&replyOutcome).Error; err != nil {
		t.Fatal(err)
	}
	if replyOutcome.RequestID == "" || replyOutcome.TaskID != "msg-1" || replyOutcome.Stage != "reply_generate" || replyOutcome.AccountID != 21 || replyOutcome.AgentID != 42 ||
		replyOutcome.PolicyVersion != 4 || replyOutcome.RequestedModel != "target" || !replyOutcome.RequestedSuccess || !replyOutcome.Effective || replyOutcome.FinishedAt == nil || replyOutcome.AttemptCount != 1 {
		t.Fatalf("回复调度记录不完整: %+v", replyOutcome)
	}
	fallbackReq := *replyReq
	fallbackReq.MessageID = "msg-2"
	fallbackReq.AgentContext = &AgentContext{AgentID: 42, LLMModel: "absent"}
	if _, _, _, err := engine.generateCandidate(ctx, &fallbackReq, nil, nil, nil, "", nil, nil, nil); err != nil {
		t.Fatalf("无显式策略时配置路由回退应可生成回复: %v", err)
	}
	var fallbackOutcome model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND module = ? AND task_id = ?", 7, "reply", "msg-2").Take(&fallbackOutcome).Error; err != nil {
		t.Fatal(err)
	}
	if fallbackOutcome.RequestedModel != "absent" || fallbackOutcome.RequestedSuccess || !fallbackOutcome.Effective || fallbackOutcome.FinishedAt == nil {
		t.Fatalf("配置路由回退应记录为有效降级: %+v", fallbackOutcome)
	}
}
