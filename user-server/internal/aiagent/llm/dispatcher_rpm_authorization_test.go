package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

func TestDispatcherRPM_UnauthorizedAccountDoesNotConsumeQuota(t *testing.T) {
	calls := 0
	var activeTrace *ModelDispatchTrace
	dispatcher := newEvidenceDispatcher(t, func(request *http.Request) (int, string) {
		calls++
		var payload struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Model != "target" || activeTrace == nil || len(activeTrace.Attempts) != 1 || activeTrace.Attempts[0].SelectionSequence != 1 || !activeTrace.Attempts[0].FallbackPermitted || len(activeTrace.Attempts[0].ProviderSHA256) != 64 {
			t.Fatalf("只能调用获准账号且调用前已有选择证据，model=%s trace=%+v", payload.Model, activeTrace)
		}
		return http.StatusOK, evidenceResponse("ok", "stop")
	})
	provider := evidenceProvider(t.Name(), "target")
	provider.MaxRPM = 1
	provider.Accounts = []LLMProviderAccount{{Model: "blocked", APIKey: "synthetic-blocked"}, {Model: "target", APIKey: "synthetic-allowed"}, {Model: "target", APIKey: "synthetic-limited"}}
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: provider.Name})
	ctx := tenant.WithTenantID(t.Context(), 7)
	for _, phase := range []string{"blocked", "allowed", "limited"} {
		activeTrace = &ModelDispatchTrace{}
		result, err := dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Prompt: "synthetic", Trace: activeTrace})
		switch phase {
		case "blocked":
			if !errors.Is(err, ErrModelUnavailable) || result != nil || calls != 0 || len(activeTrace.Attempts) != 0 {
				t.Fatalf("未授权账号不得调用或形成尝试，calls=%d trace=%+v err=%v", calls, activeTrace, err)
			}
		case "allowed":
			if err != nil || result == nil || calls != 1 || len(activeTrace.Attempts) != 1 {
				t.Fatalf("下一合法账号应保留唯一额度，calls=%d trace=%+v err=%v", calls, activeTrace, err)
			}
		case "limited":
			if !errors.Is(err, ErrModelUnavailable) || result != nil || calls != 1 || len(activeTrace.Attempts) != 0 || activeTrace.SelectionReason != "rate_limit" {
				t.Fatalf("实际调用后必须受 RPM 约束，calls=%d trace=%+v err=%v", calls, activeTrace, err)
			}
		}
		if len(activeTrace.Selections) != 1 || activeTrace.Selections[0].Sequence != 1 {
			t.Fatalf("每次请求仍应冻结一次路由选择，trace=%+v", activeTrace)
		}
	}
}

func TestDispatcherRPM_CancelledRequestDoesNotConsumeQuota(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancelled", true: "deadline"}[deadline], func(t *testing.T) {
			calls := 0
			dispatcher := newEvidenceDispatcher(t, func(*http.Request) (int, string) { calls++; return http.StatusOK, evidenceResponse("ok", "stop") })
			provider := evidenceProvider(t.Name(), "target")
			provider.MaxRPM = 1
			dispatcher.AddProvider(provider)
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: provider.Name})
			ctx := tenant.WithTenantID(t.Context(), 7)
			var cancelled context.Context
			var cancel context.CancelFunc
			expected := context.Canceled
			if deadline {
				cancelled, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				expected = context.DeadlineExceeded
			} else {
				cancelled, cancel = context.WithCancel(ctx)
			}
			cancel()
			trace := &ModelDispatchTrace{}
			_, err := dispatcher.Dispatch(cancelled, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: trace})
			if !errors.Is(err, expected) || calls != 0 || len(trace.Attempts) != 0 {
				t.Fatalf("取消请求必须零调用且保留原因链，trace=%+v err=%v", trace, err)
			}
			_, err = dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Trace: &ModelDispatchTrace{}})
			if err != nil || calls != 1 {
				t.Fatalf("取消不得耗掉后续合法请求的额度，calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestDispatcherRPM_ContextWindowSkipPreservesFallbackAndQuota(t *testing.T) {
	calls := []string{}
	dispatcher := newEvidenceDispatcher(t, func(request *http.Request) (int, string) {
		calls = append(calls, request.URL.Path)
		return http.StatusOK, evidenceResponse("ok", "stop")
	})
	primary := evidenceProvider(t.Name()+"-primary", "target")
	primary.MaxRPM, primary.ContextWindow, primary.MaxOutputTokens = 1, 1024, 128
	backup := evidenceProvider(t.Name()+"-backup", "other")
	dispatcher.AddProvider(primary)
	dispatcher.AddProvider(backup)
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: primary.Name, Fallbacks: []string{backup.Name}})
	ctx := tenant.WithTenantID(t.Context(), 7)
	trace := &ModelDispatchTrace{AllowRouteFallbacks: true}
	result, err := dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Prompt: strings.Repeat("超出窗口", 600), Trace: trace})
	if err != nil || result == nil || result.Model != "other" || !result.IsFallback || len(calls) != 1 || len(trace.Attempts) != 1 || trace.Attempts[0].SelectionSequence != 1 || !trace.Attempts[0].Fallback {
		t.Fatalf("窗口不足应走原 fallback 且只记录真实尝试，calls=%v trace=%+v err=%v", calls, trace, err)
	}
	result, err = dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Prompt: "ok", Trace: &ModelDispatchTrace{}})
	if err != nil || result == nil || result.Model != "target" || len(calls) != 2 {
		t.Fatalf("窗口跳过不得消耗 primary 额度，calls=%v err=%v", calls, err)
	}
}
