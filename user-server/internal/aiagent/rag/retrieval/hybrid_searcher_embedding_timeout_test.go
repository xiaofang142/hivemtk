package ragretrieval

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
)

// TestHybridSearcher_EmbedQueryCapsTimeout 回归 2026-11-28 真实消息：
// 云端 embedding 冷启动/不可用时，查询向量化沿用了 60s 的批量入库超时，
// 一次检索把 AI 总预算吃光，客户消息拿不到回复。查询向量化是“可降级”步骤，
// 必须用短超时快速失败，让检索退到关键词 + 后续 AI 回复继续。
type TestEmbeddingConfigRecorder struct {
	seen *llm.EmbeddingConfig
}

func (f *TestEmbeddingConfigRecorder) Embed(ctx context.Context, cfg *llm.EmbeddingConfig, texts []string) ([][]float32, error) {
	return nil, errors.New("not used")
}
func (f *TestEmbeddingConfigRecorder) EmbedOne(ctx context.Context, cfg *llm.EmbeddingConfig, text string) ([]float32, error) {
	f.seen = cfg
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
}
