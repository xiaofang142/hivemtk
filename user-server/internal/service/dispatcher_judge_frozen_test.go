package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/platform"
)

type frozenJudgeRequest struct {
	Header   http.Header
	Messages []llm.ChatMessage `json:"messages"`
}

type frozenJudgeCapture struct {
	mu       sync.Mutex
	requests []frozenJudgeRequest
}

func (c *frozenJudgeCapture) snapshot() []frozenJudgeRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]frozenJudgeRequest(nil), c.requests...)
}

func newFrozenJudgeDispatcher(t *testing.T, mutate func(*llm.ProviderConfig), finish string) (*llm.Dispatcher, *frozenJudgeCapture) {
	t.Helper()
	t.Setenv("LLM_PROXY_CONTEXT_V2_ENABLED", "true")
	capture := &frozenJudgeCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request frozenJudgeRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("解码本地代理请求失败: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		request.Header = r.Header.Clone()
		capture.mu.Lock()
		capture.requests = append(capture.requests, request)
		capture.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"is_lead":false,"intent_score":10,"reason":"完整判定","confidence":0.9}`}, "finish_reason": finish}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
	}))
	t.Cleanup(server.Close)
	client := platform.SetLLMProxyClientForTest(server.URL, "MK-029-TEST", server.Client())
	llm.SetPlatformProxyCallerForTest(func() *platform.LLMProxyClient { return client })
	t.Cleanup(func() { llm.SetPlatformProxyCallerForTest(nil) })
	SetLeadReactHook(LeadReactResolver{}, nil)
	t.Cleanup(func() { SetLeadReactHook(LeadReactResolver{}, nil) })
	provider := llm.ProviderConfig{Name: "frozen-judge-proxy", Source: "platform", Model: "frozen-judge-test",
		Enabled: true, QualityScore: 1, ContextWindow: 100000, MaxInputTokens: 90000, MaxOutputTokens: 4096}
	if mutate != nil {
		mutate(&provider)
	}
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLowCost, Provider: provider.Name})
	return dispatcher, capture
}

func TestFrozenDispatcherJudge_ChunkMergeRetryIdentityAndCompleteEvidence(t *testing.T) {
	dispatcher, capture := newFrozenJudgeDispatcher(t, nil, "stop")
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 25)
	svc.judge = &leadReactDispatcherJudge{dispatcher: dispatcher}
	budget := LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 3, MaxChunks: 32}
	for retry := 0; retry < 2; retry++ {
		if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current, budget); err != nil {
			t.Fatalf("完整冻结分块及汇总判定失败: %v", err)
		}
	}
	requests := capture.snapshot()
	if len(requests) < 6 || len(requests)%2 != 0 {
		t.Fatalf("应实际发送两轮相同分块及汇总，实际请求=%d", len(requests))
	}
	sum := sha256.Sum256([]byte("hivemtk:platform-llm-session:v1\x00" + jctx.Scope.BusLLMSessionID))
	wantSession := hex.EncodeToString(sum[:])
	keys := map[string]bool{}
	sources := map[string]bool{}
	mergeCount := 0
	for i, request := range requests[:len(requests)/2] {
		if got := request.Header.Get("X-Llm-Execution-Scenario"); got != "lead_judge" {
			t.Fatalf("rich Judge 必须保持 lead_judge 场景，实际=%q", got)
		}
		if got := request.Header.Get("X-Llm-Session-Key"); got != wantSession {
			t.Fatalf("全部分块及汇总必须携带同一个已校验 canonical session，实际=%q", got)
		}
		key := request.Header.Get("X-Llm-Idempotency-Key")
		if key == "" || keys[key] {
			t.Fatalf("独立分块及汇总的幂等键必须非空且不碰撞，请求=%d", i)
		}
		keys[key] = true
		if retry := requests[i+len(requests)/2]; retry.Header.Get("X-Llm-Idempotency-Key") != key || retry.Header.Get("X-Llm-Session-Key") != wantSession {
			t.Fatalf("重试必须保持原始请求身份，请求=%d", i)
		}
		if len(request.Messages) < 2 || request.Messages[0].Role != "system" {
			t.Fatalf("请求必须含完整系统提示及消息，请求=%d", i)
		}
		if strings.Contains(request.Messages[0].Content, "derived_analysis") {
			mergeCount++
		}
		for _, message := range request.Messages[1:] {
			if message.Role == "system" {
				continue
			}
			var payload leadAnalysisMessagePayload
			if err := json.Unmarshal([]byte(message.Content), &payload); err != nil {
				t.Fatalf("消息原文载荷损坏: %v", err)
			}
			if !strings.HasPrefix(payload.MessageID, "hub:") || payload.SenderID == "" || payload.SourceMessageID == "" {
				t.Fatalf("真实发送的消息必须保留证据 ID、原消息 ID 与发送者，请求=%d", i)
			}
			sources[payload.MessageID] = true
		}
	}
	if len(sources) != 25 || mergeCount == 0 {
		t.Fatalf("请求必须完整覆盖25条消息并执行汇总，覆盖=%d 汇总=%d", len(sources), mergeCount)
	}
	t.Logf("真实代理请求=%d，单轮独立身份=%d，源消息覆盖=%d", len(requests), len(keys), len(sources))
}

func TestFrozenDispatcherJudge_FixedInputBudgetFailsBeforeSending(t *testing.T) {
	for _, field := range []string{"max_input", "protocol_input", "reasoning_reserve", "react_evidence"} {
		t.Run(field, func(t *testing.T) {
			dispatcher, capture := newFrozenJudgeDispatcher(t, func(provider *llm.ProviderConfig) {
				switch field {
				case "max_input", "react_evidence":
					provider.MaxInputTokens = 256
				case "protocol_input":
					provider.ProtocolInputLimit = 256
				case "reasoning_reserve":
					provider.ContextWindow = 1900
					provider.ReasoningReserveTokens = 200
				}
			}, "stop")
			_, _, ctx, jctx, _ := leadAnalysisBudgetFixture(t, 4)
			if field == "react_evidence" {
				leadReactHookMu.Lock()
				leadReactHook = func(context.Context, *LeadJudgeContext) ([]string, bool) {
					return []string{strings.Repeat("历史证据", 2000)}, false
				}
				leadReactHookMu.Unlock()
			}
			judgement, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(ctx, jctx)
			if err == nil || judgement != nil || !strings.Contains(err.Error(), "budget") {
				t.Fatalf("固定提示及证据超出输入预算必须明确失败，判定=%+v 错误=%v", judgement, err)
			}
			if count := len(capture.snapshot()); count != 0 {
				t.Fatalf("预算失败不得发送或裁剪输入，已发送=%d", count)
			}
		})
	}
}

func TestFrozenDispatcherJudge_TruncatedOutputCannotBecomeJudgement(t *testing.T) {
	dispatcher, _ := newFrozenJudgeDispatcher(t, nil, "length")
	_, _, ctx, jctx, _ := leadAnalysisBudgetFixture(t, 4)
	judgement, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(ctx, jctx)
	if err == nil || judgement != nil {
		t.Fatalf("finish_reason=length 不得产出可消费判定，判定=%+v 错误=%v", judgement, err)
	}
}

func TestFrozenDispatcherJudge_ReActIsolationFailureStopsBeforeJudge(t *testing.T) {
	dispatcher, capture := newFrozenJudgeDispatcher(t, nil, "stop")
	ctx, task, jctx := frozenResolverFixture(t, true)
	SetLeadReactHook(LeadReactResolver{
		HistoricalLeads: func(context.Context, LeadReactTask, string) (string, error) {
			return "", errLeadReactToolUnavailable
		},
	}, func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		return &llm.DispatchResult{Content: "Action: query_historical_leads\nAction Input: {\"query\":\"采购\"}"}, nil
	})
	judgement, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(withLeadReactTask(ctx, task), jctx)
	if err == nil || judgement != nil {
		t.Fatalf("冻结 ReAct 隔离失败不得产出判定，判定=%+v 错误=%v", judgement, err)
	}
	if len(capture.snapshot()) != 0 {
		t.Fatalf("冻结 ReAct 失败后不得继续请求判定模型，实际请求=%d", len(capture.snapshot()))
	}
}
