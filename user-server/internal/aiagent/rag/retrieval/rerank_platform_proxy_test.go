package ragretrieval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/platform"
)

func TestRerankPlatformSourceRoutesToProxy(t *testing.T) {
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

	cfg := &RerankConfig{
		Source:       "platform",
		ProviderName: "platform-rerank",
		Model:        "local-rerank",
		Protocol:     "openai",
		Enabled:      true,
		Timeout:      5,
		MaxRetries:   1,
	}
	reranker := NewLocalRerankerWithConfig(cfg)
	results, err := reranker.Rerank(context.Background(), "query", []RerankDoc{
		{ID: "a", Content: "doc a"},
		{ID: "b", Content: "doc b"},
	})
	if err != nil {
		t.Fatalf("平台代理 rerank 应成功: %v", err)
	}
	if gotPath != "/llm-api/v1/rerank" {
		t.Fatalf("应走平台推理代理 rerank 路径，实际 %s", gotPath)
	}
	if gotProvider != "platform-rerank" {
		t.Fatalf("provider 查询参数不对: %s", gotProvider)
	}
	if len(results) != 2 || results[0].ID != "b" || results[1].ID != "a" {
		t.Fatalf("重排顺序不对: %+v", results)
	}
}
