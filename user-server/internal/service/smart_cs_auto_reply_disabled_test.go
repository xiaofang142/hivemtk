package service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	ragcache "hivemtk-user/internal/aiagent/rag/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func requireSilentHandoff(t *testing.T, result *HandleResult) {
	t.Helper()
	if result == nil || result.SessionID == "" {
		t.Fatal("关闭自动回复仍须返回已接收入站的会话")
	}
	if result.AIReplied || result.Reply != "" || len(result.Cards) != 0 || result.TransferNotice != "" {
		t.Fatalf("关闭自动回复不得标记已答或返回可外发内容，实际已答 %v，正文长度 %d，卡片数 %d，公告长度 %d", result.AIReplied, len(result.Reply), len(result.Cards), len(result.TransferNotice))
	}
	if !result.Transferred || result.HandlerType != model.HandlerTypeHuman || strings.TrimSpace(result.TransferReason) == "" {
		t.Fatalf("关闭自动回复应转人工并说明原因，实际转接 %v，处理方 %v，原因 %q", result.Transferred, result.HandlerType, result.TransferReason)
	}
}

func TestSmartCSOrchestrator_DisabledAutoReplySuppressesCachedAnswer(t *testing.T) {
	fixture := cs03NewCacheFixture(t, cs03DetEmbedder{}, .9)
	ctx := context.Background()
	incoming := &IncomingContext{
		GroupCode: normalizeServiceGroupCode(model.PlatformDouyin), AccountID: cs03AccA, SenderID: "disabled-cache-customer",
		Content: cs03Question, MessageID: "disabled-cache-message",
	}
	agent := &AgentContext{AgentID: fixture.agentID, EnableRAG: true}
	session, err := fixture.orch.findOrCreateSession(ctx, incoming)
	if err != nil {
		t.Fatalf("准备缓存对照会话失败，错误 %v", err)
	}
	incoming.SessionID = session.SessionID
	namespace := fixture.orch.answerCacheNamespace(ctx, incoming, session, agent, KBAnswerVersionFor(&fixture.kb, incoming.OneID))
	if namespace == "" || fixture.orch.faqHasPriorAnswer(ctx, incoming, session) {
		t.Fatal("对照会话应具备缓存命中条件且无历史回复")
	}
	vector, err := (cs03DetEmbedder{}).EmbedOne(ctx, nil, incoming.Content)
	if err != nil {
		t.Fatalf("构造合成查询向量失败，错误 %v", err)
	}
	const answer = "电子发票可在订单详情页申请。"
	if err := fixture.orch.faqCache.Store(ctx, ragcache.StoreRequest{
		KBID: strconv.FormatUint(uint64(fixture.kb.ID), 10), PromptVersion: namespace,
		QueryVector: vector, Answer: answer, FromKnowledgeBase: true,
	}); err != nil {
		t.Fatalf("准备精确命中缓存失败，错误 %v", err)
	}
	control := fixture.sendForCustomer(t, "enabled-cache-message", "enabled-cache-customer")
	if control == nil || !control.AIReplied || control.Reply != answer || fixture.rag.calls != 0 {
		t.Fatal("开启时同账号新会话应直接返回已缓存的答案")
	}
	fixture.orch.enableAutoReply = false
	result, err := fixture.orch.HandleIncomingWithAgent(ctx, incoming, agent)
	if err != nil {
		t.Fatalf("关闭自动回复时入站处理失败，错误 %v", err)
	}
	requireSilentHandoff(t, result)
	stored, err := fixture.orch.sessionRepo.GetByIDString(ctx, session.SessionID)
	if err != nil || stored == nil || stored.HandlerType != model.HandlerTypeHuman || stored.AIReplyCount != 0 {
		t.Fatalf("缓存可用时仍须持久化人工接管且不增加已答次数，错误 %v", err)
	}
}

func TestSmartCSOrchestrator_DisabledAutoReplyStopsWebhookDelivery(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		question string
		runtime  bool
	}{
		{name: "普通生成", question: c01Question},
		{name: "主动转人工不外发公告", question: "请转人工客服"},
		{name: "编排器创建后关闭全局开关", question: c01Question, runtime: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			webhook, orchestrator, database := c01SetupAI(t, newC01RAGHit(), fakeIntentRecognizer{})
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), c01TenantA), c01Channel, c01AccountA1, "text")
			if scenario.runtime {
				previous := GlobalConfigParam()
				t.Cleanup(func() { SetGlobalForTest(previous) })
				SetGlobalForTest(&ConfigParamService{cache: map[string]paramEntry{
					"smart_cs.enable_auto_reply": {value: "false", expiresAt: time.Now().Add(time.Hour)},
				}})
				if !orchestrator.enableAutoReply || DefaultOrchestratorConfig().EnableAutoReply {
					t.Fatal("运行时关闭场景要求构造时开启且当前全局开关已关闭")
				}
			} else {
				orchestrator.enableAutoReply = false
			}
			hub := c01InboundHub("disabled-event", "disabled-conversation", "disabled-customer", c01AccountA1, scenario.question)
			hub.TenantID = c01TenantA
			releaseReplyClaimForTest(t, hub.MsgID)
			incoming := &IncomingContext{
				GroupCode: normalizeServiceGroupCode(model.PlatformDouyin), AccountID: hub.AccountID, SenderID: hub.SenderID,
				MessageID: hub.MsgID, ConversationID: hub.ConversationID, Content: hub.Content, NoFastpath: true,
			}
			agent := boundReplyAgentForTest(t, webhook, ctx, ChannelDouyin, hub.AccountID, false)
			result, err := orchestrator.HandleIncomingWithAgent(ctx, incoming, agent)
			if err != nil || result == nil {
				t.Fatalf("关闭自动回复时仍应成功处理入站，错误 %v", err)
			}
			webhook.deliverAIResult(ctx, webhookReplyRequest{
				channel: ChannelDouyin, accountID: hub.AccountID, hub: hub, incoming: incoming, agent: agent,
				payload: &ParsedPayload{EventID: hub.MsgID, Sender: hub.SenderID, Content: hub.Content, ChatID: hub.ConversationID, Extra: map[string]any{"account_namespace": AccountNamespaceChannel}},
			}, result, nil)
			if rows := c01OutboundRows(t, database.WithContext(ctx), hub.ConversationID); len(rows) != 0 {
				t.Errorf("关闭自动回复后不应写入渠道出站，实际 %d 条", len(rows))
			}
			requireSilentHandoff(t, result)
			messages, err := orchestrator.messageRepo.ListRecentDescBySessionID(ctx, result.SessionID, 10)
			if err != nil {
				t.Fatalf("读取会话消息失败，错误 %v", err)
			}
			inbound := 0
			for _, message := range messages {
				if message.SenderType == "ai" {
					t.Fatal("关闭自动回复不应在会话中保存 AI 回复")
				}
				if message.SenderType == "user" && message.Content == scenario.question {
					inbound++
				}
			}
			if inbound != 1 {
				t.Fatalf("应保留一条客户入站，实际 %d 条", inbound)
			}
		})
	}
}
