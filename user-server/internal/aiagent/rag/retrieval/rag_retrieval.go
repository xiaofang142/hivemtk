package ragretrieval

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/agent/toolidentity"
	"hivemtk-user/internal/pkg/utils/logger"
)

// RagRetrievalServiceImpl RAG检索服务实现
type RagRetrievalServiceImpl struct {
	vectorizer VectorizerInterface
	indexer    IndexManagerInterface
	storage    StorageInterface
	cache      CacheInterface
	config     *RetrievalConfig
	reranker   RerankerInterface
}

const (
	// cacheGenerationKeyPrefix 知识库缓存代际键前缀，值为十进制代际号。
	cacheGenerationKeyPrefix = "rag:cachegen:"
	// cacheGenerationTTL 代际键存活期，必须显著长于条目 TTL（CacheTTL 默认 30m）：
	// 代际键先过期归零而旧代条目还活着，旧结果就会复活。
	cacheGenerationTTL = 7 * 24 * time.Hour
)

// StorageInterface 存储接口
type StorageInterface interface {
	SaveDocument(ctx context.Context, kbID string, doc Document) error
	GetDocument(ctx context.Context, kbID, docID string) (*Document, error)
	DeleteDocument(ctx context.Context, kbID, docID string) error
	ListDocuments(ctx context.Context, kbID string) ([]Document, error)
	SaveKnowledgeBase(ctx context.Context, kbInfo KnowledgeBaseInfo) error
	GetKnowledgeBase(ctx context.Context, kbID string) (*KnowledgeBaseInfo, error)
	DeleteKnowledgeBase(ctx context.Context, kbID string) error
	ListKnowledgeBases(ctx context.Context, ownerID string, includePublic bool) ([]KnowledgeBaseInfo, error)
}

// CacheInterface 缓存接口。
// 方法显式接收 ctx：实现必须按 ctx 中的租户作用域读写键，避免跨租户命中。
type CacheInterface interface {
	Get(ctx context.Context, key string) (any, bool)
	Set(ctx context.Context, key string, value any, ttl time.Duration)
	Delete(ctx context.Context, key string)
}

// RetrievalConfig 检索配置
type RetrievalConfig struct {
	DefaultTopK                int           `json:"default_top_k"`
	DefaultSimilarityThreshold float64       `json:"default_similarity_threshold"`
	MaxTopK                    int           `json:"max_top_k"`
	MinSimilarityThreshold     float64       `json:"min_similarity_threshold"`
	CacheTTL                   time.Duration `json:"cache_ttl"`
	MaxChunkSize               int           `json:"max_chunk_size"`
	DefaultChunkOverlap        int           `json:"default_chunk_overlap"`
	MaxQueryLength             int           `json:"max_query_length"`
	MaxDocLength               int           `json:"max_doc_length"`
}

// ChunkStrategy 分片策略接口
type ChunkStrategy interface {
	CreateChunks(doc Document, config ChunkConfig) []Chunk
}

// SemanticChunkStrategy 语义分片策略
type SemanticChunkStrategy struct{}

// ChunkConfig 分片配置
type ChunkConfig struct {
	ChunkSize    int    `json:"chunk_size"`
	ChunkOverlap int    `json:"chunk_overlap"`
	MinChunkSize int    `json:"min_chunk_size"`
	Strategy     string `json:"strategy"`
}

func NewRagRetrievalService(
	vectorizer VectorizerInterface,
	indexer IndexManagerInterface,
	storage StorageInterface,
	cache CacheInterface,
	config *RetrievalConfig,
) *RagRetrievalServiceImpl {
	if config == nil {
		config = &RetrievalConfig{
			DefaultTopK:                5,
			DefaultSimilarityThreshold: 0.5,
			MaxTopK:                    10,
			MinSimilarityThreshold:     0.1,
			CacheTTL:                   30 * time.Minute,
			MaxChunkSize:               1000,
			DefaultChunkOverlap:        100,
			MaxQueryLength:             1000,
			MaxDocLength:               10000,
		}
	}

	return &RagRetrievalServiceImpl{
		vectorizer: vectorizer,
		indexer:    indexer,
		storage:    storage,
		cache:      cache,
		config:     config,
	}
}

func (r *RagRetrievalServiceImpl) IndexDocuments(ctx context.Context, kbID string, documents []Document) error {
	if kbID == "" {
		return errors.New("kbID cannot be empty")
	}

	if len(documents) == 0 {
		return errors.New("documents cannot be empty")
	}

	processedDocs, err := r.preprocessDocuments(documents)
	if err != nil {
		return fmt.Errorf("failed to preprocess documents: %w", err)
	}

	allChunks, err := r.buildChunksWithEmbeddings(ctx, processedDocs)
	if err != nil {
		return err
	}

	for _, doc := range processedDocs {
		err := r.storage.SaveDocument(ctx, kbID, doc)
		if err != nil {
			return fmt.Errorf("failed to save document: %w", err)
		}
	}

	err = r.indexer.BuildIndex(ctx, kbID, allChunks)
	if err != nil {
		return fmt.Errorf("failed to build index: %w", err)
	}

	kbInfo, err := r.storage.GetKnowledgeBase(ctx, kbID)
	if err != nil {
		kbInfo = &KnowledgeBaseInfo{
			ID:        kbID,
			CreatedAt: time.Now(),
		}
	}

	kbInfo.DocCount = len(processedDocs)
	kbInfo.TotalChunks = len(allChunks)
	kbInfo.UpdatedAt = time.Now()

	err = r.storage.SaveKnowledgeBase(ctx, *kbInfo)
	if err != nil {
		return fmt.Errorf("failed to update knowledge base info: %w", err)
	}

	r.clearCacheForKB(ctx, kbID)

	return nil
}

// callerIDFromCtx 读取 ToolContext 写入的可信调用方身份（CallerID 优先，
// 其次 UserID 的十进制串）；未绑定时返回空串（私有 KB 一律拒绝）。
// 身份值由 tooluse.WithToolContext 归一化后发布到 toolidentity，
// 这里不直接 import tooluse，避免循环依赖。
func callerIDFromCtx(ctx context.Context) string {
	return toolidentity.CallerID(ctx)
}

// Search 在知识库中检索相关信息
func (r *RagRetrievalServiceImpl) Search(ctx context.Context, kbID string, query string, params SearchParams) ([]SearchResult, error) {
	if kbID == "" {
		return nil, errors.New("kbID cannot be empty")
	}

	if query == "" {
		return nil, errors.New("query cannot be empty")
	}

	if len(query) > r.config.MaxQueryLength {
		return nil, fmt.Errorf("query length exceeds maximum allowed length of %d", r.config.MaxQueryLength)
	}

	// 先校验知识库归属，再读缓存：缓存键包含 kbID，若先命中缓存，
	// 猜测他人 kbID 即可绕过 storage 的租户作用域。
	kbInfo, err := r.storage.GetKnowledgeBase(ctx, kbID)
	if err != nil {
		return nil, fmt.Errorf("knowledge base not found: %w", err)
	}
	// 归属守卫：公开 KB 任何调用方可读；私有 KB 必须与调用方身份一致。
	// 调用方身份只从 ToolContext 的可信字段取，取不到则 fail-closed。
	callerID := callerIDFromCtx(ctx)
	if !kbInfo.IsPublic && (callerID == "" || kbInfo.OwnerID != callerID) {
		return nil, fmt.Errorf("knowledge base not found or access denied: %s", kbID)
	}

	// 键内含知识库代际号：clearCacheForKB 自增代际即让本库全部旧结果立即失效
	// （CacheInterface 只有单键 Delete，无法按前缀枚举）。
	cacheKey := fmt.Sprintf("search:%s:g%d:%s:%v", kbID, r.kbCacheGeneration(ctx, kbID), query, params)
	if cached, found := r.cache.Get(ctx, cacheKey); found {
		if results, ok := cached.([]SearchResult); ok {
			return results, nil
		}
	}

	if params.TopK <= 0 {
		params.TopK = r.config.DefaultTopK
	}
	if r.config.MaxTopK > 0 && params.TopK > r.config.MaxTopK {
		params.TopK = r.config.MaxTopK
	}
	if params.SimilarityThreshold == 0 {
		params.SimilarityThreshold = r.config.DefaultSimilarityThreshold
	}
	if params.SimilarityThreshold < r.config.MinSimilarityThreshold {
		params.SimilarityThreshold = r.config.MinSimilarityThreshold
	}

	queryVec, err := r.vectorizer.EmbedText(query)
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}

	candidateK := params.TopK
	if r.reranker != nil {
		candidateK = maxInt(params.TopK*3, 20)
	}
	chunks, err := r.indexer.SearchIndex(ctx, kbID, queryVec, candidateK)
	if err != nil {
		return nil, fmt.Errorf("failed to search index: %w", err)
	}

	if r.reranker != nil {
		reranked, rerr := r.reranker.Rerank(ctx, query, toRerankDocs(chunks))
		if rerr != nil {
			logger.Errorf("[RAG] rerank 失败，回退向量排序: %v", rerr)
		} else {
			chunks = applyRerank(chunks, reranked)
		}
	}

	filteredChunks := r.filterResults(chunks, params.Filters, params.SimilarityThreshold)
	rankedChunks := r.rankResults(filteredChunks, query)

	if len(rankedChunks) > params.TopK {
		rankedChunks = rankedChunks[:params.TopK]
	}

	var results []SearchResult
	for _, chunk := range rankedChunks {
		doc, err := r.storage.GetDocument(ctx, kbID, chunk.DocumentID)
		if err != nil {
			continue
		}

		confidence := r.calculateConfidence(chunk.Score)
		result := SearchResult{
			DocumentID: chunk.DocumentID,
			Content:    chunk.Content,
			Title:      doc.Title,
			Score:      chunk.Score,
			Metadata:   chunk.Metadata,
			Confidence: confidence,
			ChunkIndex: chunk.ChunkIndex,
		}
		results = append(results, result)
	}

	if len(results) == 0 {
		logger.Warnf("[RAG] 空召回 kbID=%s query=%q topK=%d threshold=%.2f 候选池=%d",
			kbID, query, params.TopK, params.SimilarityThreshold, len(chunks))
	}

	r.cache.Set(ctx, cacheKey, results, r.config.CacheTTL)

	return results, nil
}

func (r *RagRetrievalServiceImpl) DeleteKnowledgeBase(ctx context.Context, kbID string) error {
	if kbID == "" {
		return errors.New("kbID cannot be empty")
	}

	err := r.indexer.DropIndex(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to drop index: %w", err)
	}

	err = r.storage.DeleteKnowledgeBase(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to delete knowledge base from storage: %w", err)
	}

	r.clearCacheForKB(ctx, kbID)

	return nil
}

func (r *RagRetrievalServiceImpl) DeleteDocumentFromKB(ctx context.Context, kbID, docID string) error {
	if kbID == "" {
		return errors.New("kbID cannot be empty")
	}

	if docID == "" {
		return errors.New("docID cannot be empty")
	}

	_, err := r.storage.GetDocument(ctx, kbID, docID)
	if err != nil {
		return fmt.Errorf("document not found: %w", err)
	}

	allDocs, err := r.storage.ListDocuments(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to list documents: %w", err)
	}

	remainingDocs := make([]Document, 0)
	for _, doc := range allDocs {
		if doc.ID != docID {
			remainingDocs = append(remainingDocs, doc)
		}
	}

	// 空切片表示"该库已无文档"，BuildIndex 必须按清空处理（见 index_manager.go）；
	// 旧实现对空切片报错，导致最后一篇文档永远删不掉。
	allChunks, err := r.buildChunksWithEmbeddings(ctx, remainingDocs)
	if err != nil {
		return err
	}

	err = r.indexer.BuildIndex(ctx, kbID, allChunks)
	if err != nil {
		return fmt.Errorf("failed to rebuild index: %w", err)
	}

	err = r.storage.DeleteDocument(ctx, kbID, docID)
	if err != nil {
		return fmt.Errorf("failed to delete document from storage: %w", err)
	}

	kbInfo, err := r.storage.GetKnowledgeBase(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to get knowledge base info: %w", err)
	}

	kbInfo.DocCount = len(remainingDocs)
	kbInfo.TotalChunks = len(allChunks)
	kbInfo.UpdatedAt = time.Now()

	err = r.storage.SaveKnowledgeBase(ctx, *kbInfo)
	if err != nil {
		return fmt.Errorf("failed to update knowledge base info: %w", err)
	}

	r.clearCacheForKB(ctx, kbID)

	return nil
}

func (r *RagRetrievalServiceImpl) UpdateDocumentInKB(ctx context.Context, kbID, docID string, document Document) error {
	if kbID == "" {
		return errors.New("kbID cannot be empty")
	}

	if docID == "" {
		return errors.New("docID cannot be empty")
	}

	existingDoc, err := r.storage.GetDocument(ctx, kbID, docID)
	if err != nil {
		return fmt.Errorf("document not found: %w", err)
	}

	updatedDoc := document
	updatedDoc.ID = docID
	updatedDoc.CreatedAt = existingDoc.CreatedAt
	updatedDoc.UpdatedAt = time.Now()

	processed, err := r.preprocessDocuments([]Document{updatedDoc})
	if err != nil {
		return fmt.Errorf("failed to preprocess document: %w", err)
	}
	updatedDoc = processed[0]
	if err := r.storage.SaveDocument(ctx, kbID, updatedDoc); err != nil {
		return fmt.Errorf("failed to save updated document: %w", err)
	}

	// BuildIndex 是**全量替换**语义：旧实现 delete 后只 IndexDocuments(updatedDoc)，
	// 索引里就只剩这一篇，同库其它文档还在 storage 里却再也召回不到；
	// 单文档库则因 DeleteDocumentFromKB 的"空索引"报错直接更新失败。
	// 正确做法：以 storage 里的全量文档重建索引。
	allDocs, err := r.storage.ListDocuments(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to list documents: %w", err)
	}
	for i := range allDocs {
		if allDocs[i].ID == docID {
			allDocs[i] = updatedDoc
		}
	}

	allChunks, err := r.buildChunksWithEmbeddings(ctx, allDocs)
	if err != nil {
		return err
	}
	if err := r.indexer.BuildIndex(ctx, kbID, allChunks); err != nil {
		return fmt.Errorf("failed to rebuild index: %w", err)
	}

	kbInfo, err := r.storage.GetKnowledgeBase(ctx, kbID)
	if err != nil {
		return fmt.Errorf("failed to get knowledge base info: %w", err)
	}
	kbInfo.DocCount = len(allDocs)
	kbInfo.TotalChunks = len(allChunks)
	kbInfo.UpdatedAt = time.Now()
	if err := r.storage.SaveKnowledgeBase(ctx, *kbInfo); err != nil {
		return fmt.Errorf("failed to update knowledge base info: %w", err)
	}

	r.clearCacheForKB(ctx, kbID)

	return nil
}

func (r *RagRetrievalServiceImpl) GetKnowledgeBaseInfo(ctx context.Context, kbID string) (*KnowledgeBaseInfo, error) {
	if kbID == "" {
		return nil, errors.New("kbID cannot be empty")
	}

	info, err := r.storage.GetKnowledgeBase(ctx, kbID)
	if err != nil {
		return nil, fmt.Errorf("failed to get knowledge base info: %w", err)
	}

	return info, nil
}

func (r *RagRetrievalServiceImpl) ListKnowledgeBases(ctx context.Context, ownerID string, includePublic bool) ([]KnowledgeBaseInfo, error) {
	kbs, err := r.storage.ListKnowledgeBases(ctx, ownerID, includePublic)
	if err != nil {
		return nil, fmt.Errorf("failed to list knowledge bases: %w", err)
	}

	return kbs, nil
}

func (r *RagRetrievalServiceImpl) CreateKnowledgeBase(ctx context.Context, kbInfo KnowledgeBaseInfo) error {
	if kbInfo.ID == "" {
		return errors.New("knowledge base ID cannot be empty")
	}

	if kbInfo.CreatedAt.IsZero() {
		kbInfo.CreatedAt = time.Now()
	}
	if kbInfo.UpdatedAt.IsZero() {
		kbInfo.UpdatedAt = time.Now()
	}

	err := r.storage.SaveKnowledgeBase(ctx, kbInfo)
	if err != nil {
		return fmt.Errorf("failed to create knowledge base: %w", err)
	}

	return nil
}

func (r *RagRetrievalServiceImpl) preprocessDocuments(docs []Document) ([]Document, error) {
	processed := make([]Document, len(docs))

	for i, doc := range docs {
		if doc.ID == "" {
			return nil, fmt.Errorf("document at index %d has empty ID", i)
		}

		if doc.Content == "" {
			return nil, fmt.Errorf("document %s has empty content", doc.ID)
		}

		if len(doc.Content) > r.config.MaxDocLength {
			return nil, fmt.Errorf("document %s content exceeds maximum allowed length of %d", doc.ID, r.config.MaxDocLength)
		}

		if doc.CreatedAt.IsZero() {
			doc.CreatedAt = time.Now()
		}
		doc.UpdatedAt = time.Now()

		processed[i] = doc
	}

	return processed, nil
}

func (r *RagRetrievalServiceImpl) createChunks(docs []Document) []Chunk {
	var allChunks []Chunk

	strategy := &SemanticChunkStrategy{}
	chunkSize := r.config.MaxChunkSize
	if chunkSize <= 0 {
		chunkSize = 1000
	}
	overlap := r.config.DefaultChunkOverlap
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= chunkSize {
		overlap = chunkSize / 10
	}
	config := ChunkConfig{
		ChunkSize:    chunkSize,
		ChunkOverlap: overlap,
	}

	for _, doc := range docs {
		chunks := strategy.CreateChunks(doc, config)
		allChunks = append(allChunks, chunks...)
	}

	return allChunks
}

// CreateChunks 实现分片策略
func (s *SemanticChunkStrategy) CreateChunks(doc Document, config ChunkConfig) []Chunk {
	var chunks []Chunk
	content := doc.Content
	start := 0

	for start < len(content) {
		end := start + config.ChunkSize

		if end > len(content) {
			end = len(content)
		}

		actualEnd := s.findSemanticBoundary(content, start, end)

		chunk := Chunk{
			ID:         fmt.Sprintf("%s_chunk_%d", doc.ID, len(chunks)),
			DocumentID: doc.ID,
			Content:    content[start:actualEnd],
			Title:      doc.Title,
			Metadata:   doc.Metadata,
			TokenCount: estimateTokenCount(content[start:actualEnd]),
			ChunkIndex: len(chunks),
		}

		chunks = append(chunks, chunk)

		start = actualEnd - config.ChunkOverlap
		if start < actualEnd {
			start = actualEnd
		}

		if start == actualEnd {
			start++
		}
	}

	return chunks
}

func (s *SemanticChunkStrategy) findSemanticBoundary(content string, start, suggestedEnd int) int {
	if suggestedEnd >= len(content) {
		return len(content)
	}

	for i := suggestedEnd; i > start; i-- {
		char := content[i-1]
		if isSentenceBoundary(char) {
			return i
		}
	}

	for i := suggestedEnd; i > start; i-- {
		if content[i-1] == '\n' && i > start+1 && content[i-2] == '\n' {
			return i
		}
	}

	for i := suggestedEnd; i > start; i-- {
		if content[i-1] == ' ' || content[i-1] == '\t' {
			return i
		}
	}

	return suggestedEnd
}

func isSentenceBoundary(char byte) bool {
	return char == '.' || char == '!' || char == '?' || char == ';' || char == ':'
}

func estimateTokenCount(text string) int {
	words := strings.Fields(text)
	return len(words)
}

func (r *RagRetrievalServiceImpl) filterResults(chunks []Chunk, filters map[string]any, threshold float64) []Chunk {
	if len(filters) == 0 && threshold <= 0 {
		return chunks
	}

	var filtered []Chunk
	for _, chunk := range chunks {
		if threshold > 0 && chunk.Score < threshold {
			continue
		}

		if !r.matchFilters(chunk, filters) {
			continue
		}

		filtered = append(filtered, chunk)
	}

	return filtered
}

func (r *RagRetrievalServiceImpl) matchFilters(chunk Chunk, filters map[string]any) bool {
	if len(filters) == 0 {
		return true
	}

	for key, value := range filters {
		if !r.checkFilterMatch(chunk, key, value) {
			return false
		}
	}

	return true
}

func (r *RagRetrievalServiceImpl) checkFilterMatch(chunk Chunk, key string, value any) bool {
	if metadataValue, exists := chunk.Metadata[key]; exists {
		switch v := value.(type) {
		case string:
			if mv, ok := metadataValue.(string); ok {
				return mv == v
			}
		case int, int32, int64:
			return fmt.Sprintf("%v", metadataValue) == fmt.Sprintf("%v", value)
		case float64:
			if mv, ok := metadataValue.(float64); ok {
				return mv == v
			}
		default:
			return fmt.Sprintf("%v", metadataValue) == fmt.Sprintf("%v", value)
		}
	}

	return false
}

func (r *RagRetrievalServiceImpl) rankResults(chunks []Chunk, query string) []Chunk {

	sorted := make([]Chunk, len(chunks))
	copy(sorted, chunks)

	for i := 0; i < len(sorted)-1; i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[i].Score < sorted[j].Score {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}

	return sorted
}

func (r *RagRetrievalServiceImpl) calculateConfidence(similarityScore float64) float64 {
	if similarityScore >= 1.0 {
		return 1.0
	}
	if similarityScore <= 0.0 {
		return 0.0
	}

	expVal := math.Exp(similarityScore - 0.5)
	confidence := expVal / (1 + expVal)

	if confidence < 0 {
		confidence = 0
	}
	if confidence > 1 {
		confidence = 1
	}

	return confidence
}

func (r *RagRetrievalServiceImpl) clearCacheForKB(ctx context.Context, kbID string) {
	if r == nil || r.cache == nil || kbID == "" {
		return
	}
	// CacheInterface 没有前缀删除/键枚举，逐键 Delete 无从下手；改为代际失效：
	// Search 的缓存键里带代际号（见 Search），这里自增代际，旧代键立即不可达，
	// 随后按各自 TTL 自然淘汰。此前这里是空函数 ⇒ 删除/更新后旧内容最长仍可返回 30 分钟。
	next := r.kbCacheGeneration(ctx, kbID) + 1
	r.cache.Set(ctx, cacheGenerationKeyPrefix+kbID, strconv.FormatUint(next, 10), cacheGenerationTTL)
}

// kbCacheGeneration 读取知识库的缓存代际号（无记录 = 0）。
func (r *RagRetrievalServiceImpl) kbCacheGeneration(ctx context.Context, kbID string) uint64 {
	if r == nil || r.cache == nil {
		return 0
	}
	v, ok := r.cache.Get(ctx, cacheGenerationKeyPrefix+kbID)
	if !ok {
		return 0
	}
	switch g := v.(type) {
	case string:
		if n, err := strconv.ParseUint(g, 10, 64); err == nil {
			return n
		}
	case int:
		if g >= 0 {
			return uint64(g)
		}
	case int64:
		if g >= 0 {
			return uint64(g)
		}
	case uint64:
		return g
	case float64:
		// RedisBackedCache 的 "Any" 信封经 JSON 往返后数字是 float64。
		if g >= 0 {
			return uint64(g)
		}
	}
	return 0
}

// buildChunksWithEmbeddings 分片 + 逐片向量化。三条写路径（全量索引、删除重建、
// 更新重建）共用，避免同形循环各写一份。
func (r *RagRetrievalServiceImpl) buildChunksWithEmbeddings(ctx context.Context, docs []Document) ([]Chunk, error) {
	chunks := r.createChunks(docs)
	for i := range chunks {
		embedding, err := r.vectorizer.EmbedText(chunks[i].Content)
		if err != nil {
			return nil, fmt.Errorf("failed to embed chunk: %w", err)
		}
		chunks[i].Embedding = embedding
	}
	return chunks, nil
}
