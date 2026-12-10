package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmbeddingPlatformSourceRoutesToProxy(t *testing.T) {
	var gotPath, gotProvider, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotProvider = r.URL.Query().Get("provider")
		gotAuth = r.Header.Get("Authorization")
		vec := make([]float32, 1024)
		vec[0] = 1
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"object": "list",
			"data": []map[string]interface{}{
				{"object": "embedding", "index": 0, "embedding": vec},
			},
			"model": "bge-large-zh-v1.5",
		})
	}))
	defer srv.Close()
	withProxy(t, srv.URL)

	cfg := &EmbeddingConfig{
		Source:         "platform",
		ProviderName:   "websitetool-embed",
		Model:          "bge-large-zh-v1.5",
		Protocol:       "openai",
		Dimension:      1024,
		RequestTimeout: 5,
		MaxRetries:     1,
	}
	service := NewEmbeddingServiceWithConfig(cfg)
	vecs, err := service.Embed(context.Background(), nil, []string{"hello"})
	if err != nil {
		t.Fatalf("平台代理 embedding 应成功: %v", err)
	}
	if len(vecs) != 1 || len(vecs[0]) != 1024 || vecs[0][0] != 1 {
		t.Fatalf("向量形状不对: count=%d", len(vecs))
	}
	if gotPath != "/llm-api/v1/embeddings" {
		t.Fatalf("应走平台推理代理 embeddings 路径，实际 %s", gotPath)
	}
	if gotProvider != "websitetool-embed" {
		t.Fatalf("provider 查询参数不对: %s", gotProvider)
	}
	if gotAuth != "Bearer MK-TEST" {
		t.Fatalf("应携带商户鉴权头，实际 %q", gotAuth)
	}
	if service.DefaultConfig().Source != "platform" || service.DefaultConfig().ProviderName != "websitetool-embed" {
		t.Fatalf("默认配置未保留平台来源: %+v", service.DefaultConfig())
	}
}
