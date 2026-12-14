package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestThinkingFallbackRetriesOnlyEmptyCompletions(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		choice     string
		wantCalls  int32
		wantTools  int
		wantAnswer string
	}{
		{"empty", `{"finish_reason":"stop","message":{"content":" "}}`, 2, 0, "answer"},
		{"reasoning", `{"finish_reason":"stop","message":{"reasoning":"intermediate"}}`, 1, 0, ""},
		{"reasoning_content", `{"finish_reason":"stop","message":{"reasoning_content":"intermediate"}}`, 1, 0, ""},
		{"truncated", `{"finish_reason":"length","message":{}}`, 1, 0, ""},
		{"filtered", `{"finish_reason":"content_filter","message":{}}`, 1, 0, ""},
		{"tool", `{"finish_reason":"stop","message":{"tool_calls":[{"id":"one","type":"function","function":{"name":"lookup","arguments":"{}"}}]}}`, 1, 1, ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var requests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := requests.Add(1)
				var payload map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if _, present := payload["thinking"]; present != (attempt == 1) {
					t.Errorf("attempt %d thinking present=%v", attempt, present)
				}
				if attempt == 1 {
					_, _ = w.Write([]byte(`{"choices":[` + scenario.choice + `]}`))
					return
				}
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"answer"}}]}`))
			}))
			t.Cleanup(provider.Close)
			config := &LLMConfig{Model: "deepseek-flash", APIType: "openai", BaseURL: provider.URL, AllowPrivateBaseURL: true, DisableThinking: true, MaxRetries: 1}
			result, err := NewLLMService().GenerateWithTools(t.Context(), config, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			if requests.Load() != scenario.wantCalls || len(result.ToolCalls) != scenario.wantTools || result.Content != scenario.wantAnswer || !config.DisableThinking {
				t.Errorf("requests=%d tools=%d answer=%q disableThinking=%t", requests.Load(), len(result.ToolCalls), result.Content, config.DisableThinking)
			}
		})
	}
}
