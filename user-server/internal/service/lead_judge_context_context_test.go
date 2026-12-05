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

func TestLeadJudgeContext_FrozenHistoryUsesRealIDs(t *testing.T) {
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(2, false)
	snapshot.Messages[0].ID = 12
	snapshot.Messages[0].MsgID = "real-12"
	snapshot.Messages[1].ID = 13
	snapshot.Messages[1].MsgID = "real-13"
	snapshot.Messages[1].Direction = "outbound"
	snapshot.CycleMessageIDs = []string{"12"}
	jctx, _, err := buildLeadAnalysisContext(ctx, "cycle-real-history-ids", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	got := jctx.Messages
	if len(got) != 2 || got[0].MessageID != "hub:12" || got[1].MessageID != "hub:13" {
		t.Fatalf("历史消息必须使用真实数据库证据标识：%+v", got)
	}
	if got[0].Role != "user" || got[1].Role != "assistant" {
		t.Fatalf("历史消息必须保留真实双向角色：%+v", got)
	}
	if !jctx.Evidence.ReferencesValid([]string{"hub:12", "real-12", "hub:13", "real-13"}) {
		t.Fatal("冻结证据必须保留数据库锚点和原始消息标识")
	}
	messages := leadJudgeMessagesWithEvidence(jctx)
	if len(messages) != 2 || !strings.Contains(messages[0].Content, "hub:12") || !strings.Contains(messages[1].Content, "hub:13") {
		t.Fatalf("判定模型必须收到同一份真实历史证据标识：%+v", messages)
	}
}
