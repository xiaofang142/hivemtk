package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestDispatcherAgentModel_HTTPSelection(t *testing.T) {
	cases := []struct {
		name            string
		model           string
		override        bool
		disabled        bool
		privateTenant   uint
		missingTenant   bool
		failPreferred   bool
		secondPreferred bool
		overrideModel   string
		wantModel       string
		wantPath        string
		wantReason      string
		wantSelection   string
		wantCalls       int
	}{
		{name: "explicit_compatible_provider", model: "Qwen2.5-3B-Instruct", wantModel: "Qwen2.5-3B-Instruct", wantPath: "/qwen/v1/chat/completions", wantCalls: 1},
		{name: "empty_keeps_route", wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantCalls: 1},
		{name: "whitespace_keeps_route", model: " \n", wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantCalls: 1},
		{name: "global_override_is_atomic", model: "Qwen2.5-3B-Instruct", override: true, wantModel: "override-model", wantPath: "/override/v1/chat/completions", wantReason: "global_override", wantSelection: "global_override", wantCalls: 1},
		{name: "global_override_same_model_is_still_overridden", model: "Qwen2.5-3B-Instruct", override: true, overrideModel: "Qwen2.5-3B-Instruct", wantModel: "Qwen2.5-3B-Instruct", wantPath: "/override/v1/chat/completions", wantReason: "global_override", wantSelection: "global_override", wantCalls: 1},
		{name: "unregistered_model_falls_back", model: "unavailable-model", wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantReason: "requested_model_unavailable", wantSelection: "unregistered", wantCalls: 1},
		{name: "disabled_model_falls_back", model: "Qwen2.5-3B-Instruct", disabled: true, wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantReason: "requested_model_unavailable", wantSelection: "disabled", wantCalls: 1},
		{name: "failed_model_falls_back", model: "Qwen2.5-3B-Instruct", failPreferred: true, wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantReason: "requested_model_unavailable", wantSelection: "call_failed", wantCalls: 2},
		{name: "same_model_retry_is_a_successful_requested_model", model: "Qwen2.5-3B-Instruct", failPreferred: true, secondPreferred: true, wantModel: "Qwen2.5-3B-Instruct", wantPath: "/qwen-retry/v1/chat/completions", wantCalls: 2},
		{name: "other_tenant_model_is_invisible", model: "Qwen2.5-3B-Instruct", privateTenant: 8, wantModel: "route-model", wantPath: "/remote/v1/chat/completions", wantReason: "requested_model_unavailable", wantSelection: "unselectable", wantCalls: 1},
		{name: "missing_tenant_rejects_before_http", model: "Qwen2.5-3B-Instruct", missingTenant: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previousMode := tenant.CurrentMode()
			previousOverride := llmOverrideProvider
			previousFailover := globalFailover
			tenant.SetMode(tenant.ModeOn)
			SetLLMOverrideProvider(nil)
			globalFailover = nil
			t.Cleanup(func() {
				tenant.SetMode(previousMode)
				SetLLMOverrideProvider(previousOverride)
				globalFailover = previousFailover
			})

			type capturedCall struct {
				Path          string
				Authorization string
				Model         string        `json:"model"`
				Messages      []ChatMessage `json:"messages"`
			}
			calls := make(chan capturedCall, 8)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var call capturedCall
				if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
					t.Errorf("HTTP 请求应是 JSON：%v", err)
				}
				call.Path = r.URL.Path
				call.Authorization = r.Header.Get("Authorization")
				calls <- call
				w.Header().Set("Content-Type", "application/json")
				if tc.failPreferred && r.URL.Path == "/qwen/v1/chat/completions" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"error":{"message":"model unavailable"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":1,"total_tokens":5}}`)
			}))
			t.Cleanup(server.Close)
			if tc.override {
				overrideModel := tc.overrideModel
				if overrideModel == "" {
					overrideModel = "override-model"
				}
				raw, err := json.Marshal(GlobalLLMOverride{
					Enabled: true, BaseURL: server.URL + "/override/v1", APIKey: "override-key", Model: overrideModel,
				})
				if err != nil {
					t.Fatal(err)
				}
				SetLLMOverrideProvider(func(context.Context) string { return string(raw) })
			}
			dispatcher := newDispatcherBase(NewLLMService())
			dispatcher.testMode.Store(true)
			dispatcher.AddProvider(ProviderConfig{
				Name: "remote", Model: "route-model", BaseURL: server.URL + "/remote/v1", APIKey: "remote-key",
				Enabled: true, QualityScore: 0.9, AllowPrivateBaseURL: true,
			})
			dispatcher.AddProvider(ProviderConfig{
				Name: "qwen", Model: "Qwen2.5-3B-Instruct", BaseURL: server.URL + "/qwen/v1", APIKey: "qwen-key",
				Enabled: !tc.disabled, QualityScore: 0.9, AllowPrivateBaseURL: true, TenantID: tc.privateTenant,
			})
			if tc.secondPreferred {
				dispatcher.AddProvider(ProviderConfig{
					Name: "qwen-retry", Model: "Qwen2.5-3B-Instruct", BaseURL: server.URL + "/qwen-retry/v1", APIKey: "qwen-key",
					Enabled: true, QualityScore: 0.9, AllowPrivateBaseURL: true,
				})
			}
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioSOPReply, Provider: "remote"})
			rawRequest, err := json.Marshal(map[string]any{
				"scenario": ScenarioSOPReply, "model": tc.model, "prompt": "USER-MARKER", "system_prompt": "SYSTEM-MARKER",
			})
			if err != nil {
				t.Fatal(err)
			}
			var request DispatchRequest
			if err := json.Unmarshal(rawRequest, &request); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if !tc.missingTenant {
				ctx = tenant.WithTenantID(ctx, 7)
			}
			result, err := dispatcher.Dispatch(ctx, request)
			if tc.missingTenant {
				if err == nil || len(calls) != 0 {
					t.Fatalf("缺租户必须在 HTTP 前拒绝，err=%v calls=%d", err, len(calls))
				}
				return
			}
			if err != nil {
				t.Fatalf("应成功生成或回退：%v", err)
			}
			if len(calls) != tc.wantCalls {
				t.Fatalf("HTTP 次数=%d，期望 %d", len(calls), tc.wantCalls)
			}
			var finalCall capturedCall
			for range tc.wantCalls {
				finalCall = <-calls
			}
			if finalCall.Model != tc.wantModel || finalCall.Path != tc.wantPath {
				t.Fatalf("最终 HTTP model=%q path=%q，期望 %q %q", finalCall.Model, finalCall.Path, tc.wantModel, tc.wantPath)
			}
			if tc.override && finalCall.Authorization != "Bearer override-key" {
				t.Fatalf("全局覆盖必须同时使用其凭据：%q", finalCall.Authorization)
			}
			if len(finalCall.Messages) != 2 || finalCall.Messages[0].Role != "system" ||
				finalCall.Messages[0].Content != "SYSTEM-MARKER" || finalCall.Messages[1].Content != "USER-MARKER" {
				t.Fatalf("最终 HTTP messages 丢失提示词：%+v", finalCall.Messages)
			}
			encodedResult, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var observed struct {
				RequestedModel       string `json:"requested_model"`
				ModelFallbackReason  string `json:"model_fallback_reason"`
				ModelSelectionReason string `json:"model_selection_reason"`
				IsFallback           bool   `json:"is_fallback"`
			}
			if err := json.Unmarshal(encodedResult, &observed); err != nil {
				t.Fatal(err)
			}
			if observed.ModelSelectionReason != tc.wantSelection || observed.ModelFallbackReason != tc.wantReason || observed.IsFallback != (tc.wantReason != "") {
				t.Fatalf("回退必须可观测：%s，期望原因 %q", encodedResult, tc.wantReason)
			}
			if tc.model == "Qwen2.5-3B-Instruct" && observed.RequestedModel != tc.model {
				t.Fatalf("必须保留请求模型归因：%s", encodedResult)
			}
		})
	}
}
