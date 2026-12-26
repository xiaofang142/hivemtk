package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/config"
)

func TestAgentLoopMaxIterationsSynthesizesFinalAnswer(t *testing.T) {
	previousIterations := agentLoopMaxIterations
	SetAgentLoopMaxIterations(1)
	t.Cleanup(func() { agentLoopMaxIterations = previousIterations })
	llm.SetLLMOverrideProvider(nil)
	t.Cleanup(func() { llm.SetLLMOverrideProvider(nil) })

	type requestBody struct {
		Messages []llm.ChatMessage    `json:"messages"`
		Tools    []llm.ToolDefinition `json:"tools"`
	}
	toolCalls := 0
	finalCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body requestBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("请求应为 JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if len(body.Tools) > 0 {
			toolCalls++
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"generation.contract","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
			return
		}
		finalCalls++
		if len(body.Messages) == 0 || !strings.Contains(body.Messages[len(body.Messages)-1].Content, "不要再调用任何工具") {
			t.Errorf("最终合成请求应带禁止工具调用指令，消息=%+v", body.Messages)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"根据已有工具结果，我们可先为您登记预算与沟通时间。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":6,"total_tokens":14}}`)
	}))
	defer server.Close()

	cfg := config.AppConfig{}
	cfg.Inference.LLM.Model = "route-model"
	cfg.Inference.LLM.BaseURL = server.URL + "/v1"
	cfg.Inference.LLM.APIKey = "test-key"
	noFC := false
	cfg.Inference.LLM.NoFC = &noFC
	dispatcher := llm.NewDispatcherFromConfig(cfg)
	dispatcher.AddProvider(llm.ProviderConfig{
		Name: "qwen", Model: "route-model", BaseURL: server.URL + "/v1", APIKey: "test-key",
		Enabled: true, QualityScore: 0.9, AllowPrivateBaseURL: true,
	})
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioSOPReply, Provider: "default"})
	engine := &SalesEngine{dispatcher: dispatcher, toolExecutor: generationContractToolExecutor{}}
	req := &SalesRequest{
		SessionID:   "agent-loop-final-synthesis",
		UserMessage: "可以详细介绍一下方案并预约沟通吗？",
		GroupCode:   "web",
		Config:      &SalesEngineConfig{Persona: "你是销售顾问", MaxTokens: 512},
		AgentContext: &AgentContext{
			AgentID: 59, Persona: "你是销售顾问", MaxTokens: 512,
		},
	}
	content, _, _, err := engine.runAgentLoop(
		context.Background(), llm.ScenarioSOPReply, req.UserMessage, req, nil, nil, nil,
		[]AgentToolDef{{Name: "generation.contract", Parameters: map[string]any{"type": "object"}}}, nil,
	)
	if err != nil {
		t.Fatalf("达到工具轮次上限后应完成最终合成，错误=%v", err)
	}
	if !strings.Contains(content, "先为您登记预算") {
		t.Fatalf("应返回最终合成回复而非兜底文案，实际=%q", content)
	}
	if toolCalls != 1 || finalCalls != 1 {
		t.Fatalf("应一次工具调用加一次无工具最终合成，实际工具轮次=%d 最终轮次=%d", toolCalls, finalCalls)
	}
}

func TestAgentLoopMaxIterationsFinalSynthesisFailureReturnsFallbackWithoutError(t *testing.T) {
	previousIterations := agentLoopMaxIterations
	SetAgentLoopMaxIterations(1)
	t.Cleanup(func() { agentLoopMaxIterations = previousIterations })
	llm.SetLLMOverrideProvider(nil)
	t.Cleanup(func() { llm.SetLLMOverrideProvider(nil) })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []llm.ToolDefinition `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("请求应为 JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if len(body.Tools) > 0 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"generation.contract","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":0,"total_tokens":8}}`)
	}))
	defer server.Close()

	cfg := config.AppConfig{}
	cfg.Inference.LLM.Model = "route-model"
	cfg.Inference.LLM.BaseURL = server.URL + "/v1"
	cfg.Inference.LLM.APIKey = "test-key"
	noFC := false
	cfg.Inference.LLM.NoFC = &noFC
	dispatcher := llm.NewDispatcherFromConfig(cfg)
	dispatcher.AddProvider(llm.ProviderConfig{
		Name: "qwen", Model: "route-model", BaseURL: server.URL + "/v1", APIKey: "test-key",
		Enabled: true, QualityScore: 0.9, AllowPrivateBaseURL: true,
	})
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioSOPReply, Provider: "default"})
	engine := &SalesEngine{dispatcher: dispatcher, toolExecutor: generationContractToolExecutor{}}
	req := &SalesRequest{
		SessionID:   "agent-loop-final-synthesis-failure",
		UserMessage: "可以详细介绍一下方案并预约沟通吗？",
		GroupCode:   "web",
		Config:      &SalesEngineConfig{Persona: "你是销售顾问", MaxTokens: 512},
		AgentContext: &AgentContext{
			AgentID: 59, Persona: "你是销售顾问", MaxTokens: 512,
		},
	}
	content, _, _, err := engine.runAgentLoop(
		context.Background(), llm.ScenarioSOPReply, req.UserMessage, req, nil, nil, nil,
		[]AgentToolDef{{Name: "generation.contract", Parameters: map[string]any{"type": "object"}}}, nil,
	)
	if err != nil {
		t.Fatalf("最终合成失败应降级为兜底文案而非返回错误，错误=%v", err)
	}
	if content != engine.emptyReplyFallback() {
		t.Fatalf("最终合成失败应保留兜底文案，实际=%q", content)
	}
}
