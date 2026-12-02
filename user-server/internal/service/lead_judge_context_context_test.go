package service

import (
	"strings"
	"testing"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

func testLeadJudgeView() *agentcontext.AgentConversationContext {
	return &agentcontext.AgentConversationContext{
		SnapshotID: "snap-judge",
		Scope: agentcontext.ConversationScope{
			TenantID:         7,
			Platform:         "douyin",
			ChannelAccountID: 11,
			BusLLMSessionID:  "llmsess-canonical",
			IsGroup:          true,
			GroupID:          "group-1",
		},
		Current: agentcontext.ContextMessage{
			MessageID: "hub:100", SenderID: "u1", Content: "谁有现货？", Visibility: agentcontext.VisibilityPublic,
		},
		Recent: []agentcontext.ContextMessage{
			{MessageID: "hub:99", SenderID: "u2", Content: "我有工厂现货", Visibility: agentcontext.VisibilityPublic},
			{MessageID: "hub:98", SenderID: "u3", Content: "我的报价是 100", Visibility: agentcontext.VisibilityPrivate},
		},
	}
}

func TestFilterLeadJudgeMessagesByContext(t *testing.T) {
	msgs := []DetectionMessage{
		{MessageID: "hub:99", Content: "我有工厂现货", SenderID: "u2", Visibility: agentcontext.VisibilityPublic},
		{MessageID: "hub:98", Content: "我的报价是 100", SenderID: "u3", Visibility: agentcontext.VisibilityPrivate},
		{MessageID: "hub:100", Content: "谁有现货？", SenderID: "u1", Visibility: agentcontext.VisibilityPublic},
	}
	got := filterLeadJudgeMessages(msgs, testLeadJudgeView())
	if len(got) != 2 || got[0].MessageID != "hub:99" || got[1].MessageID != "hub:100" {
		t.Fatalf("必须按 audience 过滤私有消息，got %+v", got)
	}
}

func TestLeadJudgeMessagesKeepRealEvidenceIDs(t *testing.T) {
	jctx := &LeadJudgeContext{
		Messages: []DetectionMessage{
			{MessageID: "hub:99", Content: "我有工厂现货", SenderID: "u2", Role: "user"},
			{MessageID: "hub:100", Content: "谁有现货？", SenderID: "u1", Role: "user"},
		},
	}
	msgs := leadJudgeMessagesWithEvidence(jctx)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if !strings.Contains(msgs[0].Content, "hub:99") || !strings.Contains(msgs[1].Content, "hub:100") {
		t.Fatalf("必须保留真实 MessageID 证据锚点: %+v", msgs)
	}
}

func TestLeadJudgeDispatchRequestBindsScenario(t *testing.T) {
	jctx := &LeadJudgeContext{
		ContextView: testLeadJudgeView(),
		Messages:    []DetectionMessage{{MessageID: "hub:100", Content: "谁有现货？"}},
	}
	msgs := leadJudgeMessagesWithEvidence(jctx)
	req := leadJudgeDispatchRequest(jctx, msgs)
	if req.ExecutionScenarioID != string(agentcontext.ExecutionScenarioLeadJudge) {
		t.Fatalf("got scenario %q", req.ExecutionScenarioID)
	}
	if req.LLMSessionRef != "llmsess-canonical" || req.RequestIdempotencyKey == "" {
		t.Fatalf("must bind canonical session/idempotency: %+v", req)
	}
	if req.MaxTokens < 4096 {
		t.Fatalf("推理模型输出预算必须容纳思考+正式回复, got %d", req.MaxTokens)
	}
}

func TestLeadJudgePromptDowngradesLegacySharedNotes(t *testing.T) {
	jctx := &LeadJudgeContext{SharedBusiness: SharedBusinessInput{
		Notes: []BusinessNote{{Source: "legacy", At: 1, Attribute: BusinessNoteLegacyUnverified, Text: "客户已付款"}},
	}}
	prompt := buildLeadJudgeSystemPrompt(jctx)
	if !strings.Contains(prompt, "待核实") {
		t.Fatalf("legacy note must be visibly downgraded: %q", prompt)
	}
	if strings.Contains(prompt, "属性=既成事实") {
		t.Fatalf("legacy note must never be stated as confirmed fact: %q", prompt)
	}
}

func TestLeadJudgeFrozenMessagesUseRealIDsAndDirection(t *testing.T) {
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(5, false)
	jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-real-ids", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	got := leadJudgeMessagesWithEvidence(jctx)
	if len(got) != 5 || !strings.Contains(got[1].Content, "hub:2") || !strings.Contains(got[2].Content, "hub:3") {
		t.Fatalf("必须从冻结原文保留真实数据库证据锚点：%+v", got)
	}
	if got[1].Role != "user" || got[2].Role != "assistant" || jctx.Messages[2].SenderID != snapshot.Messages[2].SenderID {
		t.Fatalf("双向消息必须保留发送方及方向：%+v", got)
	}
}
