package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadReactDispatcherJudge_InvokesReActBeforeStructuredJudge(t *testing.T) {
	dispatcher, capture := newLeadReactTestDispatcher(t, false,
		`Action: query_historical_leads
Action Input: {"query":"u1"}`,
		"Final Answer: done",
		`{"is_lead":true,"intent_score":80,"lead_role":"demand","clue_type":"需求线索","summary":"采购意向","reason":"历史命中"}`,
	)
	resolver := LeadReactResolver{
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) {
			return "历史采购意向", nil
		},
		Customer360: func(context.Context, LeadReactTask, string) (string, error) {
			return "客户摘要", nil
		},
	}
	SetLeadReactHook(resolver, newLeadReactDispatch(dispatcher))
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })

	judge := &leadReactDispatcherJudge{dispatcher: dispatcher}
	jctx := &LeadJudgeContext{
		Messages: []DetectionMessage{{MessageID: "m1", Content: "这个能买吗", Role: "user", SenderID: "u1"}},
		Rule:     &model.LeadMiningRule{SystemDescription: "采购规则"},
	}
	jd, err := judge.JudgeWithContext(withLeadReactTask(leadReactTestContext(), leadReactTestTask()), jctx)
	if err != nil {
		t.Fatalf("二次判定失败: %v", err)
	}
	if jd.ReactOutcome == nil || jd.ReactOutcome.Degraded || len(jd.ReactOutcome.Evidence) != 1 {
		t.Fatalf("ReAct outcome 未进入结构化判定: %+v", jd)
	}
	if len(capture.requests) != 3 {
		t.Fatalf("应先两次 ReAct 再一次 structured judge，实际 %d 次", len(capture.requests))
	}
	last := renderLeadReactRequestText(capture.requests[2])
	if !strings.Contains(last, "历史采购意向") {
		t.Fatalf("结构化 judge 未消费 ReAct 证据: %s", last)
	}
}

func TestLeadReactDispatcherJudge_DegradedOutcomePersistsMachineState(t *testing.T) {
	dispatcher, _ := newLeadReactTestDispatcher(t, false,
		`Action: query_historical_leads
Action Input: {"query":"u1"}`,
		`{"is_lead":true,"intent_score":80,"lead_role":"demand","clue_type":"需求线索","summary":"候选","reason":"证据不足"}`,
	)
	SetLeadReactHook(LeadReactResolver{}, newLeadReactDispatch(dispatcher))
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })

	judge := &leadReactDispatcherJudge{dispatcher: dispatcher}
	jd, err := judge.JudgeWithContext(withLeadReactTask(leadReactTestContext(), leadReactTestTask()), &LeadJudgeContext{
		Messages: []DetectionMessage{{Content: "这个能买吗", Role: "user"}},
	})
	if err != nil {
		t.Fatalf("二次判定失败: %v", err)
	}
	if !jd.Degraded || jd.ReactOutcome == nil || !jd.ReactOutcome.Degraded {
		t.Fatalf("ReAct 降级必须进入 LeadJudgement 机器状态: %+v", jd)
	}
	if strings.Contains(jd.ReactOutcome.Reason, "db down") {
		t.Fatal("typed outcome 不得泄漏内部错误")
	}
}

func TestLeadReactDispatcherJudge_DegradedOutcomePersisted(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.LeadMiningJudgement{})
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(8, false)
	jctx, hub, err := buildLeadAnalysisContext(ctx, "lmj_react_degraded", identity, policy, snapshot)
	require.NoError(t, err)
	jctx.Hits = []model.LeadMiningHit{{Type: "keyword", Complete: true}}
	jctx.ReactDegraded = true
	jd := &LeadJudgement{IsLead: true, IntentScore: 60, Degraded: true, ReactOutcome: &LeadReactOutcome{
		Status: leadReactStatusDegraded, Reason: leadReactReasonToolFailed, Degraded: true,
		Evidence: []string{"[工具失败] query_historical_leads"},
	}}
	repo := repository.NewLeadMiningJudgementRepositoryWithDB(database)
	record, err := leadCycleJudgementRecord(7, hub, jd, jctx)
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, record))
	got, err := repo.GetByID(ctx, jctx.JudgementID)
	require.NoError(t, err)
	require.True(t, got.Degraded)
	require.False(t, got.EvidenceComplete)
	require.Contains(t, got.ResultJSON, "react_outcome")
	require.EqualValues(t, 91, got.ChannelAccountID)
	require.ElementsMatch(t, jctx.Evidence.RealMessageIDs(), []string(got.ContextMessageIDs))
}

func TestLeadReactDispatcherJudge_StructuredFailurePreservesOutcomeAndFrozenReceipts(t *testing.T) {
	svc, _, database, ctx := cycleServiceFixture(t)
	dispatcher, capture := newLeadReactTestDispatcher(t, false,
		`Action: query_historical_leads
Action Input: {"query":"u1"}`,
		"Final Answer: done",
		"structured judge unavailable",
	)
	SetLeadReactHook(LeadReactResolver{
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) {
			return "历史采购意向", nil
		},
		Customer360: func(context.Context, LeadReactTask, string) (string, error) {
			return "客户摘要", nil
		},
	}, newLeadReactDispatch(dispatcher))
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })

	svc.judge = &leadReactDispatcherJudge{dispatcher: dispatcher}
	first := cycleServiceMessage(t, database, ctx, 1, false)
	second := cycleServiceMessage(t, database, ctx, 2, false)
	require.NoError(t, svc.processCycle(ctx, first))
	err := svc.processCycle(ctx, second)
	var judgeErr *leadReactJudgeError
	require.ErrorAs(t, err, &judgeErr)
	require.NotNil(t, judgeErr.react)
	require.Equal(t, leadReactStatusOK, judgeErr.react.Status)
	require.False(t, judgeErr.react.Degraded)
	require.Len(t, judgeErr.react.Evidence, 1)
	require.Len(t, capture.requests, 3)
	require.Contains(t, renderLeadReactRequestText(capture.requests[2]), "历史采购意向")
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "running", cycle.Status)
	require.JSONEq(t, "{}", cycle.ResultJSON)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "frozen", receipt.State)
		require.Equal(t, cycle.CycleID, receipt.CycleID)
	}
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestLeadReactDispatcherJudge_MissingFrozenTaskDegrades(t *testing.T) {
	dispatcher, capture := newLeadReactTestDispatcher(t, false,
		`{"is_lead":true,"intent_score":60,"lead_role":"demand","reason":"候选"}`,
	)
	SetLeadReactHook(LeadReactResolver{
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) { return "history", nil },
		Customer360:     func(context.Context, LeadReactTask, string) (string, error) { return "summary", nil },
	}, newLeadReactDispatch(dispatcher))
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })

	jd, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(leadReactTestContext(), &LeadJudgeContext{
		Messages: []DetectionMessage{{Content: "这个能买吗", Role: "user"}},
	})
	if err != nil {
		t.Fatalf("structured judge 失败: %v", err)
	}
	if !jd.Degraded || jd.ReactOutcome == nil || jd.ReactOutcome.Status != leadReactStatusUnavailable || jd.ReactOutcome.Reason != leadReactReasonInvalidScope {
		t.Fatalf("缺 frozen task 必须 visible degraded: %+v", jd)
	}
	if len(capture.requests) != 1 {
		t.Fatalf("缺 frozen task 不得发起 ReAct 请求，实际 %d 次", len(capture.requests))
	}
}

func TestLeadReactDispatcherJudge_RawFallbackOutcomePersisted(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	dispatcher, _ := newLeadReactTestDispatcher(t, false,
		"Final Answer: done",
		`{"is_lead":true,"intent_score":60,"lead_role":"demand","reason":"候选"}`,
	)
	SetLeadReactHook(LeadReactResolver{
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) { return "raw history", nil },
		Customer360:     func(context.Context, LeadReactTask, string) (string, error) { return "", errLeadReactToolUnavailable },
	}, newLeadReactDispatch(dispatcher))
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })
	task := leadReactTestTask()
	task.CanonicalAccountID = 0
	task.ChannelID = 0
	task.AccountIDs = []string{"raw-ref"}
	task.SourceRef = "raw-ref"
	task.RawFallback = true
	jctx := &LeadJudgeContext{JudgementID: "lmj_react_raw", Messages: []DetectionMessage{{Content: "这个能买吗", Role: "user"}}}
	jd, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(withLeadReactTask(leadReactTestContext(), task), jctx)
	if err != nil {
		t.Fatalf("structured judge 失败: %v", err)
	}
	require.True(t, jd.Degraded)
	require.NotNil(t, jd.ReactOutcome)
	judge.result = jd
	first := cycleServiceMessage(t, database, ctx, 1, false)
	second := cycleServiceMessage(t, database, ctx, 2, false)
	require.NoError(t, svc.processCycle(ctx, first))
	require.Error(t, svc.processCycle(ctx, second))
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Count(&count).Error)
	require.Zero(t, count)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "frozen", receipt.State)
	}
	require.Len(t, judge.contexts, 1)
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	var policy leadCyclePolicy
	require.NoError(t, json.Unmarshal([]byte(cycle.PolicyJSON), &policy))
	var snapshot model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, Platform: second.Platform,
		Namespace: AccountNamespacePlatform, AccountID: second.AccountID, ConversationID: second.ConversationID, Module: "lead"}
	frozen, current, err := buildLeadAnalysisContext(ctx, cycle.CycleID, identity, policy, snapshot)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(judge.contexts[0].JudgementID, cycle.CycleID+":source:0:"))
	require.Equal(t, cycle.CycleID, frozen.JudgementID)
	frozen.ReactDegraded = true
	repo := repository.NewLeadMiningJudgementRepositoryWithDB(database)
	record, err := leadCycleJudgementRecord(7, current, jd, frozen)
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, record))
	got, err := repo.GetByID(ctx, frozen.JudgementID)
	require.NoError(t, err)
	require.True(t, got.Degraded)
	require.False(t, got.EvidenceComplete)
	require.Contains(t, got.ResultJSON, "raw_account_fallback")
}

func TestLeadReactDispatcherJudge_NoHookKeepsLegacyStructuredPath(t *testing.T) {
	SetLeadReactHook(LeadReactResolver{}, nil)
	dispatcher, capture := newLeadReactTestDispatcher(t, false,
		`{"is_lead":false,"intent_score":10,"lead_role":"unknown","reason":"无线索"}`,
	)
	judge := &leadReactDispatcherJudge{dispatcher: dispatcher}
	jd, err := judge.JudgeWithContext(context.Background(), &LeadJudgeContext{
		Messages: []DetectionMessage{{Content: "你好", Role: "user"}},
	})
	if err != nil || jd == nil || jd.IsLead || jd.ReactOutcome != nil {
		t.Fatalf("未装配 hook 应保持旧 structured 路径，jd=%+v,err=%v", jd, err)
	}
	if len(capture.requests) != 1 {
		t.Fatalf("未装配 hook 不应增加 ReAct 请求，实际 %d", len(capture.requests))
	}
}

var _ LLMJudge = (*leadReactDispatcherJudge)(nil)
var _ = llm.ScenarioLowCost
