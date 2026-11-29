package rag_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
)

// recordingLLM 是 llmRunner 的 stub：记录真正拼给模型的提示词。
type recordingLLM struct {
	mu      sync.Mutex
	prompts []string
	answer  string
	err     error
}

func (m *recordingLLM) Generate(ctx context.Context, config *llm.LLMConfig, prompt string) (string, error) {
	m.mu.Lock()
	m.prompts = append(m.prompts, prompt)
	m.mu.Unlock()
	if m.err != nil {
		return "", m.err
	}
	return m.answer, nil
}

func (m *recordingLLM) GenerateStructured(ctx context.Context, config *llm.LLMConfig, prompt string, responseSchema any) (any, error) {
	return map[string]any{}, nil
}

func (m *recordingLLM) ValidateConfig(config *llm.LLMConfig) error {
	if config == nil {
		return errors.New("config is required")
	}
	return nil
}

func (m *recordingLLM) GetDefaultConfig() *llm.LLMConfig {
	return &llm.LLMConfig{Model: "stub-model", MaxTokens: 128}
}

func (m *recordingLLM) lastPrompt() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.prompts) == 0 {
		return ""
	}
	return m.prompts[len(m.prompts)-1]
}

// TestQueryWithChunks_PromptContainsRetrievedChunk 回归 F-S073-01：
// live 端点拿到的 pgvector 召回分片必须进入提示词，而不是让模型只看到
// 「未找到相关文档。」后凭参数化知识作答。
func TestQueryWithChunks_PromptContainsRetrievedChunk(t *testing.T) {
	stub := &recordingLLM{answer: "7 天内可无理由退款"}
	svc := &RAGService{
		llmService: stub,
		ragEngine:  rag_core.NewRAGEngineWithEmbedder(nil, rag_core.NewMockEmbedder(64)),
	}

	chunks := []rag_core.Chunk{{
		ID:         "c1",
		DocumentID: "doc-42",
		Content:    "退款政策：7 天无理由退款，运费由买家承担。",
		Score:      0.91,
		Metadata:   map[string]any{"product_id": "p1", "source": "pgvector"},
	}}

	resp, err := svc.QueryWithChunks(
		context.Background(),
		"退款怎么处理？",
		chunks,
		&llm.LLMConfig{Model: "stub-model"},
		map[string]any{"productID": "p1"},
	)
	if err != nil {
		t.Fatalf("QueryWithChunks: %v", err)
	}
	if resp.Answer != "7 天内可无理由退款" {
		t.Errorf("answer=%q", resp.Answer)
	}
	if len(resp.References) != 1 || resp.References[0].DocumentID != "doc-42" {
		t.Fatalf("references 必须原样回传，got %+v", resp.References)
	}

	prompt := stub.lastPrompt()
	if !strings.Contains(prompt, "退款政策：7 天无理由退款，运费由买家承担。") {
		t.Fatalf("召回分片内容必须出现在提示词中，实际提示词:\n%s", prompt)
	}
	if strings.Contains(prompt, "未找到相关文档。") {
		t.Fatalf("提示词不应出现「未找到相关文档。」，实际:\n%s", prompt)
	}
	if !strings.Contains(prompt, "额外上下文:") || !strings.Contains(prompt, `"productID":"p1"`) {
		t.Errorf("额外上下文应包含 productID，实际提示词:\n%s", prompt)
	}
}

// TestQueryWithChunks_EmptyChunksFailClosed 无召回时必须拒绝生成答案。
func TestQueryWithChunks_EmptyChunksFailClosed(t *testing.T) {
	stub := &recordingLLM{answer: "不应发生"}
	svc := &RAGService{
		llmService: stub,
		ragEngine:  rag_core.NewRAGEngineWithEmbedder(nil, rag_core.NewMockEmbedder(64)),
	}

	if _, err := svc.QueryWithChunks(context.Background(), "q", nil, &llm.LLMConfig{Model: "stub-model"}, nil); err == nil {
		t.Fatal("空召回必须返回错误（fail closed）")
	}
	if len(stub.prompts) != 0 {
		t.Fatalf("空召回时不得调用 LLM，got %d calls", len(stub.prompts))
	}
}

// TestQuery_DoesNotMutateSharedEngineConfig 回归 F-S073-02：
// 每个请求的 RAGConfig 只作用于本次检索，不得写入进程单例引擎。
func TestQuery_DoesNotMutateSharedEngineConfig(t *testing.T) {
	stub := &recordingLLM{answer: "ok"}
	engine := rag_core.NewRAGEngineWithEmbedder(nil, rag_core.NewMockEmbedder(64))
	svc := &RAGService{llmService: stub, ragEngine: engine}

	before := engine.GetConfig()

	_, err := svc.Query(context.Background(), &QueryRequest{
		Query: "问题",
		RAGConfig: &rag_core.RAGConfig{
			ChunkSize:           128,
			ChunkOverlap:        8,
			MaxChunksToRetrieve: 1,
			SimilarityThreshold: 0.99,
			VectorDimension:     64,
		},
		LLMConfig: &llm.LLMConfig{Model: "stub-model"},
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	after := engine.GetConfig()
	if after.MaxChunksToRetrieve != before.MaxChunksToRetrieve ||
		after.SimilarityThreshold != before.SimilarityThreshold ||
		after.ChunkSize != before.ChunkSize {
		t.Fatalf("per-request RAGConfig 不应写入共享引擎: before=%+v after=%+v", before, after)
	}
}

// TestQuery_ConcurrentDistinctTopK_NoBleed 是 F-S073-02 的并发回归：
// 多个请求以 TopK=0 + 各自的 RAGConfig.MaxChunksToRetrieve 并发查询，
// 每个请求必须拿到自己配置的条数；旧实现由最后一个 UpdateConfig 决定。
func TestQuery_ConcurrentDistinctTopK_NoBleed(t *testing.T) {
	const docCount = 12

	ctx := context.Background()
	engine := rag_core.NewRAGEngineWithEmbedder(nil, rag_core.NewMockEmbedder(64))
	docs := make([]rag_core.Document, 0, docCount)
	for i := 0; i < docCount; i++ {
		// 相同文本 → MockEmbedder 产出相同向量 → 相似度恒为 1.0，
		// 结果条数只由每次调用的 topK 决定，便于断言串扰。
		docs = append(docs, rag_core.Document{
			ID:      fmt.Sprintf("doc-%02d", i),
			Content: "退款政策：7 天无理由退款。",
		})
	}
	if err := engine.AddDocuments(ctx, docs); err != nil {
		t.Fatalf("seed docs: %v", err)
	}

	stub := &recordingLLM{answer: "ok"}
	svc := &RAGService{llmService: stub, ragEngine: engine}

	var wg sync.WaitGroup
	errCh := make(chan error, docCount)
	for want := 1; want <= docCount; want++ {
		want := want
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := svc.Query(ctx, &QueryRequest{
				Query: "退款政策：7 天无理由退款。",
				TopK:  0,
				RAGConfig: &rag_core.RAGConfig{
					ChunkSize:           512,
					ChunkOverlap:        50,
					MaxChunksToRetrieve: want,
					SimilarityThreshold: 0,
					VectorDimension:     64,
				},
				LLMConfig: &llm.LLMConfig{Model: "stub-model"},
			})
			if err != nil {
				errCh <- fmt.Errorf("topK=%d: %w", want, err)
				return
			}
			if len(resp.References) != want {
				errCh <- fmt.Errorf("topK=%d 的请求拿到 %d 条，发生跨请求 topK/threshold 串扰", want, len(resp.References))
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}
