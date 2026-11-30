package service

import (
	"encoding/json"
	"fmt"
	"strconv"

	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/text"
)

// RAGChunk 别名(从 dto 包引用)
type RAGChunk = dto.RAGChunk

// MerchantRAGChunk 召回分段
type MerchantRAGChunk struct {
	ID         uint64         `json:"id"`
	DocumentID uint64         `json:"document_id"`
	Content    string         `json:"content"`
	Score      float64        `json:"score"`
	Metadata   map[string]any `json:"metadata"`
	Weight     float64        `json:"weight"`
}

// chunkRow 与 repository.RagSearchChunkRow 同形（字段直转换），
// 新增的 metadata/chunk_index/HasChunkIndex 由 repository 检索 SQL 填充。
type chunkRow struct {
	ID            uint64
	DocumentID    uint64
	Content       string
	Score         float64
	Metadata      string
	ChunkIndex    int
	HasChunkIndex bool
}

// parseChunkMetadata 解析 JSONB 文本；空串/非法 JSON/null 一律退化为非 nil 空 map，不 panic。
func parseChunkMetadata(raw string) map[string]any {
	out := make(map[string]any)
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return make(map[string]any)
	}
	if out == nil {
		return make(map[string]any)
	}
	return out
}

// cloneChunkMetadata 深拷贝调用方的 metadata（JSON 往返），
// 避免转换时往调用方 map 写入 title/chunk_index。
func cloneChunkMetadata(meta map[string]any) map[string]any {
	if len(meta) == 0 {
		return make(map[string]any)
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return make(map[string]any)
	}
	return parseChunkMetadata(string(raw))
}

func chunksToRAGChunks(chunks []ragretrieval.Chunk) []RAGChunk {
	if len(chunks) == 0 {
		return nil
	}
	result := make([]RAGChunk, 0, len(chunks))
	for _, c := range chunks {
		result = append(result, RAGChunk{
			Content: previewOrFull(c),
			Source:  "hybrid",
			Score:   c.Score,
			DocID:   c.DocumentID,
			ChunkID: c.ID,
			Weight:  c.Weight,
		})
	}
	return result
}

func chunksToMerchantChunks(chunks []ragretrieval.Chunk) []MerchantRAGChunk {
	if len(chunks) == 0 {
		return nil
	}
	result := make([]MerchantRAGChunk, 0, len(chunks))
	for _, c := range chunks {
		id, _ := strconv.ParseUint(c.ID, 10, 64)
		docID, _ := strconv.ParseUint(c.DocumentID, 10, 64)
		meta := cloneChunkMetadata(c.Metadata)
		if c.Title != "" {
			meta["title"] = c.Title
		}
		// 只有真实读到 chunk_index 才写入；否则零值会被过滤条件 "0" 假阳性命中。
		if c.HasChunkIndex {
			meta["chunk_index"] = c.ChunkIndex
		}
		result = append(result, MerchantRAGChunk{
			ID:         id,
			DocumentID: docID,
			Content:    previewOrFull(c),
			Score:      c.Score,
			Metadata:   meta,
			Weight:     c.Weight,
		})
	}
	return result
}

func (s *RagSearcher) toRAGChunks(pairs []scored) []RAGChunk {
	result := make([]RAGChunk, 0, len(pairs))
	for _, p := range pairs {
		result = append(result, RAGChunk{
			Content: truncateText(p.row.Content, ChunkContentPreview()),
			Score:   p.score,
			DocID:   strconv.FormatUint(p.row.DocumentID, 10),
			ChunkID: strconv.FormatUint(p.row.ID, 10),
		})
	}
	return result
}

func (s *RagSearcher) toMerchantChunks(pairs []scored) []MerchantRAGChunk {
	result := make([]MerchantRAGChunk, 0, len(pairs))
	for _, p := range pairs {
		meta := parseChunkMetadata(p.row.Metadata)
		if p.row.HasChunkIndex {
			meta["chunk_index"] = p.row.ChunkIndex
		}
		result = append(result, MerchantRAGChunk{
			ID:         p.row.ID,
			DocumentID: p.row.DocumentID,
			Content:    truncateText(p.row.Content, ChunkContentPreview()),
			Score:      p.score,
			Metadata:   meta,
		})
	}
	return result
}

func filterMerchantChunksByMetadata(chunks []MerchantRAGChunk, filters map[string]string) []MerchantRAGChunk {
	if len(filters) == 0 {
		return chunks
	}
	out := make([]MerchantRAGChunk, 0, len(chunks))
	for _, c := range chunks {
		if chunkMatchesMetadata(c.Metadata, filters) {
			out = append(out, c)
		}
	}
	return out
}

func chunkMatchesMetadata(meta map[string]any, filters map[string]string) bool {
	for k, want := range filters {
		got, ok := meta[k]
		if !ok {
			return false
		}
		if fmt.Sprintf("%v", got) != want {
			return false
		}
	}
	return true
}

func truncateText(s string, max int) string {
	return text.Truncate(s, max)
}

// previewOrFull 预览截断：**父块回拼过的命中原样返回**。
//
// 父子分段的意义就是「进 prompt 的上下文要覆盖整窗」，而这里按 chunk_preview_max_len(500)
// 截断会把刚拼好的父块（可能 1500+ 字）重新砍回 500——回拼在接口层等于白做。
// 未拼父块的命中保持原有预览口径，避免响应体无谓膨胀。
func previewOrFull(c ragretrieval.Chunk) string {
	if c.ParentChunkID != 0 {
		return c.Content
	}
	return truncateText(c.Content, ChunkContentPreview())
}
