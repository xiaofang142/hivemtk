package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 线上模型名形如 deepseek-v4.1-flash-1017（带版本号与渠道前缀），
// 早先硬编码 model == "deepseek-flash" 导致关思考静默失效：
// 推理文本吃满输出预算 → finish_reason=length → 结构化 JSON 永远拿不到。
func TestSupportsThinkingSwitch_MatchesVersionedDeepSeekNames(t *testing.T) {
	accept := []struct {
		model, apiType string
	}{
		{"deepseek-flash", "openai"},
		{"deepseek-flash", ""},
		{"deepseek-v4.1-flash-1017", "openai"},
		{"deepseek-v4.1-flash-1017", "deepseek"},
		{"DeepSeek-V3", ""},
		{"sensenova-6.8-flash-lite", "openai"},
		{"sensenova-6.8-flash-lite", ""},
	}
	for _, tc := range accept {
		if !supportsThinkingSwitch(tc.model, tc.apiType) {
			t.Errorf("supportsThinkingSwitch(%q,%q) = false, want true", tc.model, tc.apiType)
		}
	}

	reject := []struct {
		model, apiType string
	}{
		{"qwen-plus", "openai"},
		{"sensenova-6.8-flash", "openai"},
		{"other-model", "openai"},
		{"deepseek-v4.1-flash-1017", "anthropic"},
		{"deepseek-v4.1-flash-1017", "azure"},
		{"sensenova-6.8-flash-lite", "anthropic"},
	}
	for _, tc := range reject {
		if supportsThinkingSwitch(tc.model, tc.apiType) {
			t.Errorf("supportsThinkingSwitch(%q,%q) = true, want false", tc.model, tc.apiType)
		}
	}
}

// 上游若不认识 thinking 字段会以 400 拒绝整个请求。此时必须去掉该字段重试，
// 把"关思考失败"降级成"这次没关成"，而不是让整条业务请求失败。
func TestThinkingField_RetriedWithoutFieldWhenUpstreamRejects(t *testing.T) {
	var bodies []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		if _, present := payload["thinking"]; present {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unknown field: thinking","type":"invalid_request_error"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstream.Close()

	svc := NewLLMService()
	cfg := &LLMConfig{Model: "deepseek-v4.1-flash-1017", APIType: "openai", BaseURL: upstream.URL,
		APIKey: "k", AllowPrivateBaseURL: true, MaxRetries: 2, DisableThinking: true, MaxTokens: 32}
	got, err := svc.Generate(context.Background(), cfg, "hi")
	if err != nil {
		t.Fatalf("去掉 thinking 后应成功，实际=%v（请求次数=%d）", err, len(bodies))
	}
	if strings.TrimSpace(got) != "ok" {
		t.Fatalf("响应内容=%q", got)
	}
	if len(bodies) < 2 {
		t.Fatalf("应对被拒的请求做一次去字段重试，实际请求=%d", len(bodies))
	}
	if strings.Contains(bodies[len(bodies)-1], "thinking") {
		t.Fatalf("重试请求不应再带 thinking：%s", bodies[len(bodies)-1])
	}
}

// 未登记的模型会落到 8192 上下文默认值，输入预算只剩 5632 token。
// 线上 provider 的 model 列填的是完整版本名（deepseek-v4.1-flash-1017），
// 曾因未登记导致约 10KB 的判定请求撞死在预算线上，表现为 context deadline exceeded。
func TestKnownModels_DeepSeekFlashFamilyHasMillionContext(t *testing.T) {
	for _, model := range []string{"deepseek-v4.1-flash-1017", "deepseek-flash", "deepseek-v4-flash", "deepseek-v4-pro"} {
		caps := ResolveProviderCapabilities(ProviderConfig{Model: model})
		if caps.ContextWindow < 1000000 {
			t.Errorf("%s 上下文窗口=%d，应为 1M（未登记会退化成 8192）", model, caps.ContextWindow)
		}
		budget, err := NewContextBudget(ProviderConfig{
			ContextWindow: caps.ContextWindow, MaxInputTokens: caps.MaxInputTokens, MaxOutputTokens: caps.MaxOutputTokens,
		}, 2048)
		if err != nil {
			t.Fatalf("%s 预算不可用: %v", model, err)
		}
		if budget.TotalInputBudget() < 100000 {
			t.Errorf("%s 输入预算=%d，应远大于判定请求的约 6k token", model, budget.TotalInputBudget())
		}
	}
}

// 未知模型必须继续安全地落到 8192/2048 默认值，不能因为登记了新模型就放宽兜底。
func TestKnownModels_UnknownModelKeepsConservativeDefaults(t *testing.T) {
	caps := ResolveProviderCapabilities(ProviderConfig{Model: "totally-unknown-model"})
	if caps.ContextWindow != 8192 || caps.MaxOutputTokens != 2048 {
		t.Errorf("未知模型应保守默认，实际 window=%d maxOut=%d", caps.ContextWindow, caps.MaxOutputTokens)
	}
}

// 消息正文里出现 "thinking" 字样，不得被误判成"请求带了 thinking 字段"。
// 旧实现搜序列化后的 body 子串，会导致一次无关的 400 触发去字段重试、多发一整遍请求。
func TestThinkingField_MessageContentMentioningThinkingDoesNotTriggerRetry(t *testing.T) {
	var calls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"max_tokens too large","type":"invalid_request_error"}}`))
	}))
	defer upstream.Close()

	svc := NewLLMService()
	cfg := &LLMConfig{Model: "other-model", APIType: "openai", BaseURL: upstream.URL,
		APIKey: "k", AllowPrivateBaseURL: true, MaxRetries: 1, MaxTokens: 32, DisableThinking: true}
	// 该模型不在 DeepSeek 系列，thinking 字段根本不会带上；
	// 请求正文的 user 消息里故意出现 "thinking" 字样。
	_, err := svc.Generate(context.Background(), cfg, `explain the word "thinking"`)
	if err == nil {
		t.Fatal("上游 400 应返回错误")
	}
	if calls != 1 {
		t.Fatalf("未带 thinking 字段时不应做去字段重试，实际请求 %d 次", calls)
	}
}
