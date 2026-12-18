package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	knowledgerepo "hivemtk-user/internal/aiagent/knowledge/repository"
	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
	rag_service "hivemtk-user/internal/aiagent/rag/service"
	"hivemtk-user/internal/aiagent/vector"
	"hivemtk-user/internal/etl"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/urlguard"
	"strings"
	"time"
)

// ragQueryService 是 RagConfigService 需要的 RAG 问答能力子集；
// *rag_service.RAGService 实现。抽成接口便于单测注入 stub，
// 断言 pgvector 召回分片确实进入了提示词（F-S073-01 回归）。
type ragQueryService interface {
	QueryWithChunks(ctx context.Context, query string, chunks []rag_core.Chunk, llmConfig *llm.LLMConfig, contextData map[string]any) (*rag_service.QueryResponse, error)
}

// RagConfigService RAG配置服务
type RagConfigService struct {
	repo              *knowledgerepo.RagConfigRepository
	ragService        ragQueryService
	documentProcessor *etl.DocumentProcessor
	vectorProcessor   *vector.VectorProcessor
	ragSearcher       *RagSearcher
}

// NewRagConfigService 创建RAG配置服务
func NewRagConfigService(
	repo *knowledgerepo.RagConfigRepository,
	ragService *rag_service.RAGService,
	documentProcessor *etl.DocumentProcessor,
	vectorProcessor *vector.VectorProcessor,
) *RagConfigService {
	return &RagConfigService{
		repo:              repo,
		ragService:        ragService,
		documentProcessor: documentProcessor,
		vectorProcessor:   vectorProcessor,
		ragSearcher:       NewRagSearcher(),
	}
}

// validateTenantProviderBaseURLs 校验 KB 写口可设置的三组 provider 基址
// （F-S069-02 / T-P0-0013）。
//
// 空值表示沿用平台默认（config.yaml / 参数中心 / 内置本地栈），放行；非空必须是
// http/https 公网目标：环回/RFC1918/链路本地/云元数据/CGNAT/0.0.0.0 与
// userinfo/fragment/反斜杠一律拒绝。运行期 embedding/rerank 车道还会用同一校验
// 复校存量行，并用 urlguard.GuardedTransport 在拨号期再挡一次。
func validateTenantProviderBaseURLs(product *model.RagProduct) error {
	if product == nil {
		return nil
	}
	type providerBaseURLCheck struct {
		field string
		raw   string
	}
	checks := make([]providerBaseURLCheck, 0, 3)
	if product.LLMProviderConfig.ProviderRef == "" {
		checks = append(checks, providerBaseURLCheck{"llm_base_url", product.LLMProviderConfig.BaseURL})
	}
	if product.EmbeddingProviderConfig.ProviderRef != model.RagProviderRefTenant {
		checks = append(checks, providerBaseURLCheck{"emb_base_url", product.EmbeddingProviderConfig.BaseURL})
	}
	if product.RerankProviderConfig.ProviderRef != model.RagProviderRefTenant {
		checks = append(checks, providerBaseURLCheck{"rerank_base_url", product.RerankProviderConfig.BaseURL})
	}
	for _, c := range checks {
		if strings.TrimSpace(c.raw) == "" {
			continue
		}
		if err := urlguard.ValidateEgressHTTPURL(c.raw); err != nil {
			return fmt.Errorf("%s 未通过出站安全校验: %w", c.field, err)
		}
	}
	return nil
}

// CreateRagProduct 创建RAG产品
func (s *RagConfigService) CreateRagProduct(ctx context.Context, req *model.RagProduct) (*model.RagProduct, error) {
	if req.Name == "" {
		return nil, errors.New("product name is required")
	}

	if req.Category == "" {
		return nil, errors.New("product category is required")
	}

	if err := validateTenantProviderBaseURLs(req); err != nil {
		return nil, err
	}

	if req.Temperature == 0 {
		req.Temperature = DefaultTemperature()
	}
	if req.MaxTokens == 0 {
		req.MaxTokens = DefaultMaxTokens()
	}
	if req.TopP == 0 {
		req.TopP = DefaultTopP()
	}
	if req.FrequencyPenalty == 0 {
		req.FrequencyPenalty = DefaultFrequencyPenalty
	}
	if req.PresencePenalty == 0 {
		req.PresencePenalty = DefaultPresencePenalty
	}
	if req.ResponseFormat == "" {
		req.ResponseFormat = "json_object"
	}

	if req.LLMProviderConfig.APIType == "" {
		req.LLMProviderConfig.APIType = "openai"
	}
	if req.LLMProviderConfig.Model == "" {
		req.LLMProviderConfig.Model = req.LLMModel
	}
	if req.LLMProviderConfig.MaxRetries == 0 {
		req.LLMProviderConfig.MaxRetries = DefaultMaxRetries()
	}
	if req.LLMProviderConfig.RequestTimeout == 0 {
		req.LLMProviderConfig.RequestTimeout = DefaultRequestTimeoutSeconds()
	}

	if req.EmbeddingProviderConfig.APIType == "" {
		req.EmbeddingProviderConfig.APIType = "openai"
	}
	if req.EmbeddingProviderConfig.Model == "" {
		req.EmbeddingProviderConfig.Model = req.EmbeddingModel
	}
	if req.EmbeddingProviderConfig.ProviderRef == "" && req.EmbeddingProviderConfig.BaseURL == "" {
		req.EmbeddingProviderConfig.ProviderRef = model.RagProviderRefTenant
	}
	if req.EmbeddingProviderConfig.Dimension == 0 {
		req.EmbeddingProviderConfig.Dimension = req.EmbeddingDim
		if req.EmbeddingProviderConfig.Dimension == 0 {
			req.EmbeddingProviderConfig.Dimension = EmbeddingDim()
		}
	}
	req.EmbeddingProviderConfig.Enabled = true
	if req.RerankProviderConfig.APIType == "" {
		req.RerankProviderConfig.APIType = "openai"
	}
	if req.RerankProviderConfig.Model == "" {
		req.RerankProviderConfig.Model = "BAAI/bge-reranker-v2-m3"
	}
	if req.RerankProviderConfig.ProviderRef == "" && req.RerankProviderConfig.BaseURL == "" {
		req.RerankProviderConfig.ProviderRef = model.RagProviderRefTenant
	}
	req.RerankProviderConfig.Enabled = true

	if req.VectorTable == "" {
		req.VectorTable = sanitizeVectorTableName(req.Name) + "_" + randomHex(4)
	}

	req.IsActive = true
	req.CreatedAt = time.Now()
	req.UpdatedAt = time.Now()

	err := s.repo.CreateRagProduct(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to create rag product: %w", err)
	}

	return req, nil
}

func sanitizeVectorTableName(name string) string {
	r := strings.NewReplacer(" ", "_", "-", "_", "（", "", "）", "", "(", "", ")", "", "，", "", "。", "", "、", "")
	cleaned := r.Replace(name)

	var b strings.Builder
	for _, c := range cleaned {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			b.WriteRune(c)
		}
	}
	out := strings.ToLower(b.String())
	if out == "" {
		out = "rag"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// GetRagProduct 获取RAG产品
func (s *RagConfigService) GetRagProduct(ctx context.Context, id string) (*model.RagProduct, error) {
	return s.repo.GetRagProductByID(ctx, id)
}

// ListRagProducts 列出RAG产品
func (s *RagConfigService) ListRagProducts(ctx context.Context) ([]*model.RagProduct, error) {
	return s.repo.ListRagProducts(ctx)
}

// UpdateRagProduct 更新RAG产品
//
//   - 数值字段（Temperature/MaxTokens/TopP/FrequencyPenalty/PresencePenalty）允许为 0，
//     表示用户没传，沿用原值。这避免 PATCH 语义下"少传一个字段就被验证拒绝"的问题。
//   - VectorTable 字段必须保留原值（不能被空串覆盖，否则 uniqueIndex 会冲突）。
//   - 实际修改采用 SELECT-then-MERGE 模式，确保未指定字段不会被清空。
func (s *RagConfigService) UpdateRagProduct(ctx context.Context, req *model.RagProduct) error {
	if req.ID == "" {
		return errors.New("product ID is required")
	}
	if req.Name == "" {
		return errors.New("product name is required")
	}

	// F-S069-02：坏基址必须在落库前拒绝（空值=沿用旧值，MERGE 语义不变）。
	if err := validateTenantProviderBaseURLs(req); err != nil {
		return err
	}

	original, err := s.repo.FindRagProductByIDOnly(ctx, req.ID)
	if err != nil {
		return fmt.Errorf("failed to load original product: %w", err)
	}
	if original == nil {
		return errors.New("rag product not found")
	}

	if req.Temperature > 0 {
		if req.Temperature < 0 || req.Temperature > 2 {
			return errors.New("temperature must be between 0 and 2")
		}
		original.Temperature = req.Temperature
	}
	if req.MaxTokens > 0 {
		if req.MaxTokens > 4096 {
			return errors.New("max_tokens must be between 1 and 4096")
		}
		original.MaxTokens = req.MaxTokens
	}
	if req.TopP > 0 {
		if req.TopP < 0 || req.TopP > 1 {
			return errors.New("top_p must be between 0 and 1")
		}
		original.TopP = req.TopP
	}
	if req.FrequencyPenalty != 0 {
		if req.FrequencyPenalty < -2 || req.FrequencyPenalty > 2 {
			return errors.New("frequency_penalty must be between -2 and 2")
		}
		original.FrequencyPenalty = req.FrequencyPenalty
	}
	if req.PresencePenalty != 0 {
		if req.PresencePenalty < -2 || req.PresencePenalty > 2 {
			return errors.New("presence_penalty must be between -2 and 2")
		}
		original.PresencePenalty = req.PresencePenalty
	}

	if req.Name != "" {
		original.Name = req.Name
	}
	if req.Description != "" {
		original.Description = req.Description
	}
	if req.Category != "" {
		original.Category = req.Category
	}
	if req.EmbeddingModel != "" {
		original.EmbeddingModel = req.EmbeddingModel
	}
	if req.LLMModel != "" {
		original.LLMModel = req.LLMModel
	}
	if req.SystemPrompt != "" {
		original.SystemPrompt = req.SystemPrompt
	}
	if req.ResponseFormat != "" {
		validResponseFormat := map[string]bool{
			"json_object": true,
			"text":        true,
		}
		if !validResponseFormat[req.ResponseFormat] {
			return errors.New("response_format must be one of: json_object, text")
		}
		original.ResponseFormat = req.ResponseFormat
	}
	if req.LLMProviderConfig.APIType != "" {
		validAPIType := map[string]bool{
			"openai":    true,
			"anthropic": true,
			"custom":    true,
			"azure":     true,
		}
		if !validAPIType[req.LLMProviderConfig.APIType] {
			return errors.New("api_type must be one of: openai, anthropic, custom, azure")
		}
		original.LLMProviderConfig.APIType = req.LLMProviderConfig.APIType
	}
	if req.LLMProviderConfig.Model != "" {
		original.LLMProviderConfig.Model = req.LLMProviderConfig.Model
	}
	if req.LLMProviderConfig.APIKey != "" {
		original.LLMProviderConfig.APIKey = req.LLMProviderConfig.APIKey
	}
	if req.LLMProviderConfig.BaseURL != "" {
		original.LLMProviderConfig.BaseURL = req.LLMProviderConfig.BaseURL
	}

	if req.LLMProviderConfig.ProviderRef != "" {
		original.LLMProviderConfig.ProviderRef = req.LLMProviderConfig.ProviderRef
	}
	if req.EmbeddingProviderConfig.ProviderRef != "" {
		original.EmbeddingProviderConfig.ProviderRef = req.EmbeddingProviderConfig.ProviderRef
	}
	if req.RerankProviderConfig.ProviderRef != "" {
		original.RerankProviderConfig.ProviderRef = req.RerankProviderConfig.ProviderRef
	}
	if req.EmbeddingProviderConfig.APIType != "" {
		original.EmbeddingProviderConfig.APIType = req.EmbeddingProviderConfig.APIType
	}
	if req.EmbeddingProviderConfig.Model != "" {
		original.EmbeddingProviderConfig.Model = req.EmbeddingProviderConfig.Model
	}
	if req.EmbeddingProviderConfig.APIKey != "" {
		original.EmbeddingProviderConfig.APIKey = req.EmbeddingProviderConfig.APIKey
	}
	if req.EmbeddingProviderConfig.BaseURL != "" {
		original.EmbeddingProviderConfig.BaseURL = req.EmbeddingProviderConfig.BaseURL
	}
	if req.EmbeddingProviderConfig.Dimension > 0 {
		original.EmbeddingProviderConfig.Dimension = req.EmbeddingProviderConfig.Dimension
	}
	original.EmbeddingProviderConfig.Enabled = req.EmbeddingProviderConfig.Enabled

	if req.IsActiveSet {
		original.IsActive = req.IsActive
	}
	if req.RerankProviderConfig.APIType != "" {
		original.RerankProviderConfig.APIType = req.RerankProviderConfig.APIType
	}
	if req.RerankProviderConfig.Model != "" {
		original.RerankProviderConfig.Model = req.RerankProviderConfig.Model
	}
	if req.RerankProviderConfig.APIKey != "" {
		original.RerankProviderConfig.APIKey = req.RerankProviderConfig.APIKey
	}
	if req.RerankProviderConfig.BaseURL != "" {
		original.RerankProviderConfig.BaseURL = req.RerankProviderConfig.BaseURL
	}
	if req.RerankProviderConfig.Protocol != "" {
		original.RerankProviderConfig.Protocol = req.RerankProviderConfig.Protocol
	}
	original.RerankProviderConfig.Enabled = req.RerankProviderConfig.Enabled
	original.IsActiveSet = true

	original.UpdatedAt = time.Now()

	return s.repo.UpdateRagProduct(ctx, original)
}

// DeleteRagProduct 删除RAG产品
func (s *RagConfigService) DeleteRagProduct(ctx context.Context, id string) error {
	return s.repo.DeleteRagProduct(ctx, id)
}
