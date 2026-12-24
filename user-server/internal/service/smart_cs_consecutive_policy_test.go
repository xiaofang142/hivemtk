package service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	ragcache "hivemtk-user/internal/aiagent/rag/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSmartCSOrchestrator_ConsecutiveLimitUsesFinalAgent(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		globalLimit  int
		channelLimit int
		mountSeat    bool
		seatLimit    int
		wantLimit    int
		wantSource   string
	}{
		{name: "渠道智能体收紧全局上限", globalLimit: 10, channelLimit: 5, wantLimit: 5, wantSource: "agent"},
		{name: "渠道智能体放宽全局上限", globalLimit: 3, channelLimit: 5, wantLimit: 5, wantSource: "agent"},
		{name: "渠道智能体零值沿用自定义全局上限", globalLimit: 3, channelLimit: 0, wantLimit: 3, wantSource: "global"},
		{name: "座席主智能体覆盖渠道和全局上限", globalLimit: 10, channelLimit: 5, mountSeat: true, seatLimit: 2, wantLimit: 2, wantSource: "agent"},
		{name: "座席主智能体零值沿用全局上限", globalLimit: 3, channelLimit: 2, mountSeat: true, seatLimit: 0, wantLimit: 3, wantSource: "global"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{}, &model.AISuggestion{},
				&model.AgentStatus{}, &model.AIAgent{}, &model.CustomerServiceAgent{}, &model.Customer{}, &model.FAQEntry{})
			ctx := tenant.ContextWithDefault(context.Background())
			setConsecutiveGlobalLimit(t, ctx, scenario.globalLimit)
			searcher := newFakeRAG()
			engine := NewSalesEngine(newFakeLLMDispatcher(t), fakeIntentRecognizer{}, fakeMemory{}, fakeSOP{}, searcher, fakeScript{}, fakeCustomerLookup{})
			orchestrator := NewSmartCSOrchestrator(engine, &OrchestratorConfig{
				EnableAutoReply: true, ConfidenceThreshold: .7, MaxAIConsecutive: scenario.globalLimit,
			}, nil)
			orchestrator.assignmentSvc = nil
			agents := NewAIAgentService()
			channelAgent := makeAgent("consecutive_channel", "渠道客服", "customer_service")
			channelAgent.MaxAIConsecutive = scenario.channelLimit
			if err := agents.Create(ctx, channelAgent); err != nil {
				t.Fatalf("创建渠道智能体失败，错误 %v", err)
			}
			channelContext, err := agents.LoadContext(ctx, channelAgent.ID)
			if err != nil || channelContext == nil || channelContext.MaxAIConsecutive != scenario.channelLimit {
				t.Fatalf("渠道智能体应加载上限 %d，实际上下文 %+v，错误 %v", scenario.channelLimit, channelContext, err)
			}
			var seatUserID uint
			wantAgentID := channelAgent.ID
			wantSearches := 1
			if scenario.mountSeat {
				seat := &model.AgentStatus{ID: 61, AgentID: 712, AgentName: "客服座席", Status: "offline"}
				if err := orchestrator.agentRepo.Create(ctx, seat); err != nil {
					t.Fatalf("创建座席失败，错误 %v", err)
				}
				seatUserID = seat.AgentID
				seatAgent := makeAgent("consecutive_seat", "座席客服", "customer_service")
				seatAgent.MaxAIConsecutive = scenario.seatLimit
				if err := agents.Create(ctx, seatAgent); err != nil {
					t.Fatalf("创建座席智能体失败，错误 %v", err)
				}
				mounts := NewCustomerServiceAgentServiceViaPort(agents)
				if err := mounts.Create(ctx, &model.CustomerServiceAgent{
					AgentStatusID: seat.ID, AIAgentID: seatAgent.ID, IsPrimary: boolPtr(true), Enabled: boolPtr(true),
				}); err != nil {
					t.Fatalf("挂载座席主智能体失败，错误 %v", err)
				}
				orchestrator.SetCustomerServiceAgentService(ctx, mounts)
				wantAgentID = seatAgent.ID
				cs03SeedFAQ(t, database, ctx, seatAgent.ID, cs03Question, cs03FAQAnswerA, .9, true)
				engine.SetFAQService(NewFAQService())
				wantSearches = 0
			}
			incoming := seedConsecutiveReplySession(t, ctx, orchestrator, "generated", seatUserID, scenario.wantLimit-1)
			followup := *incoming
			followup.Content = "发票抬头怎么修改"
			followup.MessageID = "generated-followup"
			result := requireLastConsecutiveReply(t, ctx, orchestrator, incoming, channelContext, scenario.wantLimit, "")
			requireConsecutivePolicyRecord(t, result, wantAgentID, scenario.wantSource, scenario.wantLimit, scenario.wantLimit-1, scenario.wantLimit, false, false)
			if scenario.mountSeat && (result.Reply != cs03FAQAnswerA || result.SalesResponse == nil || !result.SalesResponse.DefiniteAnswer) {
				t.Errorf("最后一次回复应命中座席主智能体专属 FAQ，实际回复 %q", result.Reply)
			}
			cachedContext, err := agents.LoadContext(ctx, channelAgent.ID)
			if err != nil || cachedContext == nil || cachedContext.MaxAIConsecutive != scenario.channelLimit {
				t.Fatalf("再次加载渠道智能体应保留配置上限 %d，实际上下文 %+v，错误 %v", scenario.channelLimit, cachedContext, err)
			}
			handoff := requireConsecutiveLimitHandoff(t, ctx, orchestrator, &followup, cachedContext, scenario.wantLimit)
			requireConsecutivePolicyRecord(t, handoff, wantAgentID, scenario.wantSource, scenario.wantLimit, scenario.wantLimit, 0, false, false)
			if searcher.calls != wantSearches {
				t.Fatalf("预期检索 %d 次，实际检索 %d 次", wantSearches, searcher.calls)
			}
		})
	}
}

func TestSmartCSOrchestrator_ConsecutiveLimitAppliesToFAQCache(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		agentLimit int
		wantLimit  int
		wantSource string
	}{
		{name: "缓存不能越过智能体上限", agentLimit: 5, wantLimit: 5, wantSource: "agent"},
		{name: "缓存记账允许超过全局十次", agentLimit: 11, wantLimit: 11, wantSource: "agent"},
		{name: "智能体零值沿用全局十次", agentLimit: 0, wantLimit: 10, wantSource: "global"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := cs03NewCacheFixture(t, cs03DetEmbedder{}, .9)
			orchestrator := fixture.orch
			orchestrator.assignmentSvc = nil
			ctx := tenant.ContextWithDefault(context.Background())
			setConsecutiveGlobalLimit(t, ctx, 10)
			agent := &AgentContext{AgentID: fixture.agentID, EnableRAG: true, MaxAIConsecutive: scenario.agentLimit}
			eligible := seedConsecutiveReplySession(t, ctx, orchestrator, "cache-last", 0, scenario.wantLimit-1)
			exhausted := seedConsecutiveReplySession(t, ctx, orchestrator, "cache-full", 0, scenario.wantLimit)
			session, err := orchestrator.sessionRepo.GetByIDString(ctx, exhausted.SessionID)
			if err != nil || session == nil || orchestrator.faqHasPriorAnswer(ctx, exhausted, session) {
				t.Fatalf("已达上限的对照会话应可走缓存且无历史答案，错误 %v", err)
			}
			namespace := orchestrator.answerCacheNamespace(ctx, exhausted, session, agent, KBAnswerVersionFor(&fixture.kb, exhausted.OneID))
			if namespace == "" {
				t.Fatal("应取得已达上限会话的有效缓存范围")
			}
			vector, err := (cs03DetEmbedder{}).EmbedOne(ctx, nil, exhausted.Content)
			if err != nil {
				t.Fatalf("构造缓存查询向量失败，错误 %v", err)
			}
			const answer = "电子发票可在订单详情页申请。"
			if err := orchestrator.faqCache.Store(ctx, ragcache.StoreRequest{
				KBID: strconv.FormatUint(uint64(fixture.kb.ID), 10), PromptVersion: namespace,
				QueryVector: vector, Answer: answer, FromKnowledgeBase: true,
			}); err != nil {
				t.Fatalf("写入 FAQ 缓存失败，错误 %v", err)
			}
			result := requireLastConsecutiveReply(t, ctx, orchestrator, eligible, agent, scenario.wantLimit, answer)
			requireConsecutivePolicyRecord(t, result, agent.AgentID, scenario.wantSource, scenario.wantLimit, scenario.wantLimit-1, scenario.wantLimit, true, true)
			handoff := requireConsecutiveLimitHandoff(t, ctx, orchestrator, exhausted, agent, scenario.wantLimit)
			requireConsecutivePolicyRecord(t, handoff, agent.AgentID, scenario.wantSource, scenario.wantLimit, scenario.wantLimit, 0, false, false)
			if fixture.rag.calls != 0 {
				t.Fatalf("缓存命中和超限转人工均应跳过生成，实际检索 %d 次", fixture.rag.calls)
			}
			if scenario.agentLimit == 5 {
				competing := seedConsecutiveReplySession(t, ctx, orchestrator, "cache-competing", 0, scenario.wantLimit-1)
				orchestrator.SetFAQAnswerCache(orchestrator.faqCache, &consecutiveLimitEmbedder{consumeLastReply: func() {
					if err := orchestrator.sessionRepo.IncrementAIReplyCount(ctx, sessionIDForConsecutiveReply(t, ctx, orchestrator, competing)); err != nil {
						t.Fatalf("模拟并发回复失败，错误 %v", err)
					}
				}})
				blocked := requireConsecutiveLimitHandoff(t, ctx, orchestrator, competing, agent, scenario.wantLimit)
				requireConsecutivePolicyRecord(t, blocked, agent.AgentID, scenario.wantSource, scenario.wantLimit, scenario.wantLimit, 0, true, false)
				if fixture.rag.calls != 0 {
					t.Fatalf("缓存查询期间额度耗尽应直接转人工，实际检索 %d 次", fixture.rag.calls)
				}
			}
		})
	}
}

type consecutiveLimitEmbedder struct {
	cs03DetEmbedder
	consumeLastReply func()
}

func (embedder *consecutiveLimitEmbedder) EmbedOne(ctx context.Context, config *llm.EmbeddingConfig, text string) ([]float32, error) {
	embedder.consumeLastReply()
	return embedder.cs03DetEmbedder.EmbedOne(ctx, config, text)
}

func sessionIDForConsecutiveReply(t *testing.T, ctx context.Context, orchestrator *SmartCSOrchestrator, incoming *IncomingContext) uint {
	t.Helper()
	session, err := orchestrator.sessionRepo.GetByIDString(ctx, incoming.SessionID)
	if err != nil || session == nil {
		t.Fatalf("读取并发回复会话失败，错误 %v", err)
	}
	return session.ID
}

func TestSmartCSOrchestrator_ConsecutiveLimitReadsCurrentGlobalWithoutAgent(t *testing.T) {
	testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{})
	ctx := tenant.ContextWithDefault(context.Background())
	orchestrator := NewSmartCSOrchestrator(nil, &OrchestratorConfig{EnableAutoReply: true, MaxAIConsecutive: 10}, nil)
	orchestrator.assignmentSvc = nil
	setConsecutiveGlobalLimit(t, ctx, 4)
	incoming := seedConsecutiveReplySession(t, ctx, orchestrator, "global-limit", 0, 4)
	handoff := requireConsecutiveLimitHandoff(t, ctx, orchestrator, incoming, nil, 4)
	requireConsecutivePolicyRecord(t, handoff, 0, "global", 4, 4, 0, false, false)
}

func setConsecutiveGlobalLimit(t *testing.T, ctx context.Context, limit int) {
	t.Helper()
	previous := GlobalConfigParam()
	t.Cleanup(func() { SetGlobalForTest(previous) })
	tenantID, _ := tenantParamScope(ctx)
	globalLimitKey := tenantCachePrefix(tenantID) + "smart_cs.max_ai_consecutive"
	SetGlobalForTest(&ConfigParamService{cache: map[string]paramEntry{
		globalLimitKey: {value: strconv.Itoa(limit), expiresAt: time.Now().Add(time.Hour)},
	}})
}

func requireConsecutivePolicyRecord(t *testing.T, result *HandleResult, agentID uint, source string, limit, before, after int, cacheHit, cacheReplyUsed bool) {
	t.Helper()
	output := make(map[string]any)
	result.AppendConsecutiveReplyPolicy(output)
	if output["effective_agent_id"] != agentID || output["max_ai_consecutive_source"] != source || output["max_ai_consecutive"] != limit ||
		output["ai_reply_count_before"] != before || output["ai_reply_count_after"] != after || output["ai_reply_count_updated"] != true ||
		output["cache_hit"] != cacheHit || output["cache_reply_used"] != cacheReplyUsed {
		t.Fatalf("应记录智能体 %d、上限来源 %s、上限 %d、计数 %d→%d、缓存命中 %t、缓存答案使用 %t，实际记录 %+v", agentID, source, limit, before, after, cacheHit, cacheReplyUsed, output)
	}
}

func seedConsecutiveReplySession(t *testing.T, ctx context.Context, orchestrator *SmartCSOrchestrator, customerID string, seatUserID uint, count int) *IncomingContext {
	t.Helper()
	session := &model.CustomerSession{
		TenantID: tenant.WriteTenantID(ctx), SessionID: "consecutive-" + customerID, GroupCode: model.PlatformDouyin,
		AccountID: cs03AccA, UserID: customerID, AgentID: seatUserID, HandlerType: model.HandlerTypeAI,
		Status: model.SessionStatusAIHandling, AIReplyCount: count,
	}
	if err := orchestrator.sessionRepo.Create(ctx, session); err != nil {
		t.Fatalf("创建连续回复计数为 %d 的会话失败，错误 %v", count, err)
	}
	return &IncomingContext{
		GroupCode: session.GroupCode, AccountID: session.AccountID, SenderID: customerID,
		SessionID: session.SessionID, MessageID: customerID + "-question", Content: cs03Question,
	}
}

func requireLastConsecutiveReply(t *testing.T, ctx context.Context, orchestrator *SmartCSOrchestrator, incoming *IncomingContext, agent *AgentContext, limit int, cachedAnswer string) *HandleResult {
	t.Helper()
	result, err := orchestrator.HandleIncomingWithAgent(ctx, incoming, agent)
	if err != nil || result == nil || !result.AIReplied || result.Reply == "" || result.Transferred || result.HandlerType != model.HandlerTypeAI {
		t.Fatalf("第 %d 次仍应由 AI 回复，实际结果 %+v，错误 %v", limit, result, err)
	}
	stored, err := orchestrator.sessionRepo.GetByIDString(ctx, incoming.SessionID)
	if err != nil || stored == nil || stored.AIReplyCount != limit || stored.HandlerType != model.HandlerTypeAI {
		t.Fatalf("回复后会话计数应恰为 %d，实际会话 %+v，错误 %v", limit, stored, err)
	}
	messages, err := orchestrator.messageRepo.ListRecentDescBySessionID(ctx, incoming.SessionID, 10)
	if err != nil || len(messages) != 2 || messages[0].SenderType != "ai" || messages[0].Content != result.Reply || messages[1].SenderType != "user" {
		t.Fatalf("应持久化一条入站和一条对应的 AI 答案，实际消息 %+v，错误 %v", messages, err)
	}
	if cachedAnswer != "" && (result.Reply != cachedAnswer || messages[0].AISource != "ragcache") {
		t.Fatalf("应命中并记账 FAQ 缓存，实际来源 %q，回复 %q", messages[0].AISource, result.Reply)
	}
	return result
}

func requireConsecutiveLimitHandoff(t *testing.T, ctx context.Context, orchestrator *SmartCSOrchestrator, incoming *IncomingContext, agent *AgentContext, limit int) *HandleResult {
	t.Helper()
	result, err := orchestrator.HandleIncomingWithAgent(ctx, incoming, agent)
	if err != nil || result == nil || !result.Transferred || result.HandlerType != model.HandlerTypeHuman || result.AIReplied || result.Reply != "" {
		t.Fatalf("已连续回复 %d 次后应转人工且无 AI 答案，实际结果 %+v，错误 %v", limit, result, err)
	}
	if !strings.Contains(result.TransferReason, "上限") || !strings.Contains(result.TransferReason, strconv.Itoa(limit)+" 次") {
		t.Fatalf("转人工原因应说明有效上限为 %d 次，实际 %q", limit, result.TransferReason)
	}
	stored, err := orchestrator.sessionRepo.GetByIDString(ctx, incoming.SessionID)
	if err != nil || stored == nil || stored.HandlerType != model.HandlerTypeHuman || stored.AIReplyCount != 0 || stored.HandoffReason != result.TransferReason {
		t.Fatalf("转人工后应清零计数并保存同一上限原因，实际会话 %+v，错误 %v", stored, err)
	}
	messages, err := orchestrator.messageRepo.ListRecentDescBySessionID(ctx, incoming.SessionID, 10)
	if err != nil {
		t.Fatalf("读取超限轮次的会话消息失败，错误 %v", err)
	}
	for _, message := range messages {
		if message.SenderType == "ai" {
			t.Fatalf("超限后不应继续写入 AI 回复，实际消息 %d", message.ID)
		}
		if message.SenderType == "user" && message.Content == incoming.Content {
			return result
		}
	}
	t.Fatal("超限转人工仍应保留本轮客户入站消息")
	return nil
}
