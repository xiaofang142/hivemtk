package service

import (
	"context"
	"errors"
	"fmt"
	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
	rag_service "hivemtk-user/internal/aiagent/rag/service"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"strconv"
)

// AddKnowledgeBaseDocument 添加知识库文档
func (s *RagConfigService) AddKnowledgeBaseDocument(ctx context.Context, productID string, doc rag_core.Document) error {
	product, err := s.repo.GetRagProductByID(ctx, productID)
	if err != nil {
		return fmt.Errorf("failed to get rag product: %w", err)
	}
	if product == nil {
		return errors.New("rag product not found")
	}

	chunks, err := s.documentProcessor.ProcessDocument(ctx, doc)
	if err != nil {
		return fmt.Errorf("failed to process document: %w", err)
	}

	texts := make([]string, len(chunks))
	metadatas := make([]map[string]any, len(chunks))

	for i, chunk := range chunks {
		texts[i] = chunk.Content
		metadatas[i] = map[string]any{
			"document_id": chunk.DocumentID,
			"chunk_id":    chunk.ID,
			"product_id":  productID,
		}
	}

	err = s.vectorProcessor.ProcessAndStore(ctx, texts, metadatas)
	if err != nil {
		return fmt.Errorf("failed to store document vectors: %w", err)
	}

	return nil
}

// QueryKnowledgeBase 查询知识库
//
// 直接走 pgvector + TEI bge-m3 向量检索。
// 这样 RAG 召回与 RAG 产品实际写入的 knowledge_chunks 数据保持一致；
// 答案基于同一份召回分片生成，不再经过装配时为空的内存引擎（F-S073-01）。
func (s *RagConfigService) QueryKnowledgeBase(ctx context.Context, productID, query string, topK int) (*rag_service.QueryResponse, error) {
	return s.queryKnowledgeBase(ctx, productID, query, topK, nil)
}

// queryKnowledgeBase 是 QueryKnowledgeBase 的实现；extraContext 会合并进提示词的
// 「额外上下文」（/rag-config/process-message 用它带上 platform/accountID）。
func (s *RagConfigService) queryKnowledgeBase(ctx context.Context, productID, query string, topK int, extraContext map[string]any) (*rag_service.QueryResponse, error) {
	product, err := s.repo.GetRagProductByID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("failed to get rag product: %w", err)
	}
	if product == nil {
		return nil, errors.New("rag product not found")
	}
	if topK <= 0 {
		topK = DefaultTopK()
	}
	// 单次召回条数上限：top_k 来自请求体，不设上限会把整库塞进向量检索与
	// 提示词（S073 P2 unbounded topK）。
	if topK > rag_core.MaxTopK {
		topK = rag_core.MaxTopK
	}

	references, maxScore := s.searchProductReferences(ctx, product, productID, query, topK)

	answer := ""
	if len(references) > 0 {
		if generated := s.answerFromReferences(ctx, product, productID, query, references, extraContext); generated != "" {
			answer = generated
		} else {
			answer = "根据知识库：\n" + references[0].Content
		}
	} else {
		answer = "未在知识库中检索到相关内容"
	}

	return &rag_service.QueryResponse{
		Answer:     answer,
		References: references,
		Metadata: map[string]any{
			"product_id":   productID,
			"product_name": product.Name,
			"query":        query,
			"top_k":        topK,
			"source_count": len(references),
			"max_score":    maxScore,
			"vector_path":  "pgvector+bge-m3",
		},
		ExecTime: 0,
	}, nil
}

// searchProductReferences 通过 pgvector 召回产品分片（与知识库搜索同一路径）。
// 向量检索失败时按既有 fail-soft 语义记录日志并返回空召回，由调用方给出
// 「未在知识库中检索到相关内容」，不凭空生成答案。
func (s *RagConfigService) searchProductReferences(ctx context.Context, product *model.RagProduct, productID, query string, topK int) ([]rag_core.Chunk, float64) {
	productNumericID := productID

	var merchantChunks []MerchantRAGChunk
	var vecErr error
	// F-S069-02 / T-P0-0013：per-KB 基址是租户可写面；非默认租户必须走
	// urlguard 配置期+拨号期双重校验（默认租户=平台运营方，保留本机/内网形态）。
	tenantControlled := product.TenantID != tenant.DefaultTenantID
	tenantEmbSvc, hasTenantEmb := llm.TenantEmbeddingService(ctx, product.TenantID)
	tenantRerankCfg := ragretrieval.TenantRerankConfig(ctx, product.TenantID)
	useProductEmbedding := product.EmbeddingProviderConfig.ProviderRef != model.RagProviderRefTenant && product.EmbeddingProviderConfig.BaseURL != ""
	useProductRerank := product.RerankProviderConfig.ProviderRef != model.RagProviderRefTenant && product.RerankProviderConfig.BaseURL != "" && product.RerankProviderConfig.Enabled
	if useProductEmbedding || useProductRerank || hasTenantEmb || tenantRerankCfg != nil {
		embClient := llm.NewEmbeddingService()
		if hasTenantEmb {
			embClient = tenantEmbSvc
		}
		if useProductEmbedding {
			dim := product.EmbeddingProviderConfig.Dimension
			if dim == 0 {
				dim = EmbeddingDim()
			}
			embClient = llm.NewEmbeddingServiceWithConfig(&llm.EmbeddingConfig{
				APIType:          "openai",
				BaseURL:          product.EmbeddingProviderConfig.BaseURL,
				Model:            product.EmbeddingProviderConfig.Model,
				APIKey:           product.EmbeddingProviderConfig.APIKey,
				Dimension:        dim,
				AllowFallback:    false,
				RequestTimeout:   DefaultRequestTimeoutSeconds(),
				MaxRetries:       2,
				TenantControlled: tenantControlled,
			})
		}
		var reranker ragretrieval.RerankerInterface
		if useProductRerank {
			reranker = ragretrieval.NewLocalRerankerWithConfig(&ragretrieval.RerankConfig{
				BaseURL: product.RerankProviderConfig.BaseURL,
				Model:   product.RerankProviderConfig.Model,
				APIKey:  product.RerankProviderConfig.APIKey,
				Enabled: true,
				// Protocol 为空时由 NormalizeRerankConfig 按 base 特征推断
				// （InferRerankProtocol），复用全局配置的自愈逻辑
				Protocol:         product.RerankProviderConfig.Protocol,
				Timeout:          30,
				MaxRetries:       2,
				TenantControlled: tenantControlled,
			})
		} else if tenantRerankCfg != nil {
			reranker = ragretrieval.NewLocalRerankerWithConfig(tenantRerankCfg)
		} else if hasTenantEmb && !useProductEmbedding {
			if rc := ragretrieval.DefaultRerankConfig(); rc != nil && rc.Enabled {
				reranker = ragretrieval.NewLocalReranker()
			}
		}
		merchantChunks, vecErr = s.ragSearcher.SearchIndexWithConfig(ctx, productNumericID, query, topK, embClient, reranker)
	} else {
		merchantChunks, vecErr = s.ragSearcher.SearchIndex(ctx, productNumericID, query, topK, nil)
	}
	if vecErr != nil {
		logger.Errorf("[QueryKnowledgeBase] vector search failed: %v", vecErr)
	}

	references := make([]rag_core.Chunk, 0, len(merchantChunks))
	var maxScore float64
	for _, mc := range merchantChunks {
		references = append(references, rag_core.Chunk{
			ID:         strconv.FormatUint(mc.ID, 10),
			DocumentID: strconv.FormatUint(mc.DocumentID, 10),
			Content:    mc.Content,
			Score:      mc.Score,
			Metadata: map[string]any{
				"product_id": productID,
				"source":     "pgvector",
			},
		})
		if mc.Score > maxScore {
			maxScore = mc.Score
		}
	}

	return references, maxScore
}

// answerFromReferences 用已召回的 references 构造提示词并调用产品 LLM。
// 返回空串表示 LLM 未配置或调用失败，由调用方走 chunk 摘要兜底。
func (s *RagConfigService) answerFromReferences(ctx context.Context, product *model.RagProduct, productID, query string, references []rag_core.Chunk, extraContext map[string]any) string {
	if product == nil || s.ragService == nil || !s.llmServiceConfigured(product) {
		return ""
	}

	llmConfig := &llm.LLMConfig{
		APIKey:           product.LLMProviderConfig.APIKey,
		BaseURL:          product.LLMProviderConfig.BaseURL,
		APIType:          product.LLMProviderConfig.APIType,
		Model:            product.LLMProviderConfig.Model,
		MaxRetries:       product.LLMProviderConfig.MaxRetries,
		RequestTimeout:   product.LLMProviderConfig.RequestTimeout,
		Temperature:      product.Temperature,
		MaxTokens:        product.MaxTokens,
		TopP:             product.TopP,
		FrequencyPenalty: product.FrequencyPenalty,
		PresencePenalty:  product.PresencePenalty,
		ResponseFormat:   product.ResponseFormat,
		SystemPrompt:     product.SystemPrompt,
	}
	if ref := product.LLMProviderConfig.ProviderRef; ref != "" {
		provider := llm.GetGlobalDispatcher().GetProvider(ref)
		if provider == nil || !provider.Enabled || !llm.ProviderVisibleToTenant(provider.TenantID, product.TenantID) {
			logger.Errorf("[QueryKnowledgeBase] LLM 配置引用不可用: %s", ref)
			return ""
		}
		llmConfig.APIKey = provider.APIKey
		llmConfig.BaseURL = provider.BaseURL
		llmConfig.APIType = provider.APIType
		llmConfig.Model = provider.Model
	}

	contextData := map[string]any{"productID": productID}
	for k, v := range extraContext {
		contextData[k] = v
	}

	resp, err := s.ragService.QueryWithChunks(ctx, query, references, llmConfig, contextData)
	if err != nil {
		logger.Errorf("[QueryKnowledgeBase] LLM 调用失败: %v,使用 chunk 摘要兜底", err)
		return ""
	}
	if resp == nil || resp.Answer == "" {
		return ""
	}

	return resp.Answer
}
