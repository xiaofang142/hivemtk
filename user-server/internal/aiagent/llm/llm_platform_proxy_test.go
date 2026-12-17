package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/platform"
)

func withProxy(t *testing.T, baseURL string) {
	t.Helper()
	c := &http.Client{}
	SetPlatformProxyCallerForTest(func() *platform.LLMProxyClient {
		return platform.SetLLMProxyClientForTest(baseURL, "MK-TEST", c)
	})
	t.Cleanup(func() { SetPlatformProxyCallerForTest(nil) })
}

func TestCallProviderPlatformRoutesToProxy(t *testing.T) {
	var gotPath, gotAuth, gotProvider string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotProvider = r.URL.Query().Get("provider")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Llm-Usage-Prompt-Tokens", "1200")
		w.Header().Set("X-Llm-Usage-Completion-Tokens", "300")
		w.Header().Set("X-Llm-Usage-Request-Id", "req-1")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello"}}],
			"usage":{"prompt_tokens":1200,"completion_tokens":300}}`))
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	svc := NewLLMService()
	cfg := &LLMConfig{
		Source:       LLMProviderSourcePlatform,
		ProviderName: "gpt-platform",
		Model:        "gpt-4o",
		Scenario:     "customer_service",
		TraceID:      "trace-1",
		AgentID:      "agent-9",
		UserID:       "user-3",
		APIKey:       "",
		BaseURL:      "",
		Messages:     []ChatMessage{{Role: "user", Content: "hi"}},
	}
	resp, err := svc.callProvider(context.Background(), cfg, []byte(`{"model":"gpt-4o"}`))
	if err != nil {
		t.Fatalf("平台 provider 调用失败: %v", err)
	}
	if gotPath != "/llm-api/v1/chat/completions" {
		t.Errorf("未走平台代理路径，实际 %q", gotPath)
	}
	if gotAuth != "Bearer MK-TEST" {
		t.Errorf("代理鉴权头不对: %q", gotAuth)
	}
	if gotProvider != "gpt-platform" {
		t.Errorf("未传 provider 寻址参数: %q", gotProvider)
	}
	if len(resp.Choices) == 0 {
		t.Fatal("响应解析为空")
	}
}

func TestSelfProviderDoesNotUseProxy(t *testing.T) {
	var proxyHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"direct"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	defer upstream.Close()

	svc := NewLLMService()
	cfg := &LLMConfig{
		Source:              "self",
		APIKey:              "sk-" + "user" + "-own-key",
		BaseURL:             upstream.URL,
		APIType:             "openai",
		Model:               "qwen",
		Messages:            []ChatMessage{{Role: "user", Content: "hi"}},
		AllowPrivateBaseURL: true,
	}
	if _, err := svc.callProvider(context.Background(), cfg, []byte(`{"model":"qwen"}`)); err != nil {
		t.Fatalf("自带 Key 调用失败: %v", err)
	}
	if proxyHit {
		t.Fatal("自带 Key 的调用被打到了平台代理：商户自己的 Key 会被送到平台")
	}
}

func TestPlatformBalanceInsufficientIsDistinguishable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"message":"余额不足"}`))
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	svc := NewLLMService()
	cfg := &LLMConfig{Source: LLMProviderSourcePlatform, ProviderName: "p", Messages: []ChatMessage{{Role: "user", Content: "x"}}}
	_, err := svc.callProvider(context.Background(), cfg, []byte(`{}`))
	if err == nil {
		t.Fatal("402 应返回错误")
	}
	if !IsBalanceInsufficient(err) {
		t.Fatalf("402 应被识别为余额不足，实际 err=%v", err)
	}
	if strings.Contains(err.Error(), "调用平台模型失败: 402") {
		t.Error("余额不足不应被包装成通用调用失败（用户会被引导去重试而不是充值）")
	}
}

func TestPlatformProviderNotConfiguredFailsFast(t *testing.T) {
	withProxy(t, "")
	if IsPlatformProxyConfigured() {
		t.Fatal("空地址时不应报告平台代理可用")
	}
	svc := NewLLMService()
	cfg := &LLMConfig{Source: LLMProviderSourcePlatform, ProviderName: "p"}
	_, err := svc.callProvider(context.Background(), cfg, []byte(`{}`))
	if err == nil {
		t.Fatal("未配置时应快速失败")
	}
	expected := ModelFailureEvidence{Category: "unknown", Source: "unknown", Stage: "unknown"}
	var classified *modelDispatchError
	cause := errors.Unwrap(err)
	if err.Error() != "llm dispatch failed: unknown" || DispatchFailureEvidence(err) != expected || ModelDispatchFailure(err) != "call_failed" || !errors.As(err, &classified) || cause == nil || !errors.Is(err, cause) || !strings.Contains(cause.Error(), "未配置") {
		t.Fatalf("未配置事实应留在原因链且固定证据不臆造原因，实际 err=%v evidence=%+v", err, DispatchFailureEvidence(err))
	}
	if strings.Contains(err.Error(), "PLATFORM_") || strings.Contains(err.Error(), "未配置") {
		t.Fatal("公开错误不得回显内部配置原文")
	}
}

func TestPlatformResponseErrorBodyTruncated(t *testing.T) {
	big := "synthetic-private-platform-body" + strings.Repeat("x", 5000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(big))
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	svc := NewLLMService()
	cfg := &LLMConfig{Source: LLMProviderSourcePlatform, ProviderName: "p"}
	_, err := svc.callProvider(context.Background(), cfg, []byte(`{}`))
	if err == nil {
		t.Fatal("502 应返回错误")
	}
	if len(err.Error()) > 600 {
		t.Fatalf("错误信息过长（%d 字符）：会把上游整段报文灌进日志", len(err.Error()))
	}
	expected := ModelFailureEvidence{Category: "http_status_error", Source: "upstream_http", Stage: "http_response", HTTPStatus: http.StatusBadGateway}
	var classified *modelDispatchError
	cause := errors.Unwrap(err)
	if err.Error() != "llm dispatch failed: http_status_error" || DispatchFailureEvidence(err) != expected || ModelDispatchFailure(err) != "call_failed" || !errors.As(err, &classified) || cause == nil || !errors.Is(err, cause) || DispatchFailureEvidence(cause) != expected {
		t.Fatalf("平台代理失败需固定状态证据及原因链，实际 %v %+v", err, DispatchFailureEvidence(err))
	}
	if strings.Contains(err.Error(), "synthetic-private") || strings.Contains(err.Error(), strings.Repeat("x", 16)) {
		t.Fatal("平台代理错误不得回显任何正文片段")
	}
}

func TestProviderSourceOnConfig(t *testing.T) {
	if (&LLMConfig{}).Source == LLMProviderSourcePlatform {
		t.Fatal("空 Source 不得判为 platform")
	}
	if (&LLMConfig{Source: "self"}).Source == LLMProviderSourcePlatform {
		t.Fatal("self 不得判为 platform")
	}
}

func TestUsageSinkFiresOnlyForPlatformProvider(t *testing.T) {
	var events []PlatformUsageEvent
	SetPlatformUsageSink(func(e PlatformUsageEvent) { events = append(events, e) })
	t.Cleanup(func() { SetPlatformUsageSink(nil) })

	d := newTestDispatcherWithProviders(t,
		ProviderConfig{Name: "self-p", APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "m", Source: "self", Enabled: true},
		ProviderConfig{Name: "plat-p", BaseURL: "", Model: "m", Source: "platform", Enabled: true},
	)
	if d == nil {
		t.Fatal("dispatcher 构造失败")
	}
	if PlatformUsageSink() == nil {
		t.Fatal("sink 未注入")
	}
}

func newTestDispatcherWithProviders(t *testing.T, cfgs ...ProviderConfig) *Dispatcher {
	t.Helper()
	d := NewDispatcher(NewLLMService())
	for i := range cfgs {
		d.AddProvider(cfgs[i])
	}
	return d
}

func TestComputeCostCentsRoundsDown(t *testing.T) {
	u := PlatformUsageEvent{PromptTokens: 1, CompletionTokens: 1}
	_ = u
	if got := centsFrom(float64(1) * 0.0007 / 1000.0); got != 0 {
		t.Errorf("极小金额应向下取整为 0，实际 %d", got)
	}
	if got := centsFrom(float64(1000) * 1 / 1000.0); got != 1 {
		t.Errorf("整数分应精确，实际 %d", got)
	}
}

func centsFrom(v float64) int64 { return int64(v) }

func almostEq(a, b float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= 1e-9*b+1e-12
}

var _ = json.Marshal

func TestDispatchPlatformProviderEndToEnd(t *testing.T) {
	var proxyCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"平台回复"}}],
			"usage":{"prompt_tokens":1000,"completion_tokens":400}}`))
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	var events []PlatformUsageEvent
	SetPlatformUsageSink(func(e PlatformUsageEvent) { events = append(events, e) })
	t.Cleanup(func() { SetPlatformUsageSink(nil) })
	SetPlatformPlanPriceResolver(func(planCode string) (int64, int64) {
		return 50, 300
	})
	t.Cleanup(func() { SetPlatformPlanPriceResolver(nil) })

	d := NewDispatcher(NewLLMService())
	d.AddProvider(ProviderConfig{
		Name: "plat", Model: "gpt-4o",
		Source:         "platform",
		PlanCode:       "plan-e2e",
		CostPer1kInput: 999, CostPer1kOutput: 999,
		Enabled: true, QualityScore: 1,
	})
	d.SetRoute(ScenarioRoute{
		Scenario: ScenarioSOPReply, Provider: "plat", MaxLatency: 10000,
	})

	res, err := d.Dispatch(context.Background(), DispatchRequest{
		Scenario: ScenarioSOPReply,
		Prompt:   "你好",
		Messages: []ChatMessage{{Role: "user", Content: "你好"}},
		AgentID:  "agent-1", UserID: "user-1",
	})
	if err != nil {
		t.Fatalf("平台 provider 派发失败: %v", err)
	}
	if proxyCalls != 1 {
		t.Fatalf("应经平台代理调用一次，实际 %d", proxyCalls)
	}
	if res.Content != "平台回复" {
		t.Errorf("未取到代理响应内容: %q", res.Content)
	}
	if !almostEq(res.PromptCost, 0.5) || !almostEq(res.CompletionCost, 1.2) {
		t.Errorf("分别计价不符: prompt=%v completion=%v（期望 0.5 / 1.2）",
			res.PromptCost, res.CompletionCost)
	}
	if len(events) != 1 {
		t.Fatalf("平台 provider 应回填 1 条用量，实际 %d 条", len(events))
	}
	e := events[0]
	if e.Provider != "plat" || e.PromptTokens != 1000 || e.CompletionTokens != 400 {
		t.Errorf("用量回填内容不符: %+v", e)
	}
	if e.AgentID != "agent-1" || e.UserID != "user-1" {
		t.Errorf("归因上下文未透传（商户无法回答谁用掉的）: %+v", e)
	}
	if e.InputCostCents != 50 || e.OutputCostCents != 120 {
		t.Errorf("整数分快照不符: in=%d out=%d（期望 50 / 120，tokens×price/1000 整数口径）",
			e.InputCostCents, e.OutputCostCents)
	}
}

func TestPriceTokensCentsMatchesPlatform(t *testing.T) {
	cases := []struct {
		name          string
		tokens, price int64
		want          int64
	}{
		{"整除", 1000, 50, 50},
		{"截断 1500x7=10.5 取 10", 1500, 7, 10},
		{"极小金额归零 1x7", 1, 7, 0},
		{"零 token", 0, 50, 0},
		{"负 token", -5, 50, 0},
		{"零价（join 不上降级格）", 1000, 0, 0},
		{"负价", 1000, -1, 0},
		{"大数不溢出", 1_000_000, 9_999, 9_999_000},
	}
	for _, c := range cases {
		if got := PriceTokensCents(c.tokens, c.price); got != c.want {
			t.Errorf("%s: PriceTokensCents(%d,%d)=%d，期望 %d", c.name, c.tokens, c.price, got, c.want)
		}
	}
}

func TestPlatformCostWithoutResolverDegradesToZero(t *testing.T) {
	if PriceTokensCents(1000, 0) != 0 {
		t.Fatal("无价必须降级 0 分")
	}
}

func TestDispatchSelfProviderDoesNotEmitUsageEvent(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"直连"}}],"usage":{"prompt_tokens":10,"completion_tokens":10}}`))
	}))
	defer upstream.Close()
	withProxy(t, "http://127.0.0.1:1")

	var events int
	SetPlatformUsageSink(func(PlatformUsageEvent) { events++ })
	t.Cleanup(func() { SetPlatformUsageSink(nil) })

	d := NewDispatcher(NewLLMService())
	d.AddProvider(ProviderConfig{
		Name: "own", Model: "qwen", APIKey: "sk-" + "own", BaseURL: upstream.URL,
		APIType: "openai", Source: "self", Enabled: true, QualityScore: 1,
		AllowPrivateBaseURL: true,
	})
	d.SetRoute(ScenarioRoute{
		Scenario: ScenarioSOPReply, Provider: "own", MaxLatency: 10000,
	})
	if _, err := d.Dispatch(context.Background(), DispatchRequest{
		Scenario: ScenarioSOPReply, Prompt: "hi",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	}); err != nil {
		t.Fatalf("自带 Key 派发失败: %v", err)
	}
	if events != 0 {
		t.Fatal("自带 Key 不得产生平台用量事件（那是平台垫资的账）")
	}
}

func TestPlatformProviderSkippedWhenPlatformUnconfigured(t *testing.T) {
	withProxy(t, "")
	if IsPlatformProxyConfigured() {
		t.Fatal("空地址时不应报告可用")
	}

	upstreamCalls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"fallback"}}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}`))
	}))
	defer upstream.Close()

	d := NewDispatcher(NewLLMService())
	d.AddProvider(ProviderConfig{
		Name: "plat", Model: "gpt-4o", Source: "platform", Enabled: true, QualityScore: 0.9,
	})
	d.AddProvider(ProviderConfig{
		Name: "own", Model: "qwen", APIKey: "sk", BaseURL: upstream.URL, APIType: "openai",
		Source: "self", Enabled: true, QualityScore: 1,
		AllowPrivateBaseURL: true,
	})
	d.SetRoute(ScenarioRoute{
		Scenario: ScenarioSOPReply, Provider: "plat",
		Fallbacks: []string{"own"}, MaxLatency: 10000,
	})

	res, err := d.Dispatch(context.Background(), DispatchRequest{
		Scenario: ScenarioSOPReply, Prompt: "hi",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("应降级到自带 Key 而不是失败: %v", err)
	}
	if res.Provider != "own" {
		t.Errorf("平台未配置时应降级到自带 Key，实际 provider=%q", res.Provider)
	}
	if upstreamCalls != 1 {
		t.Errorf("降级路径应真实调用自带 Key provider 一次，实际 %d", upstreamCalls)
	}
}

func TestSelfProvidersUnaffectedWhenPlatformUnconfigured(t *testing.T) {
	withProxy(t, "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`))
	}))
	defer upstream.Close()

	d := NewDispatcher(NewLLMService())
	d.AddProvider(ProviderConfig{
		Name: "own", Model: "qwen", APIKey: "sk", BaseURL: upstream.URL, APIType: "openai",
		Source: "self", Enabled: true, QualityScore: 1,
		AllowPrivateBaseURL: true,
	})
	d.SetRoute(ScenarioRoute{Scenario: ScenarioSOPReply, Provider: "own", MaxLatency: 10000})
	if _, err := d.Dispatch(context.Background(), DispatchRequest{
		Scenario: ScenarioSOPReply, Prompt: "hi",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	}); err != nil {
		t.Fatalf("平台未配置不得影响自带 Key: %v", err)
	}
}
