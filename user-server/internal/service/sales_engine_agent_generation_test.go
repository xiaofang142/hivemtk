package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/tenant"
)

type generationContractToolExecutor struct{}

func (generationContractToolExecutor) ListTools(context.Context) []AgentToolDef {
	return []AgentToolDef{{Name: "generation.contract", Parameters: map[string]any{"type": "object"}}}
}

func (generationContractToolExecutor) DispatchToolCalls(context.Context, []AgentToolCall, AgentToolContext) []AgentToolResult {
	return nil
}

type generationContractResolver struct {
	prompt string
	err    error
}

func (r generationContractResolver) ResolveSystemPrompt(context.Context, string) (string, error) {
	return r.prompt, r.err
}

func TestSalesEngineAgentGeneration_HTTPModelAndPrompt(t *testing.T) {
	const personaMarker = "PERSONA-UNIQUE-412"
	const systemMarker = "SYSTEM-UNIQUE-673"
	const assetMarker = "ASSET-UNIQUE-958"
	prompts := []struct {
		name       string
		system     string
		asset      string
		assetError error
		want       string
	}{
		{name: "asset_wins", system: systemMarker, asset: assetMarker, want: assetMarker},
		{name: "system_before_persona", system: systemMarker, want: systemMarker},
		{name: "persona_when_system_empty", want: personaMarker},
		{name: "asset_error_uses_system", system: systemMarker, assetError: errors.New("unavailable"), want: systemMarker},
		{name: "blank_asset_uses_system", system: systemMarker, asset: " \n", want: systemMarker},
		{name: "blank_system_uses_persona", system: " \t", want: personaMarker},
	}
	for _, tools := range []bool{false, true} {
		pathName := "plain"
		if tools {
			pathName = "tools"
		}
		for _, promptCase := range prompts {
			for _, model := range []string{"Qwen2.5-3B-Instruct", ""} {
				modelName := "explicit_model"
				if model == "" {
					modelName = "default_model"
				}
				t.Run(pathName+"/"+promptCase.name+"/"+modelName, func(t *testing.T) {
					previousResolver := GetAssetBundleResolver()
					SetAssetBundleResolver(generationContractResolver{prompt: promptCase.asset, err: promptCase.assetError})
					t.Cleanup(func() { SetAssetBundleResolver(previousResolver) })
					llm.SetLLMOverrideProvider(nil)
					t.Cleanup(func() { llm.SetLLMOverrideProvider(nil) })
					type generationCall struct {
						Model    string               `json:"model"`
						Messages []llm.ChatMessage    `json:"messages"`
						Tools    []llm.ToolDefinition `json:"tools"`
					}
					calls := make(chan generationCall, 4)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var call generationCall
						if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
							t.Errorf("生成请求应是 JSON：%v", err)
						}
						calls <- call
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"已收到"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":2,"total_tokens":10}}`)
					}))
					t.Cleanup(server.Close)
					cfg := config.AppConfig{}
					cfg.Inference.LLM.Model = "route-model"
					cfg.Inference.LLM.BaseURL = server.URL + "/v1"
					cfg.Inference.LLM.APIKey = "test-key"
					noFC := false
					cfg.Inference.LLM.NoFC = &noFC
					dispatcher := llm.NewDispatcherFromConfig(cfg)
					dispatcher.AddProvider(llm.ProviderConfig{
						Name: "qwen", Model: "Qwen2.5-3B-Instruct", BaseURL: server.URL + "/v1", APIKey: "test-key",
						Enabled: true, QualityScore: 0.9, AllowPrivateBaseURL: true,
					})
					dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioSOPReply, Provider: "default"})
					engine := &SalesEngine{dispatcher: dispatcher}
					if tools {
						engine.toolExecutor = generationContractToolExecutor{}
					}
					agent := &AgentContext{
						AgentID: 59, Persona: personaMarker, SystemPrompt: promptCase.system,
						AssetBundleID: "contract-bundle", LLMModel: model, MaxTokens: 128, Temperature: 0.5,
					}
					original := *agent
					ctx := tenant.WithTenantID(context.Background(), 7)
					response, err := engine.HandleWithAgent(ctx, &SalesRequest{UserMessage: "请回答本次问题", GroupCode: "web"}, agent)
					if err != nil {
						t.Fatalf("生成应成功：%v", err)
					}
					if !reflect.DeepEqual(*agent, original) {
						t.Errorf("生成不得修改调用方共享 AgentContext：原始=%+v 当前=%+v", original, *agent)
					}
					if response.Reply != "已收到" || len(calls) != 1 {
						t.Fatalf("必须经过真实生成路径，reply=%q HTTP=%d", response.Reply, len(calls))
					}
					call := <-calls
					wantModel := model
					if wantModel == "" {
						wantModel = "route-model"
					}
					if call.Model != wantModel {
						t.Errorf("最终 HTTP model=%q，期望 %q", call.Model, wantModel)
					}
					if (len(call.Tools) > 0) != tools {
						t.Errorf("未走预期生成路径：tools=%d，期望工具路径=%t", len(call.Tools), tools)
					}
					if len(call.Messages) < 2 || call.Messages[0].Role != "system" {
						t.Fatalf("最终 HTTP 必须含 system/user messages：%+v", call.Messages)
					}
					for _, marker := range []string{personaMarker, systemMarker, assetMarker} {
						if strings.Contains(call.Messages[0].Content, marker) != (marker == promptCase.want) {
							t.Errorf("system 优先级错误，标记=%q，期望=%q，实际=%q", marker, promptCase.want, call.Messages[0].Content)
						}
					}
				})
			}
		}
	}
}
