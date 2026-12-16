package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
)

func TestAssetBundleServiceSandboxChatDefaults(t *testing.T) {
	svc := &AssetBundleService{}
	var captured llm.DispatchRequest
	svc.sandboxChatDispatch = func(_ context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		captured = req
		return &llm.DispatchResult{
			Content:   "模拟回复",
			Provider:  "deepseek-chat-primary",
			Model:     "deepseek-chat",
			LatencyMs: 18,
		}, nil
	}

	result, err := svc.SandboxChat(context.Background(), llm.DispatchRequest{
		Model:       "deepseek-chat",
		Messages:    []llm.ChatMessage{{Role: "user", Content: "你好"}},
		Temperature: 3,
	})
	if err != nil {
		t.Fatalf("SandboxChat() error = %v", err)
	}
	if result.Content != "模拟回复" || result.Provider != "deepseek-chat-primary" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if captured.Scenario != llm.ScenarioLowCost {
		t.Fatalf("Scenario = %q, want %q", captured.Scenario, llm.ScenarioLowCost)
	}
	if captured.MaxTokens != 1024 {
		t.Fatalf("MaxTokens = %d, want 1024", captured.MaxTokens)
	}
	if captured.Temperature != 2 {
		t.Fatalf("Temperature = %v, want 2", captured.Temperature)
	}
	if captured.Trace == nil {
		t.Fatal("Trace = nil, want enforced model trace")
	}
}

func TestAssetBundleServiceSandboxChatClampsLimits(t *testing.T) {
	svc := &AssetBundleService{}
	var captured llm.DispatchRequest
	svc.sandboxChatDispatch = func(_ context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		captured = req
		return &llm.DispatchResult{Content: "ok"}, nil
	}

	_, err := svc.SandboxChat(context.Background(), llm.DispatchRequest{
		Model:       "deepseek-chat",
		Messages:    []llm.ChatMessage{{Role: "user", Content: "你好"}},
		Temperature: -1,
		MaxTokens:   99999,
		Trace:       &llm.ModelDispatchTrace{},
	})
	if err != nil {
		t.Fatalf("SandboxChat() error = %v", err)
	}
	if captured.MaxTokens != 8192 {
		t.Fatalf("MaxTokens = %d, want 8192", captured.MaxTokens)
	}
	if captured.Temperature != 0 {
		t.Fatalf("Temperature = %v, want 0", captured.Temperature)
	}
	if captured.Trace == nil {
		t.Fatal("Trace = nil, want preserved trace")
	}
}

func TestAssetBundleServiceSandboxChatPropagatesError(t *testing.T) {
	svc := &AssetBundleService{}
	svc.sandboxChatDispatch = func(_ context.Context, _ llm.DispatchRequest) (*llm.DispatchResult, error) {
		return nil, llm.ErrModelUnavailable
	}

	_, err := svc.SandboxChat(context.Background(), llm.DispatchRequest{
		Model:    "deepseek-chat",
		Messages: []llm.ChatMessage{{Role: "user", Content: "你好"}},
	})
	if !errors.Is(err, llm.ErrModelUnavailable) {
		t.Fatalf("SandboxChat() error = %v, want ErrModelUnavailable", err)
	}
}
