package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGenerateWithToolsPreservesSystemPromptWhenMessagesProvided(t *testing.T) {
	var captured struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &captured); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstream.Close()

	svc := NewLLMService()
	cfg := &LLMConfig{
		Model: "synthetic-model", APIType: "openai", BaseURL: upstream.URL, APIKey: "k",
		AllowPrivateBaseURL: true, MaxRetries: 1, MaxTokens: 64,
		SystemPrompt: "system-contract",
		Messages:     []ChatMessage{{Role: "user", Content: "user-data"}},
	}
	if _, err := svc.GenerateWithTools(context.Background(), cfg, ""); err != nil {
		t.Fatalf("GenerateWithTools: %v", err)
	}
	if len(captured.Messages) != 2 {
		t.Fatalf("expected system and user messages, got %+v", captured.Messages)
	}
	if captured.Messages[0].Role != "system" || captured.Messages[0].Content != "system-contract" {
		t.Fatalf("system prompt missing: %+v", captured.Messages)
	}
	if captured.Messages[1].Role != "user" || captured.Messages[1].Content != "user-data" {
		t.Fatalf("user message missing: %+v", captured.Messages)
	}
}

func TestGenerateWithToolsPrependsSystemPromptBeforeTrailingInstruction(t *testing.T) {
	var captured struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &captured); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstream.Close()

	svc := NewLLMService()
	cfg := &LLMConfig{
		Model: "synthetic-model", APIType: "openai", BaseURL: upstream.URL, APIKey: "k",
		AllowPrivateBaseURL: true, MaxRetries: 1, MaxTokens: 64,
		SystemPrompt: "system-contract",
		Messages: []ChatMessage{
			{Role: "user", Content: "user-data"},
			{Role: "system", Content: "Return only a valid json object."},
		},
	}
	if _, err := svc.GenerateWithTools(context.Background(), cfg, ""); err != nil {
		t.Fatalf("GenerateWithTools: %v", err)
	}
	if len(captured.Messages) != 3 {
		t.Fatalf("expected system, user and instruction messages, got %+v", captured.Messages)
	}
	if captured.Messages[0].Role != "system" || captured.Messages[0].Content != "system-contract" {
		t.Fatalf("main system prompt missing: %+v", captured.Messages)
	}
	if captured.Messages[1].Role != "user" || captured.Messages[1].Content != "user-data" {
		t.Fatalf("user message missing: %+v", captured.Messages)
	}
	if captured.Messages[2].Role != "system" || captured.Messages[2].Content != "Return only a valid json object." {
		t.Fatalf("trailing instruction changed: %+v", captured.Messages)
	}
}
