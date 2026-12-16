package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/config"
)

func TestModuleClientInferenceProviderCatalogs(t *testing.T) {
	var embeddingPath, rerankPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/merchant-api/llm/embedding-providers":
			embeddingPath = r.URL.Path
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[{"provider_name":"emb-a","display_name":"Emb A","model":"bge-m3","protocol":"openai","vendor":"acme","source":"platform"}]}}`))
		case "/merchant-api/llm/rerank-providers":
			rerankPath = r.URL.Path
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"list":[{"provider_name":"rerank-a","display_name":"Rerank A","model":"local-rerank","protocol":"tei","vendor":"acme","source":"platform"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	withPlatformConfig(t, &config.PlatformConfig{APIURL: srv.URL, Secret: "secret"})
	t.Setenv("PLATFORM_MERCHANT_KEY", "MK-TC")

	client := NewModuleClient()
	embeddingRows, err := client.EmbeddingProviders(context.Background())
	if err != nil {
		t.Fatalf("EmbeddingProviders: %v", err)
	}
	if embeddingPath != "/merchant-api/llm/embedding-providers" {
		t.Fatalf("embedding path=%q", embeddingPath)
	}
	if len(embeddingRows) != 1 || embeddingRows[0].ProviderName != "emb-a" || embeddingRows[0].Model != "bge-m3" || embeddingRows[0].Protocol != "openai" || embeddingRows[0].Source != "platform" {
		t.Fatalf("embedding rows=%+v", embeddingRows)
	}

	rerankRows, err := client.RerankProviders(context.Background())
	if err != nil {
		t.Fatalf("RerankProviders: %v", err)
	}
	if rerankPath != "/merchant-api/llm/rerank-providers" {
		t.Fatalf("rerank path=%q", rerankPath)
	}
	if len(rerankRows) != 1 || rerankRows[0].ProviderName != "rerank-a" || rerankRows[0].Model != "local-rerank" || rerankRows[0].Protocol != "tei" {
		t.Fatalf("rerank rows=%+v", rerankRows)
	}
}
