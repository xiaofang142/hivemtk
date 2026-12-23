package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

type leadJudgeSchema struct {
	IsLead      bool  `json:"is_lead"`
	IntentScore int64 `json:"intent_score"`
}

func openAIChatResponse(t *testing.T, content string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop"},
		},
		"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 5, "total_tokens": 10},
	})
	if err != nil {
		t.Fatalf("构造 mock 响应失败: %v", err)
	}
	return string(body)
}

type respond func(w http.ResponseWriter, call int32)

type structuredProbe struct {
	calls  atomic.Int32
	bodies []map[string]any
}

func newStructuredDispatcher(t *testing.T, fn respond) (*Dispatcher, *structuredProbe) {
	t.Helper()
	probe := &structuredProbe{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := probe.calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		probe.bodies = append(probe.bodies, parsed)
		w.Header().Set("Content-Type", "application/json")
		fn(w, n)
	}))
	t.Cleanup(srv.Close)

	d := newDispatcherBase(NewLLMService())
	p := &ProviderConfig{
		Name:                "jsontest",
		BaseURL:             srv.URL,
		APIType:             "openai",
		Model:               "test-model",
		Enabled:             true,
		APIKey:              "x",
		AllowPrivateBaseURL: true,
	}
	d.providers[p.Name] = p
	d.routes[ScenarioLowCost] = &ScenarioRoute{Scenario: ScenarioLowCost, Provider: p.Name, MaxLatency: 10000}
	return d, probe
}

func writeChat(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	if _, err := io.WriteString(w, openAIChatResponse(t, content)); err != nil {
		t.Fatalf("写 mock 响应失败: %v", err)
	}
}

func TestDispatchStructuredRetriesWhenProviderReturnsProse(t *testing.T) {
	d, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, n int32) {
		if n == 1 {
			writeChat(t, w, "您好！关于您的问题，以下是通用分析思路：\n1. 检查日志\n2. 性能分析")
			return
		}
		writeChat(t, w, `{"is_lead":true,"intent_score":82}`)
	})

	var out leadJudgeSchema
	res, err := d.DispatchStructured(context.Background(), DispatchRequest{
		Scenario:     ScenarioLowCost,
		SystemPrompt: "你是线索发掘助手，只输出 JSON。",
		Messages:     []ChatMessage{{Role: "user", Content: "你好，咨询产品价格与优惠活动"}},
	}, &out)
	if err != nil {
		t.Fatalf("重试后应成功，实际 err=%v", err)
	}
	if got := probe.calls.Load(); got != 2 {
		t.Fatalf("应打两次上游，实际 %d", got)
	}
	if !out.IsLead || out.IntentScore != 82 {
		t.Fatalf("schema 未回填: %+v", out)
	}
	if res.Content == "" || !strings.Contains(res.Content, "is_lead") {
		t.Fatalf("result.Content 应为抽出的 JSON: %q", res.Content)
	}

	if len(probe.bodies) != 2 {
		t.Fatalf("期望捕获 2 个请求体，实际 %d", len(probe.bodies))
	}
	for i, b := range probe.bodies {
		if b["response_format"] == nil {
			t.Fatalf("第 %d 次请求缺 response_format", i+1)
		}
	}
	first := probe.bodies[0]["messages"].([]any)
	second := probe.bodies[1]["messages"].([]any)
	if len(second) != len(first)+1 {
		t.Fatalf("重试应只在末尾追加一条约束消息: %d → %d", len(first), len(second))
	}
	last := second[len(second)-1].(map[string]any)
	if last["role"] != "user" || !strings.Contains(last["content"].(string), "只输出目标 JSON") {
		t.Fatalf("重试消息形状不对: %+v", last)
	}
	if len(first) < 2 || !reflect.DeepEqual(first, second[:len(first)]) {
		t.Fatalf("重试应保留首轮全部消息: %+v → %+v", first, second)
	}
	system := first[0].(map[string]any)
	user := first[1].(map[string]any)
	if system["role"] != "system" || system["content"] != "你是线索发掘助手，只输出 JSON。" {
		t.Fatalf("原系统提示被改写: %+v", first)
	}
	if user["role"] != "user" || user["content"] != "你好，咨询产品价格与优惠活动" {
		t.Fatalf("原消息被改写: %+v", first)
	}
}

func TestDispatchStructuredRetryFallsBackToPrompt(t *testing.T) {
	d, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, n int32) {
		if n == 1 {
			writeChat(t, w, "纯散文回复")
			return
		}
		writeChat(t, w, `{"is_lead":false,"intent_score":3}`)
	})

	var out leadJudgeSchema
	if _, err := d.DispatchStructured(context.Background(), DispatchRequest{
		Scenario: ScenarioLowCost,
		Prompt:   "判断这段对话是否是销售线索",
	}, &out); err != nil {
		t.Fatalf("Prompt-only 重试后应成功，实际 err=%v", err)
	}
	if got := probe.calls.Load(); got != 2 || out.IsLead {
		t.Fatalf("calls=%d out=%+v", got, out)
	}
	msgs := probe.bodies[1]["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("Prompt-only 重试应只有一条消息，实际 %d", len(msgs))
	}
	content := msgs[0].(map[string]any)["content"].(string)
	if !strings.Contains(content, "判断这段对话是否是销售线索") || !strings.Contains(content, "只输出目标 JSON") {
		t.Fatalf("重试消息应同时含原 Prompt 与硬约束: %q", content)
	}
}

func TestDispatchStructuredGivesUpAfterRetryAndClipsContent(t *testing.T) {
	long := "您好！" + strings.Repeat("详", 4000)
	d, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, long)
	})

	var out leadJudgeSchema
	trace := &ModelDispatchTrace{}
	_, err := d.DispatchStructured(tenant.WithTenantID(t.Context(), 7), DispatchRequest{
		Scenario: ScenarioLowCost,
		Model:    "test-model",
		Messages: []ChatMessage{{Role: "user", Content: "你好"}},
		Trace:    trace,
	}, &out)
	if err == nil {
		t.Fatal("两次都是散文时应判失败")
	}
	if got := probe.calls.Load(); got != 2 {
		t.Fatalf("应重试一次，实际 %d 次，err=%v trace=%+v", got, err, trace)
	}
	msg := err.Error()
	expected := ModelFailureEvidence{Category: "json_not_found", Source: "local_json_extractor", Stage: "structured_extract"}
	var classified *modelDispatchError
	if msg != "llm dispatch failed: json_not_found" || DispatchFailureEvidence(err) != expected || ModelDispatchFailure(err) != "invalid_response" || !errors.As(err, &classified) || !errors.Is(err, ErrLLMOutputInvalid) {
		t.Fatalf("结构化失败必须保留固定阶段及 sentinel，实际 %v %+v", err, DispatchFailureEvidence(err))
	}
	if strings.Contains(msg, "您好") || strings.Contains(msg, "详") || len(trace.Attempts) != 2 {
		t.Fatalf("错误不得包含原文且必须保存两次尝试，实际 err=%v attempts=%+v", err, trace.Attempts)
	}
	if len([]rune(msg)) > 240 {
		t.Fatalf("错误串过长: %d runes", len([]rune(msg)))
	}
	if len(trace.Selections) != 2 || len(probe.bodies) != 2 {
		t.Fatalf("两次真实调用必须分别关联选择和请求体，selections=%+v bodies=%d", trace.Selections, len(probe.bodies))
	}
	for index, attempt := range trace.Attempts {
		if attempt.Failure != "invalid_response" || attempt.FailureEvidence != expected {
			t.Fatalf("重试不得抹去每次本地提取失败，实际 %+v", attempt)
		}
		if attempt.Provider != "jsontest" || attempt.Model != "test-model" || attempt.Fallback || !attempt.FallbackPermitted || attempt.FallbackSource != "requested_model" || attempt.SelectionSequence != index+1 || trace.Selections[index].RequestedModel != "test-model" || probe.bodies[index]["model"] != "test-model" {
			t.Fatalf("重试必须保持明确请求的模型身份及选择关联，attempt=%+v selection=%+v", attempt, trace.Selections[index])
		}
	}
}

func TestDispatchStructuredTraceRejectsMissingTenantBeforeSelection(t *testing.T) {
	dispatcher, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `{"is_lead":true,"intent_score":82}`)
	})
	trace := &ModelDispatchTrace{}
	var output leadJudgeSchema
	result, err := dispatcher.DispatchStructured(context.Background(), DispatchRequest{
		Scenario: ScenarioLowCost, Model: "test-model", Prompt: "synthetic-private-prompt", Trace: trace,
	}, &output)
	if err == nil || result != nil {
		t.Fatalf("缺租户的 tracked 请求必须拒绝，result=%+v err=%v", result, err)
	}
	cause := errors.Unwrap(err)
	if cause == nil || cause.Error() != "llm dispatch requires tenant context" || !errors.Is(err, cause) || err.Error() != "llm dispatch failed: unknown" {
		t.Fatalf("缺租户必须保留真实 guard 原因链并脱敏，实际 %v", err)
	}
	if probe.calls.Load() != 0 || len(probe.bodies) != 0 || len(trace.Selections) != 0 || len(trace.Attempts) != 0 {
		t.Fatalf("缺租户必须在选路和调用前拒绝，calls=%d trace=%+v", probe.calls.Load(), trace)
	}
}

func TestDispatchStructuredTraceRejectsUnauthorizedFallbackBeforeCall(t *testing.T) {
	dispatcher, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `{"is_lead":true,"intent_score":82}`)
	})
	trace := &ModelDispatchTrace{AllowedFallbacks: []string{"other-permitted-model"}}
	var output leadJudgeSchema
	result, err := dispatcher.DispatchStructured(tenant.WithTenantID(t.Context(), 7), DispatchRequest{
		Scenario: ScenarioLowCost, Model: "unregistered-model", Prompt: "synthetic-private-prompt", Trace: trace,
	}, &output)
	if result != nil || !errors.Is(err, ErrModelUnavailable) || ModelDispatchFailure(err) != "call_failed" {
		t.Fatalf("有限允许列表不得放行其他模型，result=%+v err=%v", result, err)
	}
	if probe.calls.Load() != 0 || len(probe.bodies) != 0 || len(trace.Attempts) != 0 || len(trace.Selections) != 1 {
		t.Fatalf("未获准模型只能留选择证据且不得调用，calls=%d trace=%+v", probe.calls.Load(), trace)
	}
	selection := trace.Selections[0]
	if selection.RequestedModel != "unregistered-model" || selection.FallbackSource != "explicit_allowlist" || len(selection.AllowedModels) != 1 || selection.AllowedModels[0] != "other-permitted-model" || len(selection.Candidates) != 1 || selection.Candidates[0] != "jsontest" {
		t.Fatalf("拒绝证据必须冻结真实请求、候选和有限授权，实际 %+v", selection)
	}
}

func TestDispatchStructuredEnsuresLowercaseJSONWord(t *testing.T) {
	d, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `{"is_lead":true,"intent_score":70}`)
	})
	var out leadJudgeSchema
	_, err := d.DispatchStructured(context.Background(), DispatchRequest{
		Scenario:     ScenarioLowCost,
		SystemPrompt: "你是线索助手，只输出 JSON。",
		Messages:     []ChatMessage{{Role: "user", Content: "咨询报价"}},
	}, &out)
	if err != nil {
		t.Fatalf("结构化调用失败: %v", err)
	}
	if len(probe.bodies) == 0 {
		t.Fatal("未捕获请求体")
	}
	msgs, _ := probe.bodies[0]["messages"].([]any)
	found := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		content, _ := m["content"].(string)
		if strings.Contains(content, "json") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("JSON 模式请求的 messages 必须含小写 json，实际=%v", probe.bodies[0]["messages"])
	}
}

func TestDispatchEnsuresLowercaseJSONWordForDirectJSONMode(t *testing.T) {
	d, probe := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `{"ok":true}`)
	})
	_, err := d.Dispatch(context.Background(), DispatchRequest{
		Scenario:     ScenarioLowCost,
		JSONMode:     true,
		SystemPrompt: "只输出 JSON。",
		Messages:     []ChatMessage{{Role: "user", Content: "测试"}},
	})
	if err != nil {
		t.Fatalf("Dispatch 失败: %v", err)
	}
	msgs, _ := probe.bodies[0]["messages"].([]any)
	found := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		content, _ := m["content"].(string)
		if strings.Contains(content, "json") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("JSONMode 直连请求必须含小写 json，实际=%v", probe.bodies[0]["messages"])
	}
}

func TestDispatchStructuredPrefersObjectForStructSchema(t *testing.T) {
	d, _ := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `{"matched_keywords":["预约","报价"],"is_lead":true,"intent_score":72}`)
	})
	var out leadJudgeSchema
	if _, err := d.DispatchStructured(context.Background(), DispatchRequest{Scenario: ScenarioLowCost, Prompt: "判定", MaxTokens: 256}, &out); err != nil {
		t.Fatalf("对象 schema 必须抽对象，实际失败: %v", err)
	}
	if !out.IsLead || out.IntentScore != 72 {
		t.Fatalf("抽取结果不正确: %+v", out)
	}
}

func TestDispatchStructuredPrefersArrayForSliceSchema(t *testing.T) {
	d, _ := newStructuredDispatcher(t, func(w http.ResponseWriter, _ int32) {
		writeChat(t, w, `[{"keyword":"预约"},{"keyword":"报价"}]`)
	})
	var out []struct {
		Keyword string `json:"keyword"`
	}
	if _, err := d.DispatchStructured(context.Background(), DispatchRequest{Scenario: ScenarioLowCost, Prompt: "抽取", MaxTokens: 256}, &out); err != nil {
		t.Fatalf("数组 schema 必须抽数组，实际失败: %v", err)
	}
	if len(out) != 2 || out[0].Keyword != "预约" {
		t.Fatalf("抽取结果不正确: %+v", out)
	}
}
