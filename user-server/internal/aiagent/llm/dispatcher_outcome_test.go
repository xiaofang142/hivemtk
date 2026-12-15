package llm

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestDispatcherTrackedModelSelection(t *testing.T) {
	previousMode, previousOverride, previousFailover := tenant.CurrentMode(), llmOverrideProvider, globalFailover
	tenant.SetMode(tenant.ModeOn)
	SetLLMOverrideProvider(nil)
	globalFailover = nil
	t.Cleanup(func() {
		tenant.SetMode(previousMode)
		SetLLMOverrideProvider(previousOverride)
		globalFailover = previousFailover
	})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		switch req.URL.Path {
		case "/first/v1/chat/completions":
			http.Error(w, "timeout", http.StatusRequestTimeout)
		case "/limited/v1/chat/completions":
			http.Error(w, "limit", http.StatusTooManyRequests)
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	t.Cleanup(server.Close)
	dispatcher := newDispatcherBase(NewLLMService())
	dispatcher.testMode.Store(true)
	for _, candidate := range []struct{ name, model string }{{"first", "target"}, {"second", "target"}, {"backup", "other"}, {"limited", "rate"}} {
		dispatcher.AddProvider(ProviderConfig{Name: candidate.name, Model: candidate.model, Enabled: true,
			APIKey: "fixture", BaseURL: server.URL + "/" + candidate.name + "/v1", AllowPrivateBaseURL: true})
	}
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "backup"})
	ctx := tenant.WithTenantID(t.Context(), 7)
	request := DispatchRequest{Scenario: ScenarioLowCost, Model: " target ", Prompt: "sample", Trace: &ModelDispatchTrace{}}
	result, err := dispatcher.Dispatch(ctx, request)
	if err != nil || result.IsFallback || len(request.Trace.Attempts) != 2 || request.Trace.Attempts[0].Failure != "timeout" || request.Trace.Attempts[1].Failure != "" {
		t.Fatalf("同名第二次成功应为直返，两次尝试分别为超时和成功，实际 %+v %v", request.Trace, err)
	}
	request.Model = "absent"
	request.Trace = &ModelDispatchTrace{}
	result, err = dispatcher.Dispatch(ctx, request)
	if err == nil || result != nil || calls.Load() != 2 || request.Trace.SelectionReason != "unregistered" {
		t.Fatalf("未授权备用不得经路由或兜底调用，实际 %+v %v，调用 %d 次", request.Trace, err, calls.Load())
	}
	request.Trace = &ModelDispatchTrace{AllowedFallbacks: []string{"other"}}
	result, err = dispatcher.Dispatch(ctx, request)
	if err != nil || !result.IsFallback || result.ModelFallbackReason != "requested_model_unavailable" || result.ModelSelectionReason != "unregistered" || len(request.Trace.Attempts) != 1 {
		t.Fatalf("授权备用应保留新旧选择原因，实际 %+v %v", result, err)
	}
	request.Model = "rate"
	request.Trace = &ModelDispatchTrace{}
	result, err = dispatcher.Dispatch(ctx, request)
	if result != nil || err == nil || len(request.Trace.Attempts) != 1 || request.Trace.Attempts[0].Failure != "rate_limit" || request.Trace.SelectionReason != "rate_limit" {
		t.Fatalf("限流无响应也应记录尝试，实际 %+v %v", request.Trace, err)
	}
	request.Scenario = "unknown"
	request.Trace = &ModelDispatchTrace{}
	if _, err = dispatcher.Dispatch(ctx, request); !errors.Is(err, ErrModelNoRoute) || request.Trace.SelectionReason != "no_route" || len(request.Trace.Attempts) != 0 {
		t.Fatalf("无路由应为零尝试，实际 %+v %v", request.Trace, err)
	}
}

func TestDispatcherStructuredRetryUsesAnotherSameModelProviderAfterInvalidOutput(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		if req.URL.Path == "/first/v1/chat/completions" {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"not json"},"finish_reason":"stop"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"ok\":true}"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	dispatcher := newDispatcherBase(NewLLMService())
	dispatcher.testMode.Store(true)
	dispatcher.AddProvider(ProviderConfig{Name: "first", Model: "target", Enabled: true, APIKey: "fixture", BaseURL: server.URL + "/first/v1", AllowPrivateBaseURL: true})
	dispatcher.AddProvider(ProviderConfig{Name: "second", Model: "target", Enabled: true, APIKey: "fixture", BaseURL: server.URL + "/second/v1", AllowPrivateBaseURL: true})
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "first", Fallbacks: []string{"second"}})
	trace := &ModelDispatchTrace{}
	var output struct {
		OK bool `json:"ok"`
	}
	result, err := dispatcher.DispatchStructured(tenant.WithTenantID(t.Context(), 7), DispatchRequest{
		Scenario: ScenarioLowCost, Model: "target", Prompt: "return JSON", Trace: trace,
	}, &output)
	if err != nil || result == nil || !output.OK {
		t.Fatalf("结构化重试应换用另一个同名提供者并成功，结果 %+v 输出 %+v 错误 %v", result, output, err)
	}
	if calls.Load() != 2 || len(trace.Attempts) != 2 || trace.Attempts[0].Provider != "first" || trace.Attempts[0].Failure != "invalid_response" || trace.Attempts[1].Provider != "second" || trace.Attempts[1].Failure != "" {
		t.Fatalf("逻辑请求应记录无效响应后另一同名尝试，调用 %d 次，尝试 %+v", calls.Load(), trace.Attempts)
	}
}

func TestDispatcherStructuredKeepsInvalidResponseWhenRetryFails(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"not json"},"finish_reason":"stop"}]}`)
			return
		}
		http.Error(w, "rate limit", http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)
	dispatcher := newDispatcherBase(NewLLMService())
	dispatcher.testMode.Store(true)
	dispatcher.AddProvider(ProviderConfig{Name: "only", Model: "target", Enabled: true, APIKey: "fixture", BaseURL: server.URL + "/v1", AllowPrivateBaseURL: true})
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "only"})
	trace := &ModelDispatchTrace{}
	var output struct {
		OK bool `json:"ok"`
	}
	result, err := dispatcher.DispatchStructured(tenant.WithTenantID(t.Context(), 7), DispatchRequest{
		Scenario: ScenarioLowCost, Model: "target", Prompt: "return JSON", Trace: trace,
	}, &output)
	if err == nil || result == nil || result.Content != "not json" {
		t.Fatalf("重试失败时应保留首次收到的响应，结果 %+v 错误 %v", result, err)
	}
	if len(trace.Attempts) != 2 || trace.Attempts[0].Failure != "invalid_response" || trace.Attempts[1].Failure != "rate_limit" {
		t.Fatalf("应记录首次无效响应及重试限流，实际 %+v", trace.Attempts)
	}
}

func TestModelDispatchTrace_RouteFallbacksWithoutPolicy(t *testing.T) {
	restricted := &ModelDispatchTrace{}
	if restricted.permits("other", true) {
		t.Fatal("显式策略版本下未授权备选不得放行")
	}
	legacy := &ModelDispatchTrace{AllowRouteFallbacks: true}
	if !legacy.permits("other", true) {
		t.Fatal("无策略版本时配置路由备选应可降级")
	}
}
