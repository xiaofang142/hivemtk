package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestGlobalEmbeddingServiceUsesTenantOverrideFromContext(t *testing.T) {
	resetEmbeddingTenantOverrideSeams(t)

	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var req embeddingRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.Model != "merchant-embedding-model" {
			t.Errorf("model = %q, want merchant-embedding-model", req.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2,0.3]}],"model":"merchant-embedding-model","usage":{"prompt_tokens":2,"total_tokens":2}}`))
	}))
	defer server.Close()

	payload, err := json.Marshal(map[string]any{
		"enabled":  true,
		"base_url": server.URL + "/v1",
		"api_key":  "tenant-embedding-key",
		"model":    "merchant-embedding-model",
		"protocol": "openai",
	})
	if err != nil {
		t.Fatal(err)
	}
	SetEmbeddingTenantOverrideProvider(func(_ context.Context, tenantID uint) string {
		if tenantID == tenant.DefaultTenantID {
			return string(payload)
		}
		return ""
	})

	ctx := tenant.WithTenantID(context.Background(), tenant.DefaultTenantID)
	svc := NewEmbeddingService()
	vec, err := svc.EmbedOne(ctx, svc.DefaultConfig(), "hello")
	if err != nil {
		t.Fatalf("EmbedOne failed: %v", err)
	}
	if len(vec) != 3 || vec[0] != float32(0.1) {
		t.Fatalf("unexpected embedding: %v", vec)
	}
	if hits != 1 {
		t.Fatalf("tenant embedding endpoint hits = %d, want 1", hits)
	}
}
