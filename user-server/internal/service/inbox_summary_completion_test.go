package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
)

func TestInboxSummaryProviderCompletion(t *testing.T) {
	const completeSummary = `{"overview":"Fixture overview","headline":"Fixture headline"}`
	for _, tc := range []struct {
		name, model, finishReason, content, reasoning string
		wantErr                                       error
	}{
		{"flash complete", "deepseek-flash", "stop", completeSummary, "", nil},
		{"flash reasoning exhausted budget", "deepseek-flash", "length", "", strings.Repeat("x", 8189), llm.ErrLLMOutputTruncated},
		{"length despite parseable content", "deepseek-flash", "length", completeSummary, "", llm.ErrLLMOutputTruncated},
		{"empty final answer", "deepseek-flash", "stop", "", "fixture reasoning", llm.ErrLLMOutputInvalid},
		{"malformed final answer", "deepseek-flash", "stop", `{"overview":`, "", llm.ErrLLMOutputInvalid},
		{"other model", "other-model", "stop", completeSummary, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Thinking  map[string]string `json:"thinking"`
					MaxTokens int               `json:"max_tokens"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if tc.model == "deepseek-flash" && body.Thinking["type"] != "disabled" || tc.model != "deepseek-flash" && body.Thinking != nil {
					t.Errorf("model=%s thinking=%v", tc.model, body.Thinking)
				}
				if body.MaxTokens != 2048 {
					t.Errorf("max_tokens=%d", body.MaxTokens)
				}
				completionTokens := 16
				if tc.finishReason == "length" {
					completionTokens = 2048
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{"finish_reason": tc.finishReason, "message": map[string]string{"role": "assistant", "content": tc.content, "reasoning_content": tc.reasoning}}},
					"usage":   map[string]int{"prompt_tokens": 32, "completion_tokens": completionTokens, "total_tokens": 32 + completionTokens},
				})
			}))
			t.Cleanup(upstream.Close)
			dispatcher := llm.NewDispatcher(llm.NewLLMService())
			provider := llm.ProviderConfig{Name: tc.name, Model: tc.model, APIType: "openai", BaseURL: upstream.URL, Enabled: true, AllowPrivateBaseURL: true}
			dispatcher.AddProvider(provider)
			dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLongSummary, Provider: provider.Name})
			rows := []map[string]any{{"content": "synthetic excerpt"}}
			poster, err := summarizeInboxMessages(t.Context(), rows, 1, "en", func(ctx context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
				result, err := dispatcher.Dispatch(ctx, req)
				if !errors.Is(err, tc.wantErr) || (tc.wantErr != nil && result != nil) {
					t.Errorf("dispatcher: want %v, got %v (result present: %v)", tc.wantErr, err, result != nil)
				}
				return result, err
			})
			if tc.wantErr != nil {
				if err != nil || poster == nil || len(poster.Quotes) != 1 || poster.Quotes[0].Text != "synthetic excerpt" {
					t.Fatalf("invalid completion must return a marked source fallback: %v", err)
				}
				assertInboxSummaryMode(t, poster, "extractive", "invalid_output")
			} else if err != nil || poster == nil || poster.Headline != "Fixture headline" {
				t.Errorf("valid completion did not generate expected summary: %v", err)
			} else {
				assertInboxSummaryMode(t, poster, "ai", "")
			}
		})
	}
}
