package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
)

func setupPlatformInferenceCatalogTest(t *testing.T, handler http.HandlerFunc) (map[string][]model.PlatformInferenceProvider, func()) {
	t.Helper()
	originalPlatformCfg := config.PlatformCfg
	t.Setenv("PLATFORM_ENABLED", "true")
	t.Setenv("PLATFORM_MERCHANT_KEY", "MK-TEST")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	config.PlatformCfg = &config.PlatformConfig{APIURL: srv.URL, Secret: "secret"}

	originalReplace := replacePlatformInferenceProviders
	originalList := listPlatformInferenceProviders
	var mu sync.Mutex
	calls := make(map[string][]model.PlatformInferenceProvider)
	replacePlatformInferenceProviders = func(ctx context.Context, capability string, rows []model.PlatformInferenceProvider) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		copied := make([]model.PlatformInferenceProvider, len(rows))
		copy(copied, rows)
		calls[capability] = copied
		return len(copied), nil
	}
	listPlatformInferenceProviders = func(ctx context.Context, capability string) ([]model.PlatformInferenceProvider, error) {
		mu.Lock()
		defer mu.Unlock()
		copied := make([]model.PlatformInferenceProvider, len(calls[capability]))
		copy(copied, calls[capability])
		return copied, nil
	}

	cleanup := func() {
		replacePlatformInferenceProviders = originalReplace
		listPlatformInferenceProviders = originalList
		config.PlatformCfg = originalPlatformCfg
		srv.Close()
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, nil)
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	}
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, nil)
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	return calls, cleanup
}

func TestSyncPlatformInferenceCatalogsStoresAndCachesRows(t *testing.T) {
	calls, cleanup := setupPlatformInferenceCatalogTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/merchant-api/llm/embedding-providers":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[{"provider_name":"emb-a","display_name":"Emb A","model":"bge-m3","protocol":"OpenAI","vendor":"acme","source":"platform"},{"provider_name":"emb-a","model":"duplicate"},{"provider_name":"","model":"missing-name"}]}}`))
		case "/merchant-api/llm/rerank-providers":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[{"provider_name":"rerank-a","display_name":"Rerank A","model":"local-rerank","protocol":"TEI","vendor":"acme"}]}}`))
		default:
			http.NotFound(w, r)
		}
	})
	defer cleanup()

	embeddingCount, rerankCount, err := SyncPlatformInferenceCatalogs(context.Background())
	if err != nil {
		t.Fatalf("SyncPlatformInferenceCatalogs: %v", err)
	}
	if embeddingCount != 1 || rerankCount != 1 {
		t.Fatalf("counts embedding=%d rerank=%d", embeddingCount, rerankCount)
	}
	embeddingRows := calls[llm.PlatformCatalogCapabilityEmbedding]
	if len(embeddingRows) != 1 || embeddingRows[0].ProviderName != "emb-a" || embeddingRows[0].Model != "bge-m3" || embeddingRows[0].Protocol != "openai" || embeddingRows[0].DisplayName != "Emb A" || embeddingRows[0].Vendor != "acme" || embeddingRows[0].Source != model.LLMSourcePlatform {
		t.Fatalf("embedding rows=%+v", embeddingRows)
	}
	rerankRows := calls[llm.PlatformCatalogCapabilityRerank]
	if len(rerankRows) != 1 || rerankRows[0].ProviderName != "rerank-a" || rerankRows[0].Protocol != "tei" || rerankRows[0].Source != model.LLMSourcePlatform {
		t.Fatalf("rerank rows=%+v", rerankRows)
	}
	info, ok := llm.FirstPlatformInferenceProvider(llm.PlatformCatalogCapabilityEmbedding)
	if !ok || info.ProviderName != "emb-a" || info.Model != "bge-m3" || info.Protocol != "openai" {
		t.Fatalf("embedding cache=%+v ok=%v", info, ok)
	}
	info, ok = llm.FirstPlatformInferenceProvider(llm.PlatformCatalogCapabilityRerank)
	if !ok || info.ProviderName != "rerank-a" || info.Model != "local-rerank" || info.Protocol != "tei" {
		t.Fatalf("rerank cache=%+v ok=%v", info, ok)
	}
}

func TestSyncPlatformInferenceCatalogsPreservesCatalogOnFetchFailure(t *testing.T) {
	calls, cleanup := setupPlatformInferenceCatalogTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/merchant-api/llm/embedding-providers" {
			http.Error(w, "upstream failed", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[]}}`))
	})
	defer cleanup()
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, []llm.PlatformInferenceProviderInfo{{ProviderName: "emb-old", Model: "bge-m3"}})
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, []llm.PlatformInferenceProviderInfo{{ProviderName: "rerank-old", Model: "local-rerank"}})

	_, rerankCount, err := SyncPlatformInferenceCatalogs(context.Background())
	if err == nil {
		t.Fatal("expected fetch error")
	}
	if rerankCount != 0 {
		t.Fatalf("rerankCount=%d", rerankCount)
	}
	if _, ok := calls[llm.PlatformCatalogCapabilityEmbedding]; ok {
		t.Fatalf("embedding replace should not run on fetch failure: %+v", calls[llm.PlatformCatalogCapabilityEmbedding])
	}
	if got := llm.PlatformEmbeddingCatalog(); len(got) != 1 || got[0].ProviderName != "emb-old" {
		t.Fatalf("embedding cache should be preserved: %+v", got)
	}
	if got := llm.PlatformRerankCatalog(); len(got) != 0 {
		t.Fatalf("rerank cache should be cleared by empty success: %+v", got)
	}
}

func TestSyncPlatformInferenceCatalogsEmptyResultClearsRowsAndCache(t *testing.T) {
	calls, cleanup := setupPlatformInferenceCatalogTest(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[]}}`))
	})
	defer cleanup()
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, []llm.PlatformInferenceProviderInfo{{ProviderName: "emb-old", Model: "bge-m3"}})
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, []llm.PlatformInferenceProviderInfo{{ProviderName: "rerank-old", Model: "local-rerank"}})

	embeddingCount, rerankCount, err := SyncPlatformInferenceCatalogs(context.Background())
	if err != nil {
		t.Fatalf("SyncPlatformInferenceCatalogs: %v", err)
	}
	if embeddingCount != 0 || rerankCount != 0 {
		t.Fatalf("counts embedding=%d rerank=%d", embeddingCount, rerankCount)
	}
	if rows, ok := calls[llm.PlatformCatalogCapabilityEmbedding]; !ok || len(rows) != 0 {
		t.Fatalf("embedding replace not called with empty rows: %+v", calls)
	}
	if rows, ok := calls[llm.PlatformCatalogCapabilityRerank]; !ok || len(rows) != 0 {
		t.Fatalf("rerank replace not called with empty rows: %+v", calls)
	}
	if len(llm.PlatformEmbeddingCatalog()) != 0 || len(llm.PlatformRerankCatalog()) != 0 {
		t.Fatal("caches should be cleared after empty success")
	}
}

func TestLoadPlatformInferenceCatalogsFromDB(t *testing.T) {
	originalList := listPlatformInferenceProviders
	originalReplace := replacePlatformInferenceProviders
	t.Cleanup(func() {
		listPlatformInferenceProviders = originalList
		replacePlatformInferenceProviders = originalReplace
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, nil)
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	})
	listPlatformInferenceProviders = func(ctx context.Context, capability string) ([]model.PlatformInferenceProvider, error) {
		switch capability {
		case llm.PlatformCatalogCapabilityEmbedding:
			return []model.PlatformInferenceProvider{{Capability: capability, ProviderName: "emb-db", Model: "bge-m3", Protocol: "openai", DisplayName: "Emb DB", Vendor: "acme", Source: model.LLMSourcePlatform}}, nil
		case llm.PlatformCatalogCapabilityRerank:
			return nil, errors.New("rerank read failed")
		default:
			return nil, nil
		}
	}
	if err := LoadPlatformInferenceCatalogsFromDB(); err == nil {
		t.Fatal("expected rerank read error")
	}
	got := llm.PlatformEmbeddingCatalog()
	if len(got) != 1 || got[0].ProviderName != "emb-db" || got[0].Model != "bge-m3" {
		t.Fatalf("embedding cache=%+v", got)
	}
}

func TestSyncPlatformInferenceCatalogsDisabledSkipsEgress(t *testing.T) {
	originalPlatformCfg := config.PlatformCfg
	t.Setenv("PLATFORM_ENABLED", "false")
	config.PlatformCfg = &config.PlatformConfig{APIURL: "http://127.0.0.1:1", Secret: "secret"}
	t.Cleanup(func() { config.PlatformCfg = originalPlatformCfg })
	originalReplace := replacePlatformInferenceProviders
	replacePlatformInferenceProviders = func(ctx context.Context, capability string, rows []model.PlatformInferenceProvider) (int, error) {
		t.Fatalf("replace should not be called when platform disabled")
		return 0, nil
	}
	t.Cleanup(func() { replacePlatformInferenceProviders = originalReplace })

	embeddingCount, rerankCount, err := SyncPlatformInferenceCatalogs(context.Background())
	if err != nil {
		t.Fatalf("SyncPlatformInferenceCatalogs: %v", err)
	}
	if embeddingCount != 0 || rerankCount != 0 {
		t.Fatalf("counts embedding=%d rerank=%d", embeddingCount, rerankCount)
	}
}
