package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultEmbeddingConfigUsesPlatformCatalogFallback(t *testing.T) {
	SetEmbeddingOverrideProvider(nil)
	t.Cleanup(func() { SetEmbeddingOverrideProvider(nil) })
	SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, []PlatformInferenceProviderInfo{{ProviderName: "platform-embed", DisplayName: "Platform Embed", Model: "bge-m3", Protocol: "OpenAI", Vendor: "acme", Source: "platform"}})
	t.Cleanup(func() { SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, nil) })
	withProxy(t, "http://127.0.0.1:1")

	cfg := NewEmbeddingService().DefaultConfig()
	if cfg.Source != "platform" || cfg.ProviderName != "platform-embed" || cfg.Model != "bge-m3" || cfg.Protocol != "openai" {
		t.Fatalf("catalog fallback config=%+v", cfg)
	}
	if cfg.BaseURL != "" || cfg.APIKey != "" || cfg.RequestDimensions != 0 || cfg.Dimension != 1024 || cfg.AllowFallback {
		t.Fatalf("catalog fallback should clear direct fields and keep 1024 dimension: %+v", cfg)
	}
}

func TestDefaultEmbeddingConfigKeepsMerchantOverrideOverPlatformCatalog(t *testing.T) {
	SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, []PlatformInferenceProviderInfo{{ProviderName: "platform-embed", Model: "platform-model", Protocol: "openai"}})
	t.Cleanup(func() { SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, nil) })
	SetEmbeddingOverrideProvider(func(context.Context) string {
		return `{"enabled":true,"base_url":"https://merchant.example/v1","api_key":"sk-own","model":"own-model","protocol":"openai"}`
	})
	t.Cleanup(func() { SetEmbeddingOverrideProvider(nil) })
	withProxy(t, "http://127.0.0.1:1")

	cfg := NewEmbeddingService().DefaultConfig()
	if cfg.Source == "platform" || cfg.ProviderName == "platform-embed" {
		t.Fatalf("merchant override should win over platform catalog: %+v", cfg)
	}
	if cfg.BaseURL != "https://merchant.example/v1" || cfg.APIKey != "sk-own" || cfg.Model != "own-model" {
		t.Fatalf("merchant direct config not applied: %+v", cfg)
	}
}

func TestDefaultEmbeddingConfigOutagesPlatformCatalogBeforeLegacyDefault(t *testing.T) {
	SetEmbeddingOverrideProvider(nil)
	t.Cleanup(func() { SetEmbeddingOverrideProvider(nil) })
	SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, []PlatformInferenceProviderInfo{{ProviderName: "catalog-provider", Model: "catalog-model", Protocol: "openai"}})
	t.Cleanup(func() { SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, nil) })
	SetEmbeddingOverrideProvider(func(context.Context) string {
		return `{"enabled":true,"source":"platform","provider_name":"override-provider","model":"override-model","protocol":"openai"}`
	})
	withProxy(t, "http://127.0.0.1:1")

	cfg := NewEmbeddingService().DefaultConfig()
	if cfg.Source != "platform" || cfg.ProviderName != "override-provider" || cfg.Model != "override-model" {
		t.Fatalf("explicit platform override would not be replaced by catalog: %+v", cfg)
	}
}

func TestEmbeddingUsesPlatformCatalogInferencePath(t *testing.T) {
	var gotPath, gotProvider string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotProvider = r.URL.Query().Get("provider")
		vec := make([]float32, 1024)
		vec[0] = 1
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"object": "list",
			"data":   []map[string]interface{}{{"object": "embedding", "index": 0, "embedding": vec}},
			"model":  "bge-m3",
		})
	}))
	defer srv.Close()
	withProxy(t, srv.URL)
	SetEmbeddingOverrideProvider(nil)
	t.Cleanup(func() { SetEmbeddingOverrideProvider(nil) })
	SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, []PlatformInferenceProviderInfo{{ProviderName: "catalog-embed", Model: "bge-m3", Protocol: "openai"}})
	t.Cleanup(func() { SetPlatformInferenceCatalog(PlatformCatalogCapabilityEmbedding, nil) })

	vecs, err := NewEmbeddingService().Embed(context.Background(), nil, []string{"hello"})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != 1 || len(vecs[0]) != 1024 {
		t.Fatalf("vectors=%d", len(vecs))
	}
	if gotPath != "/llm-api/v1/embeddings" || gotProvider != "catalog-embed" {
		t.Fatalf("path=%q provider=%q", gotPath, gotProvider)
	}
}
