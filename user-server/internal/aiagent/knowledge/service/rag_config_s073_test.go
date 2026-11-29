package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
	rag_service "hivemtk-user/internal/aiagent/rag/service"
	"hivemtk-user/internal/model"
)

// stubRAGQuery 记录 QueryWithChunks 收到的召回分片，用于断言 pgvector references
// 确实进入了答案生成（而不是被重新丢进一个空的内存引擎）。
type stubRAGQuery struct {
	calls   int
	query   string
	chunks  []rag_core.Chunk
	llmCfg  *llm.LLMConfig
	ctxData map[string]any
	answer  string
}

func (s *stubRAGQuery) QueryWithChunks(ctx context.Context, query string, chunks []rag_core.Chunk, llmConfig *llm.LLMConfig, contextData map[string]any) (*rag_service.QueryResponse, error) {
	s.calls++
	s.query = query
	s.chunks = chunks
	s.llmCfg = llmConfig
	s.ctxData = contextData
	return &rag_service.QueryResponse{Answer: s.answer, References: chunks}, nil
}

// TestAnswerFromReferences_ForwardsPgvectorChunks 回归 F-S073-01：
// 答案生成必须使用 pgvector 召回分片（同一份 references），而不是空引擎。
func TestAnswerFromReferences_ForwardsPgvectorChunks(t *testing.T) {
	stub := &stubRAGQuery{answer: "7 天内可无理由退款。"}
	svc := &RagConfigService{ragService: stub}

	product := &model.RagProduct{
		ID: "prod-1",
		LLMProviderConfig: model.LLMProviderConfig{
			BaseURL: "http://127.0.0.1:8207",
			Model:   "mtk-llm",
		},
	}
	// 模拟 pgvector 召回：文档名 + 正文都应原样传给问答层。
	refs := []rag_core.Chunk{{
		ID:         "c1",
		DocumentID: "doc-1",
		Content:    "退款政策：7 天无理由退款，运费由买家承担。",
		Score:      0.93,
		Metadata:   map[string]any{"source": "pgvector", "product_id": "prod-1"},
	}}

	got := svc.answerFromReferences(
		context.Background(), product, "prod-1", "退款怎么处理？", refs,
		map[string]any{"platform": "douyin", "accountID": "acc-9"},
	)
	if got != "7 天内可无理由退款。" {
		t.Errorf("answer=%q", got)
	}
	if stub.calls != 1 {
		t.Fatalf("QueryWithChunks 调用次数=%d，want 1", stub.calls)
	}
	if stub.query != "退款怎么处理？" {
		t.Errorf("query=%q", stub.query)
	}
	if len(stub.chunks) != 1 || stub.chunks[0].Content != refs[0].Content || stub.chunks[0].DocumentID != "doc-1" {
		t.Fatalf("pgvector 召回分片必须原样进入问答层，got %+v", stub.chunks)
	}
	if stub.ctxData["productID"] != "prod-1" {
		t.Errorf("额外上下文缺少 productID: %+v", stub.ctxData)
	}
	if stub.ctxData["platform"] != "douyin" || stub.ctxData["accountID"] != "acc-9" {
		t.Errorf("process-message 上下文未透传: %+v", stub.ctxData)
	}
}

// TestAnswerFromReferences_LLMNotConfigured 未配置 LLM 时不调用问答层，交由 chunk 摘要兜底。
func TestAnswerFromReferences_LLMNotConfigured(t *testing.T) {
	stub := &stubRAGQuery{answer: "不应调用"}
	svc := &RagConfigService{ragService: stub}

	product := &model.RagProduct{ID: "prod-1"}
	if got := svc.answerFromReferences(context.Background(), product, "prod-1", "q", []rag_core.Chunk{{Content: "x"}}, nil); got != "" {
		t.Errorf("LLM 未配置时应返回空串，got %q", got)
	}
	if stub.calls != 0 {
		t.Fatalf("LLM 未配置时不得调用 QueryWithChunks，got %d", stub.calls)
	}
}
