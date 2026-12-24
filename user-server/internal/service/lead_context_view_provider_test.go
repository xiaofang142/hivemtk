package service

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestLeadFrozenContext_DetectionAndJudgeShareAuthorizedPayload(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
	var detected DetectionInput
	detect := svc.hitsProvider
	svc.hitsProvider = func(ctx context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		detected = in
		return detect(ctx, in)
	}
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{}); err != nil {
		t.Fatal(err)
	}
	if len(judge.calls) != 1 || detected.ContextView != judge.calls[0].ContextView || detected.Scope != judge.calls[0].Scope || !reflect.DeepEqual(detected.Messages, judge.calls[0].Messages) || !judge.allPinned {
		t.Fatalf("检测、判定与ReAct必须消费同一授权快照，检测=%+v，判定次数=%d", detected, len(judge.calls))
	}
}

func TestLeadFrozenContext_RejectsPrivateMessageOutsideGroupAudience(t *testing.T) {
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(5, true)
	snapshot.Messages[1].Content = "我的手机号是 13800138000"
	snapshot.Messages[1].Visibility = model.VisibilityPrivate
	snapshot.Messages[1].AudienceJSON = model.JSONStrings{"other-member"}
	if jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-private-audience", identity, policy, snapshot); err == nil || jctx != nil {
		t.Fatalf("缺少群可见性证明时必须拒绝整个快照：%+v，错误=%v", jctx, err)
	}
	snapshot.Messages[1].AudienceJSON = model.JSONStrings{identity.ConversationID}
	jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-group-audience", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	messages := leadJudgeMessagesWithEvidence(jctx)
	if len(messages) != 5 || !strings.Contains(messages[1].Content, "13800138000") || !strings.Contains(messages[1].Content, "hub:2") {
		t.Fatalf("取得群可见性证明后必须保留原文与真实锚点：%+v", messages)
	}
}

func TestLeadFrozenContext_BindsCanonicalSessionAcrossDetectionAndJudge(t *testing.T) {
	svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 8)
	var detected DetectionInput
	detect := svc.hitsProvider
	svc.hitsProvider = func(ctx context.Context, in DetectionInput) ([]model.LeadMiningHit, error) {
		detected = in
		return detect(ctx, in)
	}
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{}); err != nil {
		t.Fatal(err)
	}
	if len(judge.calls) != 1 {
		t.Fatalf("期望一个完整判定分块，实际=%d", len(judge.calls))
	}
	detectReq := leadDetectionDispatchRequest(detected, "system", nil)
	judgeReq := leadJudgeDispatchRequest(judge.calls[0], nil)
	if detectReq.LLMSessionRef == "" || detectReq.LLMSessionRef != jctx.Scope.BusLLMSessionID || judgeReq.LLMSessionRef != detectReq.LLMSessionRef {
		t.Fatalf("检测和判定必须绑定规范会话：detect=%q judge=%q", detectReq.LLMSessionRef, judgeReq.LLMSessionRef)
	}
	if detectReq.ExecutionScenarioID != string(agentcontext.ExecutionScenarioLeadDetect) || judgeReq.ExecutionScenarioID != string(agentcontext.ExecutionScenarioLeadJudge) || detectReq.RequestIdempotencyKey == judgeReq.RequestIdempotencyKey {
		t.Fatal("检测和判定必须使用各自执行场景与幂等键")
	}
}

func TestLeadFrozenContext_MissingSnapshotCannotFallBackToNilView(t *testing.T) {
	for _, missing := range []string{"scope", "view", "both"} {
		t.Run(missing, func(t *testing.T) {
			svc, judge, ctx, jctx, current := leadAnalysisBudgetFixture(t, 5)
			if missing != "view" {
				jctx.Scope = nil
			}
			if missing != "scope" {
				jctx.ContextView = nil
			}
			if result, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, LeadAnalysisBudget{}); err == nil || result != nil || len(judge.calls) != 0 || judge.fallback {
				t.Fatalf("缺失冻结快照不得调用降级判定：结果=%+v，错误=%v", result, err)
			}
		})
	}
}

func TestNewLeadContextViewProvider_BuildsGroupViewWithCanonicalSession(t *testing.T) {
	base := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	reader := &fakeAgentContextReader{messages: []HistoryMessage{
		builderTestMessage("hub:11", "u2", "群里公开问题", base.Add(-time.Minute), agentcontext.VisibilityPublic),
		builderTestMessage("hub:12", "u2", "私下报价秘密", base.Add(-30*time.Second), agentcontext.VisibilityMember),
	}}
	reader.messages[1].Audience = []string{"u2"}
	provider := NewLeadContextViewProvider(NewConversationContextBuilder(reader))
	if provider == nil {
		t.Fatal("builder 已装配时必须返回 provider")
	}
	ctx := tenant.WithTenantID(context.Background(), 7)
	load := func() (*agentcontext.AgentConversationContext, *agentcontext.ConversationScope) {
		view, scope, err := provider(ctx, "telegram", "3", "conv-1", "group-1", "u1", "hub:13", true)
		if err != nil {
			t.Fatalf("构建线索 ContextView 失败: %v", err)
		}
		return view, scope
	}
	view, scope := load()
	view2, scope2 := load()
	if view == nil || scope == nil || view2 == nil || scope2 == nil {
		t.Fatal("provider 必须同时返回快照与作用域")
	}
	if scope.GroupCode != "telegram" || scope.ChannelAccountID != 3 || scope.GroupID != "group-1" ||
		scope.ConversationID != "conv-1" || scope.StablePeerID != "u1" || !scope.IsGroup {
		t.Fatalf("作用域必须来自权威字段: %+v", scope)
	}
	if view.Current.MessageID != "hub:13" || view.Current.SenderID != "u1" {
		t.Fatalf("当前消息必须绑定真实 hub 消息: %+v", view.Current)
	}
	for _, msg := range view.Recent {
		if msg.MessageID == "hub:12" {
			t.Fatalf("其他成员的私有历史不得进入线索上下文: %+v", view.Recent)
		}
	}
	identity, err := agentcontext.DeriveScopeIdentity(*scope)
	if err != nil {
		t.Fatal(err)
	}
	if scope.BusLLMSessionID != identity.BusLLMSessionID {
		t.Fatalf("必须绑定 canonical session: got=%q want=%q", scope.BusLLMSessionID, identity.BusLLMSessionID)
	}
	ref1, _ := intentDispatchCallContext(view, string(agentcontext.ExecutionScenarioLeadDetect), "detect")
	ref2, _ := intentDispatchCallContext(view2, string(agentcontext.ExecutionScenarioLeadDetect), "detect")
	if ref1 == "" || ref1 != ref2 || ref1 != identity.BusLLMSessionID {
		t.Fatalf("同一 scope 必须复用 canonical session: %q / %q want %q", ref1, ref2, identity.BusLLMSessionID)
	}
	_ = scope2
}
