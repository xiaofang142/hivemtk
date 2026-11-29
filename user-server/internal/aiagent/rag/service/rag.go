package rag_service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
)

// llmRunner 是 RAGService 依赖的 LLM 能力子集；*llm.LLMService 实现。
// 抽成接口后单测可注入 stub 捕获真正发送给模型的提示词（S073-01 回归）。
type llmRunner interface {
	Generate(ctx context.Context, config *llm.LLMConfig, prompt string) (string, error)
	GenerateStructured(ctx context.Context, config *llm.LLMConfig, prompt string, responseSchema any) (any, error)
	ValidateConfig(config *llm.LLMConfig) error
	GetDefaultConfig() *llm.LLMConfig
}

// RAGService RAG服务
type RAGService struct {
	llmService llmRunner
	ragEngine  *rag_core.RAGEngine

	threeTier ThreeTierSearcher
}

// ThreeTierSearcher 三级检索接口（由 rag_retrieval.RAGThreeTierService 实现）；
// 接口隔离，避免 rag_service 直接依赖 rag_retrieval 包。
type ThreeTierSearcher interface {
	Search(ctx context.Context, kbID, query string, topK int) (*ThreeTierResult, error)
	Stats() ThreeTierStats
}

// ThreeTierResult 三级检索结果
type ThreeTierResult struct {
	Query     string           `json:"query"`
	Chunks    []rag_core.Chunk `json:"chunks"`
	Source    string           `json:"source"`
	Score     float64          `json:"score"`
	LatencyMs int64            `json:"latency_ms"`
	FromCache bool             `json:"from_cache"`
}

// ThreeTierStats 三级检索统计
type ThreeTierStats struct {
	L1Hits int64 `json:"l1_hits"`
	L2Hits int64 `json:"l2_hits"`
	L3Hits int64 `json:"l3_hits"`
	L4Hits int64 `json:"l4_hits"`
	Misses int64 `json:"misses"`
	Total  int64 `json:"total"`
	AvgMs  int64 `json:"avg_ms"`
}

func NewRAGService(llmService *llm.LLMService, ragEngine *rag_core.RAGEngine) *RAGService {
	return &RAGService{
		llmService: llmService,
		ragEngine:  ragEngine,
	}
}

// SetThreeTier 注入三级检索（可选）
func (r *RAGService) SetThreeTier(t ThreeTierSearcher) {
	r.threeTier = t
}

func (r *RAGService) HasThreeTier() bool {
	return r.threeTier != nil
}

func (r *RAGService) retrieve(ctx context.Context, kbID, query string, topK int) ([]rag_core.Chunk, string, error) {
	return r.retrieveWithConfig(ctx, kbID, query, topK, nil)
}

// retrieveWithConfig 按调用方提供的检索配置（可为 nil）执行检索。
//
// 三级检索失败时 **fail closed**：绝不回落到无 KB 作用域的全局引擎，
// 否则一次 ACL 拒绝 / 索引故障就会变成跨知识库（跨租户）召回（F-S073-03）。
func (r *RAGService) retrieveWithConfig(ctx context.Context, kbID, query string, topK int, cfg *rag_core.RAGConfig) ([]rag_core.Chunk, string, error) {
	if topK > rag_core.MaxTopK {
		topK = rag_core.MaxTopK
	}
	if topK < 0 {
		topK = 0
	}

	if r.threeTier != nil && kbID != "" {
		res, err := r.threeTier.Search(ctx, kbID, query, topK)
		if err != nil {
			return nil, "", fmt.Errorf("three-tier retrieval for kb %q failed: %w", kbID, err)
		}
		if res == nil {
			return nil, "", fmt.Errorf("three-tier retrieval for kb %q returned no result", kbID)
		}
		return res.Chunks, res.Source, nil
	}

	if r.ragEngine == nil {
		return nil, "", errors.New("rag engine is not configured")
	}
	chunks, err := r.ragEngine.SearchWithConfig(ctx, query, topK, cfg)
	if err != nil {
		return nil, "", err
	}
	return chunks, "engine", nil
}

// QueryRequest RAG查询请求
type QueryRequest struct {
	Query     string              `json:"query"`
	RAGConfig *rag_core.RAGConfig `json:"rag_config,omitempty"`
	LLMConfig *llm.LLMConfig      `json:"llm_config,omitempty"`
	Context   map[string]any      `json:"context,omitempty"`
	KBID      string              `json:"kb_id,omitempty"`
	TopK      int                 `json:"top_k,omitempty"`
}

// QueryResponse RAG查询响应
type QueryResponse struct {
	Answer     string           `json:"answer"`
	References []rag_core.Chunk `json:"references"`
	Metadata   map[string]any   `json:"metadata"`
	ExecTime   time.Duration    `json:"exec_time"`
}

func (r *RAGService) Query(ctx context.Context, req *QueryRequest) (*QueryResponse, error) {
	startTime := time.Now()

	llmConfig := req.LLMConfig
	if llmConfig == nil {
		llmConfig = r.llmService.GetDefaultConfig()
	}

	err := r.llmService.ValidateConfig(llmConfig)
	if err != nil {
		return nil, fmt.Errorf("invalid LLM config: %w", err)
	}

	// RAGConfig 只作为本次调用的检索参数传入，不再写入共享引擎：
	// 否则并发请求会互相改写 topK/threshold，并与引擎读写竞争（F-S073-02）。
	chunks, source, err := r.retrieveWithConfig(ctx, req.KBID, req.Query, req.TopK, req.RAGConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to search documents: %w", err)
	}

	contextStr := buildContextString(chunks)

	prompt := buildRAGPrompt(req.Query, contextStr, req.Context)

	answer, err := r.llmService.Generate(ctx, llmConfig, prompt)
	if err != nil {
		return nil, fmt.Errorf("failed to generate answer: %w", err)
	}

	response := &QueryResponse{
		Answer:     answer,
		References: chunks,
		Metadata:   make(map[string]any),
		ExecTime:   time.Since(startTime),
	}

	response.Metadata["query_time"] = response.ExecTime.Seconds()
	response.Metadata["retrieved_chunks"] = len(chunks)
	response.Metadata["llm_model"] = llmConfig.Model
	response.Metadata["retrieval_source"] = source
	if r.threeTier != nil {
		response.Metadata["retrieval_mode"] = "three_tier"
	} else {
		response.Metadata["retrieval_mode"] = "engine"
	}

	return response, nil
}

// QueryWithChunks 使用调用方已召回的 chunks 生成答案，不再访问内部 RAGEngine。
//
// 用于 live 端点（/rag-config/query、/rag-config/process-message）：召回来自 pgvector，
// 答案必须基于同一份 references 生成。此前这些端点经 Query 走装配时为空的内存引擎，
// 提示词里只有「未找到相关文档。」，模型只能凭参数化知识作答，造成假 grounding（F-S073-01）。
//
// chunks 为空时直接返回错误（fail closed），不允许在无召回的情况下生成「有依据」的答案。
func (r *RAGService) QueryWithChunks(ctx context.Context, query string, chunks []rag_core.Chunk, llmConfig *llm.LLMConfig, contextData map[string]any) (*QueryResponse, error) {
	startTime := time.Now()

	if len(chunks) == 0 {
		return nil, errors.New("no retrieved chunks: refusing to generate an ungrounded answer")
	}

	if llmConfig == nil {
		llmConfig = r.llmService.GetDefaultConfig()
	}
	// 复制一份再校验：ValidateConfig 会原地归一化字段，不应污染调用方持有的
	// 产品配置（同一 *llm.LLMConfig 可能在多个请求间复用）。
	cfg := *llmConfig
	if err := r.llmService.ValidateConfig(&cfg); err != nil {
		return nil, fmt.Errorf("invalid LLM config: %w", err)
	}

	contextStr := buildContextString(chunks)
	prompt := buildRAGPrompt(query, contextStr, contextData)

	answer, err := r.llmService.Generate(ctx, &cfg, prompt)
	if err != nil {
		return nil, fmt.Errorf("failed to generate answer: %w", err)
	}

	execTime := time.Since(startTime)
	return &QueryResponse{
		Answer:     answer,
		References: chunks,
		Metadata: map[string]any{
			"query_time":       execTime.Seconds(),
			"retrieved_chunks": len(chunks),
			"llm_model":        cfg.Model,
			"retrieval_source": "caller",
			"retrieval_mode":   "provided_chunks",
		},
		ExecTime: execTime,
	}, nil
}

func buildContextString(chunks []rag_core.Chunk) string {
	if len(chunks) == 0 {
		return "未找到相关文档。"
	}

	var contextStr string
	contextStr += "参考信息:\n"
	for i, chunk := range chunks {
		contextStr += fmt.Sprintf("[%d] 来源: %s (相似度: %.2f)\n%s\n\n",
			i+1, chunk.DocumentID, chunk.Score, chunk.Content)
	}

	return contextStr
}

func buildRAGPrompt(query, contextStr string, contextData map[string]any) string {
	prompt := fmt.Sprintf(`基于以下参考信息回答问题。如果参考信息不足以回答，请明确说明。

参考信息:
%s

问题: %s

回答:`, contextStr, query)

	if len(contextData) > 0 {
		contextJSON, _ := json.Marshal(contextData)
		prompt += fmt.Sprintf("\n\n额外上下文: %s", string(contextJSON))
	}

	return prompt
}

func (r *RAGService) AddKnowledgeBaseDocument(ctx context.Context, doc rag_core.Document) error {
	docs := []rag_core.Document{doc}
	return r.ragEngine.AddDocuments(ctx, docs)
}

func (r *RAGService) BatchAddKnowledgeBaseDocuments(ctx context.Context, docs []rag_core.Document) error {
	return r.ragEngine.AddDocuments(ctx, docs)
}

func (r *RAGService) DeleteKnowledgeBaseDocument(ctx context.Context, docID string) error {
	return r.ragEngine.DeleteDocument(ctx, docID)
}

func (r *RAGService) StructuredQuery(ctx context.Context, req *QueryRequest, responseSchema any) (any, error) {
	startTime := time.Now()

	llmConfig := req.LLMConfig
	if llmConfig == nil {
		llmConfig = r.llmService.GetDefaultConfig()
	}

	llmConfig.ResponseFormat = "json_object"

	err := r.llmService.ValidateConfig(llmConfig)
	if err != nil {
		return nil, fmt.Errorf("invalid LLM config: %w", err)
	}

	chunks, source, err := r.retrieveWithConfig(ctx, req.KBID, req.Query, req.TopK, req.RAGConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to search documents: %w", err)
	}

	contextStr := buildContextString(chunks)

	prompt := buildStructuredRAGPrompt(req.Query, contextStr, req.Context, responseSchema)

	result, err := r.llmService.GenerateStructured(ctx, llmConfig, prompt, responseSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to generate structured answer: %w", err)
	}

	metadata := make(map[string]any)
	metadata["exec_time"] = time.Since(startTime).Seconds()
	metadata["retrieved_chunks"] = len(chunks)
	metadata["llm_model"] = llmConfig.Model
	metadata["retrieval_source"] = source
	if r.threeTier != nil {
		metadata["retrieval_mode"] = "three_tier"
	} else {
		metadata["retrieval_mode"] = "engine"
	}

	if resultMap, ok := result.(map[string]any); ok {
		resultMap["_metadata"] = metadata
		result = resultMap
	}

	return result, nil
}

// ThreeTierStats 透传三级检索统计（便于 Controller 暴露）
func (r *RAGService) ThreeTierStats() (ThreeTierStats, bool) {
	if r.threeTier == nil {
		return ThreeTierStats{}, false
	}
	return r.threeTier.Stats(), true
}

func buildStructuredRAGPrompt(query, contextStr string, contextData map[string]any, schema any) string {
	schemaJSON, _ := json.Marshal(schema)

	prompt := fmt.Sprintf(`基于以下参考信息回答问题，并按照指定的JSON格式返回结果。

参考信息:
%s

问题: %s

请严格按照以下JSON Schema返回结果:
%s

回答:`, contextStr, query, string(schemaJSON))

	if len(contextData) > 0 {
		contextJSON, _ := json.Marshal(contextData)
		prompt += fmt.Sprintf("\n\n额外上下文: %s", string(contextJSON))
	}

	return prompt
}
