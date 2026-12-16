package ragretrieval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/platform"
)

func TestDefaultRerankConfigUsesPlatformCatalogFallback(t *testing.T) {
	llmpkg.SetRerankOverrideProvider(nil)
	t.Cleanup(func() { llmpkg.SetRerankOverrideProvider(nil) })
	llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, []llmpkg.PlatformInferenceProviderInfo{{ProviderName: "platform-rerank", DisplayName: "Platform Rerank", Model: "local-rerank", Protocol: "TEI", Vendor: "acme", Source: "platform"}})
	t.Cleanup(func() { llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, nil) })
	llmpkg.SetPlatformProxyCallerForTest(func() *platform.LLMProxyClient {
		return platform.SetLLMProxyClientForTest("http://127.0.0.1:1", "MK-TEST", http.DefaultClient)
	})
	t.Cleanup(func() { llmpkg.SetPlatformProxyCallerForTest(nil) })

	cfg := DefaultRerankConfig()
	if cfg == nil || cfg.Source != "platform" || cfg.ProviderName != "platform-rerank" || cfg.Model != "local-rerank" || cfg.Protocol != "tei" || !cfg.Enabled {
		t.Fatalf("catalog fallback config=%+v", cfg)
	}
	if cfg.BaseURL != "" || cfg.APIKey != "" {
		t.Fatalf("catalog fallback should clear direct fields: %+v", cfg)
	}
}

func TestDefaultRerankConfigKeepsMerchantOverrideOverPlatformCatalog(t *testing.T) {
	llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, []llmpkg.PlatformInferenceProviderInfo{{ProviderName: "platform-rerank", Model: "platform-model", Protocol: "openai"}})
	t.Cleanup(func() { llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, nil) })
	llmpkg.SetRerankOverrideProvider(func(context.Context) string {
		return `{"enabled":true,"accounts":[{"base_url":"https://merchant.example/v1","api_key":"sk-own","model":"own-rerank"}]}`
	})
	t.Cleanup(func() { llmpkg.SetRerankOverrideProvider(nil) })
	llmpkg.SetPlatformProxyCallerForTest(func() *platform.LLMProxyClient {
		return platform.SetLLMProxyClientForTest("http://127.0.0.1:1", "MK-TEST", http.DefaultClient)
	})
	t.Cleanup(func() { llmpkg.SetPlatformProxyCallerForTest(nil) })

	cfg := DefaultRerankConfig()
	if cfg == nil {
		t.Fatal("cfg is nil")
	}
	if cfg.Source == "platform" || cfg.ProviderName == "platform-rerank" {
		t.Fatalf("merchant override should win over platform catalog: %+v", cfg)
	}
	if cfg.BaseURL != "https://merchant.example/v1" || cfg.APIKey != "sk-own" || cfg.Model != "own-rerank" {
		t.Fatalf("merchant direct config not applied: %+v", cfg)
	}
}

func TestRerankUsesPlatformCatalogInferencePath(t *testing.T) {
	var gotPath, gotProvider string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotProvider = r.URL.Query().Get("provider")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.8}]}`))
	}))
	defer srv.Close()
	llmpkg.SetPlatformProxyCallerForTest(func() *platform.LLMProxyClient {
		return platform.SetLLMProxyClientForTest(srv.URL, "MK-TEST", srv.Client())
	})
	t.Cleanup(func() { llmpkg.SetPlatformProxyCallerForTest(nil) })
	llmpkg.SetRerankOverrideProvider(nil)
	t.Cleanup(func() { llmpkg.SetRerankOverrideProvider(nil) })
	llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, []llmpkg.PlatformInferenceProviderInfo{{ProviderName: "catalog-rerank", Model: "local-rerank", Protocol: "openai"}})
	t.Cleanup(func() { llmpkg.SetPlatformInferenceCatalog(llmpkg.PlatformCatalogCapabilityRerank, nil) })

	results, err := NewLocalReranker().Rerank(context.Background(), "query", []RerankDoc{{ID: "a", Content: "doc a"}, {ID: "b", Content: "doc b"}})
	if err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	if len(results) != 2 || results[0].ID != "b" {
		t.Fatalf("results=%+v", results)
	}
	if gotPath != "/llm-api/v1/rerank" || gotProvider != "catalog-rerank" {
		t.Fatalf("path=%q provider=%q", gotPath, gotProvider)
	}
}
