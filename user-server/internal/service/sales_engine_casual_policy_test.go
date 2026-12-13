package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

type casualPolicyRAG struct {
	globalCalls  int
	productCalls int
}

func (searcher *casualPolicyRAG) Search(context.Context, string, int) ([]RAGChunk, error) {
	searcher.globalCalls++
	return []RAGChunk{{Content: "无关产品资料", Score: .95}}, nil
}

func (searcher *casualPolicyRAG) SearchProducts(context.Context, []string, string, int) ([]RAGChunk, error) {
	searcher.productCalls++
	return []RAGChunk{{Content: "绑定产品资料", Score: .95}}, nil
}

func TestSalesCasualPolicy_RecallSkipsOnlyPureConversation(t *testing.T) {
	cases := []struct {
		name      string
		message   string
		intent    *dto.RecognizeResult
		wantCalls int
	}{
		{name: "线上周末闲聊原句", message: "Cheers！今天群里好热闹，大家周末去哪里玩？", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95}},
		{name: "问候", message: "大家早上好！", intent: &dto.RecognizeResult{IntentType: IntentGreeting, Confidence: .95}},
		{name: "日常计划含单字要", message: "大家周末要去哪里玩？", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95}},
		{name: "仅时间实体", message: "周末快乐！", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95, Entities: map[string]any{"time": "周末", "product": ""}}},
		{name: "混合部署问题", message: "周末想部署HiveMtk，需要什么配置？", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95}, wantCalls: 1},
		{name: "部署线索不依赖品牌", message: "周末想部署NebulaDesk", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95}, wantCalls: 1},
		{name: "问候后咨询价格", message: "你好，请问怎么收费？", intent: &dto.RecognizeResult{IntentType: IntentGreeting, Confidence: .95}, wantCalls: 1},
		{name: "业务子类", message: "周末好，还是刚才那个", intent: &dto.RecognizeResult{IntentType: IntentSocial, IntentSubtype: IntentMinorAskProductSpec, Confidence: .95}, wantCalls: 1},
		{name: "产品实体", message: "周末再聊它吧", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95, Entities: map[string]any{"product": "合成产品"}}, wantCalls: 1},
		{name: "价格实体", message: "谢谢，就这个数", intent: &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95, Entities: map[string]any{"price": 99}}, wantCalls: 1},
		{name: "业务意图不强改", message: "周末好", intent: &dto.RecognizeResult{IntentType: IntentAskProduct, Confidence: .95}, wantCalls: 1},
		{name: "未知意图保留检索", message: "周末好", intent: &dto.RecognizeResult{IntentType: IntentUnknown}, wantCalls: 1},
		{name: "缺失意图保留检索", message: "这是什么？", wantCalls: 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			for _, scoped := range []bool{false, true} {
				searcher := &casualPolicyRAG{}
				engine := &SalesEngine{ragSearcher: searcher}
				request := &SalesRequest{UserMessage: testCase.message, Config: &SalesEngineConfig{EnableRAG: true, RAGTopK: 3}}
				if scoped {
					request.AgentContext = &AgentContext{RagProductIDs: []string{"synthetic-product"}}
				}
				chunks, err := engine.recallRAG(context.Background(), request, testCase.intent)
				if err != nil {
					t.Fatalf("意图策略不应造成检索错误：%v", err)
				}
				if calls := searcher.globalCalls + searcher.productCalls; calls != testCase.wantCalls {
					t.Fatalf("纯闲聊应跳过无关产品检索，混合业务问题保留检索：scoped=%t，期望调用%d次，实际%d次", scoped, testCase.wantCalls, calls)
				}
				if len(chunks) != testCase.wantCalls {
					t.Fatalf("检索片段应与本轮业务需求一致：scoped=%t，期望%d条，实际%d条", scoped, testCase.wantCalls, len(chunks))
				}
				if scoped && testCase.wantCalls > 0 && searcher.productCalls != 1 {
					t.Fatal("混合业务问题必须保留绑定产品检索")
				}
			}
		})
	}
}

type casualPolicyTools struct {
	calls int
}

func (*casualPolicyTools) ListTools(context.Context) []AgentToolDef {
	return []AgentToolDef{
		{Name: "rag.search", Description: "检索产品知识"},
		{Name: "card.show", Description: "展示产品行动卡片"},
	}
}

func (executor *casualPolicyTools) DispatchToolCalls(context.Context, []AgentToolCall, AgentToolContext) []AgentToolResult {
	executor.calls++
	return nil
}

type casualPolicyLLMRequest struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Tools []json.RawMessage `json:"tools"`
}

func TestSalesCasualPolicy_GenerationConstrainsPlainAndToolEnabledRequests(t *testing.T) {
	for _, toolsEnabled := range []bool{false, true} {
		name := "普通生成"
		if toolsEnabled {
			name = "已装配工具的生成"
		}
		t.Run(name, func(t *testing.T) {
			for _, pureConversation := range []bool{true, false} {
				captured := make(chan casualPolicyLLMRequest, 1)
				dispatcher := casualPolicyDispatcher(t, captured)
				executor := &casualPolicyTools{}
				engine := &SalesEngine{dispatcher: dispatcher}
				if toolsEnabled {
					engine.toolExecutor = executor
				}
				message := "Cheers！今天群里好热闹，大家周末去哪里玩？"
				if !pureConversation {
					message = "周末想部署HiveMtk，需要什么配置？"
				}
				persona := "你是合成产品助手。每次回答后引导部署或留资。"
				request := &SalesRequest{UserMessage: message, Config: &SalesEngineConfig{Persona: persona, MaxTokens: 128}}
				intent := &dto.RecognizeResult{IntentType: IntentSocial, Confidence: .95}
				chunks := []RAGChunk{{Content: "PRODUCT_FACT_MARKER 部署手册和端口", Score: .95}}
				_, _, cards, err := engine.generateCandidate(context.Background(), request, intent, nil, &model.SOPAgent{Name: "PRODUCT_SOP_MARKER"}, "active", chunks, &ScriptTemplate{Content: "PRODUCT_SCRIPT_MARKER"}, nil)
				if err != nil {
					t.Fatalf("生成失败：%v", err)
				}
				var received casualPolicyLLMRequest
				select {
				case received = <-captured:
				default:
					t.Fatal("必须实际调用本地模型替身，不能由降级或缓存制造假绿")
				}
				var allMessages, systemMessages strings.Builder
				for _, chatMessage := range received.Messages {
					allMessages.WriteString(chatMessage.Content)
					if chatMessage.Role == "system" {
						systemMessages.WriteString(chatMessage.Content)
					}
				}
				if !strings.Contains(allMessages.String(), message) {
					t.Fatal("闲聊策略不能丢掉当前消息")
				}
				if pureConversation {
					for _, unwanted := range []string{"PRODUCT_FACT_MARKER", "PRODUCT_SOP_MARKER", "PRODUCT_SCRIPT_MARKER"} {
						if strings.Contains(allMessages.String(), unwanted) {
							t.Errorf("纯闲聊不应注入无关销售素材：%s", unwanted)
						}
					}
					for _, boundary := range []string{"纯闲聊", "不要主动推荐产品", "部署", "留资"} {
						if !strings.Contains(systemMessages.String(), boundary) {
							t.Errorf("系统消息缺少本轮闲聊边界：%s", boundary)
						}
					}
					if len(received.Tools) != 0 || executor.calls != 0 || len(cards) != 0 {
						t.Fatal("纯闲聊不能触发产品检索或产品行动工具")
					}
				} else {
					if !strings.Contains(allMessages.String(), "PRODUCT_FACT_MARKER") {
						t.Fatal("混合业务问题必须保留产品事实")
					}
					if strings.Contains(systemMessages.String(), "纯闲聊") {
						t.Fatal("混合业务问题不能套用纯闲聊限制")
					}
					if toolsEnabled && len(received.Tools) == 0 {
						t.Fatal("混合业务问题必须保留工具路径")
					}
				}
				if request.Config.Persona != persona {
					t.Fatal("本轮闲聊策略不能修改共享人设配置")
				}
			}
		})
	}
}

func casualPolicyDispatcher(t *testing.T, captured chan<- casualPolicyLLMRequest) *llm.Dispatcher {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var received casualPolicyLLMRequest
		if err := json.NewDecoder(request.Body).Decode(&received); err != nil {
			t.Errorf("读取模型请求失败：%v", err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		captured <- received
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"role": "assistant", "content": "周末愉快！"},
				"finish_reason": "stop",
			}},
		})
	}))
	t.Cleanup(server.Close)
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	dispatcher.AddProvider(llm.ProviderConfig{
		Name: "casual-policy-test", APIKey: "test", BaseURL: server.URL,
		APIType: "openai", Model: "synthetic-chat", Enabled: true, AllowPrivateBaseURL: true,
	})
	for _, scenario := range []llm.DispatchScenario{llm.ScenarioFriendlyChat, llm.ScenarioSOPReply} {
		dispatcher.SetRoute(llm.ScenarioRoute{Scenario: scenario, Provider: "casual-policy-test"})
	}
	return dispatcher
}
