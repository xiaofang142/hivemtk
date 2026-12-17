package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

type dispatchEvidenceTransport func(*http.Request) (*http.Response, error)

func (transport dispatchEvidenceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func newEvidenceDispatcher(t *testing.T, respond func(*http.Request) (int, string)) *Dispatcher {
	t.Helper()
	previousMode, previousOverride, previousFailover := tenant.CurrentMode(), llmOverrideProvider, globalFailover
	tenant.SetMode(tenant.ModeOn)
	SetLLMOverrideProvider(nil)
	globalFailover = nil
	t.Cleanup(func() {
		tenant.SetMode(previousMode)
		SetLLMOverrideProvider(previousOverride)
		globalFailover = previousFailover
	})
	service := NewLLMService()
	service.httpClient = &http.Client{Transport: dispatchEvidenceTransport(func(request *http.Request) (*http.Response, error) {
		status, content := respond(request)
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(content)), Request: request}, nil
	})}
	dispatcher := newDispatcherBase(service)
	dispatcher.testMode.Store(true)
	return dispatcher
}

func evidenceProvider(name, model string) ProviderConfig {
	return ProviderConfig{Name: name, Model: model, Enabled: true, APIKey: "synthetic-credential-canary",
		BaseURL: "http://synthetic.invalid/" + name, AllowPrivateBaseURL: true}
}

func evidenceResponse(content, finish string) string {
	encoded, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"message": map[string]any{"content": content}, "finish_reason": finish,
	}}})
	return string(encoded)
}

func TestDispatcherEvidence_FailureStagesSurviveSuccessfulFallback(t *testing.T) {
	for _, scenario := range []struct {
		name, response, category, source, stage string
	}{
		{"envelope", `{"choices":"synthetic-private-body"}`, "response_envelope_decode_failed", "local_json_decoder", "response_envelope"},
		{"choices", `{"choices":[]}`, "response_choices_missing", "local_protocol_validator", "response_envelope"},
		{"length", evidenceResponse("synthetic-private-output", "length"), "output_truncated", "response_metadata", "output_completeness"},
		{"filter", evidenceResponse("synthetic-private-output", "content_filter"), "output_filtered", "response_metadata", "output_completeness"},
		{"empty", evidenceResponse("", "stop"), "output_empty", "local_validator", "output_content"},
		{"json", evidenceResponse(`{"ok":}`, "stop"), "json_syntax_invalid", "local_json_parser", "output_json"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			dispatcher := newEvidenceDispatcher(t, func(request *http.Request) (int, string) {
				if strings.Contains(request.URL.Path, "/first/") {
					return http.StatusOK, scenario.response
				}
				return http.StatusOK, evidenceResponse(`{"ok":true}`, "stop")
			})
			dispatcher.AddProvider(evidenceProvider("first", "target"))
			dispatcher.AddProvider(evidenceProvider("backup", "other"))
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "first", Fallbacks: []string{"backup"}, Version: 12})
			trace := &ModelDispatchTrace{AllowRouteFallbacks: true}
			result, err := dispatcher.Dispatch(tenant.WithTenantID(t.Context(), 7), DispatchRequest{
				Scenario: ScenarioLowCost, Model: "target", Prompt: "synthetic-private-prompt", StrictOutput: true, JSONMode: true, Trace: trace,
			})
			if err != nil || result == nil || !result.IsFallback || len(trace.Attempts) != 2 {
				t.Fatalf("应保留首次失败并回退成功，实际 result=%+v trace=%+v err=%v", result, trace, err)
			}
			first := trace.Attempts[0]
			if first.Failure != "invalid_response" || first.FailureEvidence.Category != scenario.category || first.FailureEvidence.Source != scenario.source || first.FailureEvidence.Stage != scenario.stage || trace.Attempts[1].Failure != "" {
				t.Fatalf("聚合类别与固定阶段应同时保留，实际 %+v", trace.Attempts)
			}
			encoded, err := json.Marshal(trace.Evidence("request-fixture"))
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"synthetic-private", "synthetic-credential", "synthetic.invalid", "api_key", "base_url"} {
				if strings.Contains(string(encoded), private) {
					t.Fatalf("证据不得保存 %q，实际 %s", private, encoded)
				}
			}
		})
	}
}

func TestDispatcherEvidence_FreezesCanaryRouteDuringConfigurationChange(t *testing.T) {
	var dispatcher *Dispatcher
	trace := &ModelDispatchTrace{AllowRouteFallbacks: true}
	dispatcher = newEvidenceDispatcher(t, func(request *http.Request) (int, string) {
		if strings.Contains(request.URL.Path, "/first/") {
			if len(trace.Attempts) != 1 || len(trace.Attempts[0].ProviderSHA256) != 64 || trace.Selections[0].Route.Version != 8 {
				t.Fatalf("发起请求前必须冻结实际选路与尝试，实际 %+v", trace)
			}
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "replacement", Version: 99})
			return http.StatusOK, evidenceResponse("partial", "length")
		}
		return http.StatusOK, evidenceResponse("ok", "stop")
	})
	dispatcher.AddProvider(evidenceProvider("first", "target"))
	dispatcher.AddProvider(evidenceProvider("backup", "other"))
	route := ScenarioRoute{Scenario: ScenarioLowCost, Provider: "unused", Version: 7, Weight: 100,
		CanaryRoute: &ScenarioRoute{Scenario: ScenarioLowCost, Provider: "first", Fallbacks: []string{"backup"}, Version: 8}}
	dispatcher.SetRoute(route)
	route.CanaryRoute.Fallbacks[0] = "caller-mutated"
	_, err := dispatcher.Dispatch(tenant.WithTenantID(t.Context(), 7), DispatchRequest{Scenario: ScenarioLowCost, Model: "target", StrictOutput: true, Trace: trace})
	if err != nil || len(trace.Selections) != 1 || len(trace.Attempts) != 2 {
		t.Fatalf("应按原灰度路由完成回退，实际 %+v %v", trace, err)
	}
	selection := trace.Selections[0]
	if selection.Branch != "canary" || selection.Route.Version != 8 || selection.Route.Fallbacks[0] != "backup" || len(selection.RouteSHA256) != 64 || selection.FallbackSource != "route_permission" {
		t.Fatalf("实际选中版本与授权来源不得被当前配置覆盖，实际 %+v", selection)
	}
	for _, attempt := range trace.Attempts {
		if attempt.SelectionSequence != selection.Sequence || len(attempt.ProviderSHA256) != 64 || !attempt.FallbackPermitted {
			t.Fatalf("尝试关联不完整 %+v", attempt)
		}
	}
}

func TestDispatcherEvidence_StructuredRetryAndSchemaFailure(t *testing.T) {
	for _, scenario := range []struct {
		name, first, second, category string
		wantErr                       bool
	}{
		{"retry", "synthetic-private-output", `{"ok":true}`, "json_not_found", false},
		{"schema", `{"ok":"synthetic-private-output"}`, "", "schema_decode_failed", true},
		{"syntax", `{"ok":}`, "", "json_syntax_invalid", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			dispatcher := newEvidenceDispatcher(t, func(request *http.Request) (int, string) {
				content := scenario.first
				if strings.Contains(request.URL.Path, "/second/") {
					content = scenario.second
				}
				return http.StatusOK, evidenceResponse(content, "stop")
			})
			dispatcher.AddProvider(evidenceProvider("first", "target"))
			dispatcher.AddProvider(evidenceProvider("second", "target"))
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "first", Fallbacks: []string{"second"}})
			trace := &ModelDispatchTrace{}
			var output struct {
				OK bool `json:"ok"`
			}
			_, err := dispatcher.DispatchStructured(tenant.WithTenantID(t.Context(), 7), DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: trace}, &output)
			if (err != nil) != scenario.wantErr || len(trace.Attempts) == 0 || trace.Attempts[0].FailureEvidence.Category != scenario.category {
				t.Fatalf("应保留本地结构失败类别，实际 %+v %v", trace, err)
			}
			if err != nil && (strings.Contains(err.Error(), "synthetic-private") || !errors.Is(err, ErrLLMOutputInvalid)) {
				t.Fatalf("错误需保留sentinel且不含原文，实际 %v", err)
			}
			if !scenario.wantErr && (len(trace.Selections) != 2 || len(trace.Attempts) != 2 || trace.Attempts[0].SelectionSequence != 1 || trace.Attempts[1].SelectionSequence != 2 || !output.OK) {
				t.Fatalf("重试应精确关联两个选择，实际 %+v", trace)
			}
		})
	}
}

func TestDispatcherEvidence_AccountModelRequiresActualAuthorization(t *testing.T) {
	for _, authorized := range []bool{false, true} {
		t.Run(map[bool]string{false: "denied", true: "allowed"}[authorized], func(t *testing.T) {
			calls := 0
			dispatcher := newEvidenceDispatcher(t, func(*http.Request) (int, string) { calls++; return http.StatusOK, evidenceResponse("ok", "stop") })
			provider := evidenceProvider("pooled", "target")
			provider.Accounts = []LLMProviderAccount{{Model: "account-model", APIKey: "synthetic-account-secret"}}
			dispatcher.AddProvider(provider)
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "pooled"})
			trace := &ModelDispatchTrace{PolicyVersion: 8}
			if authorized {
				trace.AllowedFallbacks = []string{"account-model"}
			}
			result, err := dispatcher.Dispatch(tenant.WithTenantID(t.Context(), 7), DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: trace})
			if !authorized {
				if err == nil || calls != 0 || len(trace.Attempts) != 0 {
					t.Fatalf("账号替换后的未授权模型不得调用，实际 %+v %v calls=%d", trace, err, calls)
				}
				return
			}
			if err != nil || calls != 1 || result.Model != "account-model" || !result.IsFallback || trace.Attempts[0].Model != result.Model || trace.Attempts[0].FallbackSource != "versioned_policy" || !trace.Attempts[0].FallbackPermitted {
				t.Fatalf("应记录实际账号模型和版本授权，实际 %+v %+v %v", result, trace, err)
			}
		})
	}
}

func TestDispatcherEvidence_UnknownAndHTTPFailuresAreRedacted(t *testing.T) {
	unknown := RedactModelDispatchError(errors.New("decode response: synthetic-private-body"))
	if DispatchFailureEvidence(unknown).Category != "unknown" || DispatchFailureEvidence(unknown).Source != "unknown" || strings.Contains(unknown.Error(), "synthetic-private") || ModelDispatchFailure(unknown) != "invalid_response" {
		t.Fatalf("旧错误应保留聚合并明确未知，实际 %v %+v", unknown, DispatchFailureEvidence(unknown))
	}
	var decoded map[string]string
	decodeErr := json.Unmarshal([]byte(`{"value":42}`), &decoded)
	redacted := RedactModelDispatchError(modelOutputFailure("response_envelope_decode_failed", "local_json_decoder", "response_envelope", decodeErr))
	var typeErr *json.UnmarshalTypeError
	if !errors.As(redacted, &typeErr) || !errors.Is(redacted, ErrLLMOutputInvalid) {
		t.Fatalf("脱敏不得破坏错误链，实际 %v", redacted)
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusRequestTimeout, http.StatusTooManyRequests} {
		dispatcher := newEvidenceDispatcher(t, func(*http.Request) (int, string) { return status, "synthetic-private-body" })
		dispatcher.AddProvider(evidenceProvider("only", "target"))
		dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "only"})
		trace := &ModelDispatchTrace{}
		_, err := dispatcher.Dispatch(tenant.WithTenantID(t.Context(), 7), DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: trace})
		if err == nil || strings.Contains(err.Error(), "synthetic-private") || len(trace.Attempts) != 1 || trace.Attempts[0].FailureEvidence.HTTPStatus != status {
			t.Fatalf("HTTP错误只应存固定类别/状态，实际 %+v %v", trace, err)
		}
	}
}

func TestDispatcherEvidence_GlobalOverrideIsCapturedAsBypass(t *testing.T) {
	dispatcher := newEvidenceDispatcher(t, func(*http.Request) (int, string) { return http.StatusOK, evidenceResponse("ok", "stop") })
	dispatcher.AddProvider(evidenceProvider("primary", "target"))
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: "primary", Version: 3})
	SetLLMOverrideProvider(func(context.Context) string {
		return `{"enabled":true,"base_url":"http://synthetic.invalid/override","api_key":"synthetic-override-secret","model":"override-model","api_type":"openai"}`
	})
	trace := &ModelDispatchTrace{AllowRouteFallbacks: true}
	result, err := dispatcher.Dispatch(tenant.WithTenantID(t.Context(), 7), DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: trace})
	if err != nil || result.ModelFallbackReason != "global_override" || len(trace.Attempts) != 1 || !trace.Selections[0].OverrideActive || len(trace.Selections[0].OverrideSHA256) != 64 || trace.Attempts[0].FallbackPermitted || trace.Attempts[0].FallbackSource != "global_override_bypass" {
		t.Fatalf("覆盖必须记录为绕过而非业务授权，实际 %+v %+v %v", result, trace, err)
	}
	encoded, err := json.Marshal(trace.Evidence("override-fixture"))
	if err != nil || strings.Contains(string(encoded), "synthetic-") {
		t.Fatalf("覆盖证据不得包含地址或密钥，实际 %s %v", encoded, err)
	}
}

func TestDispatcherEvidence_ProtocolDecoderRetainsLocalOrigin(t *testing.T) {
	_, err := parseChatResponse([]byte(`{"choices":"synthetic-private-body"}`))
	var decodeErr *json.UnmarshalTypeError
	if err == nil || !errors.As(err, &decodeErr) || strings.Contains(err.Error(), "synthetic-private") || DispatchFailureEvidence(err).Source != "local_json_decoder" || DispatchFailureEvidence(err).Stage != "response_envelope" {
		t.Fatalf("平台代理响应解码必须明确本地阶段并脱敏，实际 %v %+v", err, DispatchFailureEvidence(err))
	}
}
