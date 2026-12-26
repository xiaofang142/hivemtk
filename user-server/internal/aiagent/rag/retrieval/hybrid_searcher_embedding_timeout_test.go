package ragretrieval

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
)

// TestHybridSearcher_EmbedQueryCapsTimeout 回归 2026-11-28 真实消息：
// 云端 embedding 冷启动/不可用时，查询向量化沿用了 60s 的批量入库超时，
// 一次检索把 AI 总预算吃光，客户消息拿不到回复。查询向量化是“可降级”步骤，
// 必须用短超时快速失败，让检索退到关键词 + 后续 AI 回复继续。
type TestEmbeddingConfigRecorder struct {
	seen *llm.EmbeddingConfig
	ctx  context.Context
}

func (f *TestEmbeddingConfigRecorder) Embed(ctx context.Context, cfg *llm.EmbeddingConfig, texts []string) ([][]float32, error) {
	return nil, errors.New("not used")
}
func (f *TestEmbeddingConfigRecorder) EmbedOne(ctx context.Context, cfg *llm.EmbeddingConfig, text string) ([]float32, error) {
	f.seen = cfg
	f.ctx = ctx
	return nil, errors.New("synthetic embedding timeout")
}
func (f *TestEmbeddingConfigRecorder) DefaultConfig() *llm.EmbeddingConfig {
	return &llm.EmbeddingConfig{RequestTimeout: 60}
}

func TestHybridSearcher_EmbedQueryCapsTimeout(t *testing.T) {
	rec := &TestEmbeddingConfigRecorder{}
	h := &HybridSearcher{embeddingClient: rec}
	_, err := h.embedQuery(context.Background(), "hello")
	if err == nil {
		t.Fatal("嵌入失败应返回错误，由上层降级关键词")
	}
	if rec.seen == nil {
		t.Fatal("EmbedOne 未被调用")
	}
	if rec.seen.RequestTimeout <= 0 || rec.seen.RequestTimeout > 10 {
		t.Fatalf("查询向量化超时应收敛到 <=10s，实际 %ds", rec.seen.RequestTimeout)
	}
	if rec.seen.MaxRetries != 1 {
		t.Fatalf("查询向量化应禁用重试退避，实际 MaxRetries=%d", rec.seen.MaxRetries)
	}
	if rec.ctx == nil {
		t.Fatal("EmbedOne 未收到上下文")
	}
	deadline, ok := rec.ctx.Deadline()
	if !ok {
		t.Fatal("查询向量化上下文应带硬超时")
	}
	if remaining := time.Until(deadline); remaining <= 0 || remaining > 10*time.Second {
		t.Fatalf("查询向量化上下文超时预算应在 (0,10s]，实际 %s", remaining)
	}
}

func TestHybridSearcher_EmbedQueryFailsFastWithoutRetry(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"1033","message":"embedding unavailable"}}`))
	}))
	defer server.Close()
	client := llm.NewEmbeddingServiceWithConfig(&llm.EmbeddingConfig{
		BaseURL:             server.URL,
		APIType:             "openai",
		Model:               "bge-large-zh-v1.5",
		Dimension:           1024,
		RequestTimeout:      60,
		MaxRetries:          5,
		AllowPrivateBaseURL: true,
	})
	searcher := &HybridSearcher{embeddingClient: client}
	started := time.Now()
	if _, err := searcher.embedQuery(context.Background(), "hello"); err == nil {
		t.Fatal("embedding 服务失败时应返回错误以降级关键词检索")
	}
	elapsed := time.Since(started)
	if got := attempts.Load(); got != 1 {
		t.Fatalf("查询向量化失败应立即降级，不应重试，实际请求 %d 次", got)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("查询向量化 5xx 应快速失败，实际耗时 %s", elapsed)
	}
}
