package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestPlatformProviderCandidatesAndMerchantPrecedence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id":      "chatcmpl-test",
			"object":  "chat.completion",
			"model":   "plat-b",
			"choices": []map[string]interface{}{{"index": 0, "message": map[string]interface{}{"role": "assistant", "content": "platform reply"}, "finish_reason": "stop"}},
		})
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	d := newDispatcherBase(NewLLMService())
	d.AddProvider(ProviderConfig{Name: "default", Enabled: true, QualityScore: 0.99, TenantID: tenant.DefaultTenantID})
	d.AddProvider(ProviderConfig{Name: "platform-b", Source: "platform", Model: "plat-b", Enabled: true, QualityScore: 0, TenantID: tenant.DefaultTenantID})
	d.AddProvider(ProviderConfig{Name: "platform-a", Source: "platform", Model: "plat-a", Enabled: true, QualityScore: 0, TenantID: tenant.DefaultTenantID})
	d.SetRoute(ScenarioRoute{Scenario: ScenarioSOPReply, Provider: "default", MinQuality: 0.9, MaxLatency: 5000})

	if got := d.platformProviderCandidates(tenant.DefaultTenantID, ""); !reflect.DeepEqual(got, []string{"platform-a", "platform-b"}) {
		t.Fatalf("platform candidates=%v", got)
	}
	if got := d.platformProviderCandidates(tenant.DefaultTenantID, "plat-b"); !reflect.DeepEqual(got, []string{"platform-b", "platform-a"}) {
		t.Fatalf("model preferred platform candidates=%v", got)
	}
	if d.hasMerchantOwnProvider(tenant.DefaultTenantID) {
		t.Fatal("default seed provider must not count as merchant own provider")
	}

	ctx := tenant.WithTenantID(context.Background(), tenant.DefaultTenantID)
	result, err := d.Dispatch(ctx, DispatchRequest{Scenario: ScenarioSOPReply, Prompt: "hello"})
	if err != nil {
		t.Fatalf("Dispatch platform fallback: %v", err)
	}
	if result == nil || result.Provider != "platform-a" {
		t.Fatalf("expected platform fallback provider, got %+v", result)
	}

	d.markRoutePersisted(ScenarioSOPReply)
	if !d.hasPersistedRoute(ScenarioSOPReply) {
		t.Fatal("route should be marked persisted")
	}
}

func TestPlatformProviderUsableWhenExplicitlyRouted(t *testing.T) {
	d := newDispatcherBase(NewLLMService())
	d.AddProvider(ProviderConfig{Name: "platform-p", Source: "platform", Model: "plat", Enabled: true, QualityScore: 0, TenantID: tenant.DefaultTenantID})
	d.SetRoute(ScenarioRoute{Scenario: ScenarioSOPReply, Provider: "platform-p", MinQuality: 0.9, MaxLatency: 5000})
	names := d.fallbackCandidates(d.GetRoute(ScenarioSOPReply))
	found := false
	for _, name := range names {
		if name == "platform-p" {
			found = true
		}
	}
	if !found {
		t.Fatalf("platform provider should pass fallback quality gate: %v", names)
	}
}

func TestDirectMerchantProviderBlocksAutomaticPlatformPreference(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-own","object":"chat.completion","model":"own","choices":[{"index":0,"message":{"role":"assistant","content":"merchant reply"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	d := newDispatcherBase(NewLLMService())
	d.AddProvider(ProviderConfig{Name: "default", Enabled: true, QualityScore: 0.99, TenantID: tenant.DefaultTenantID})
	d.AddProvider(ProviderConfig{Name: "merchant-own", BaseURL: srv.URL, APIType: "openai", Model: "own", Enabled: true, QualityScore: 0.95, TenantID: tenant.DefaultTenantID, AllowPrivateBaseURL: true})
	d.AddProvider(ProviderConfig{Name: "platform-p", Source: "platform", Model: "plat", Enabled: true, QualityScore: 0, TenantID: tenant.DefaultTenantID})
	d.SetRoute(ScenarioRoute{Scenario: ScenarioSOPReply, Provider: "merchant-own", MinQuality: 0.8, MaxLatency: 5000})

	if !d.hasMerchantOwnProvider(tenant.DefaultTenantID) {
		t.Fatal("enabled merchant provider should be detected")
	}
	result, err := d.Dispatch(tenant.WithTenantID(context.Background(), tenant.DefaultTenantID), DispatchRequest{Scenario: ScenarioSOPReply, Prompt: "hello"})
	if err != nil {
		t.Fatalf("Dispatch merchant provider: %v", err)
	}
	if result == nil || result.Provider != "merchant-own" {
		t.Fatalf("expected merchant provider to win, got %+v", result)
	}
}
