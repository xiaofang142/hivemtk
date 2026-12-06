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
	}
	for _, tc := range accept {
		if !supportsThinkingSwitch(tc.model, tc.apiType) {
			t.Errorf("supportsThinkingSwitch(%q,%q) = false, want true", tc.model, tc.apiType)
		}
	}

	// thinking 是厂商扩展字段，对不认识它的上游发出去可能直接 400（unknown field），
	// 因此非 DeepSeek 模型与非 OpenAI 兼容协议族一律不发。
	reject := []struct {
		model, apiType string
	}{
		{"qwen-plus", "openai"},
		{"sensenova-6.8-flash-lite", "openai"},
		{"other-model", "openai"},
		{"deepseek-v4.1-flash-1017", "anthropic"},
		{"deepseek-v4.1-flash-1017", "azure"},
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
