package service

// rag_searcher_metadata_test.go 回归：检索行的真实 JSONB metadata / chunk_index
// 必须贯通到 MerchantRAGChunk，且不得用调用方零值伪造 {"chunk_index":0}。
// 纯内存用例，不依赖 DB。

import (
	"reflect"
	"testing"

	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
)

func TestChunksToMerchantChunksUsesStoredMetadata(t *testing.T) {
	src := map[string]any{"customer_id": "c-9"}
	c := ragretrieval.Chunk{
		ID:            "1",
		DocumentID:    "2",
		Metadata:      src,
		HasChunkIndex: true,
		ChunkIndex:    2,
	}

	got := chunksToMerchantChunks([]ragretrieval.Chunk{c})
	if len(got) != 1 {
		t.Fatalf("MerchantRAGChunk 数 = %d want 1", len(got))
	}
	if v := got[0].Metadata["customer_id"]; v != "c-9" {
		t.Errorf("customer_id = %v want c-9（存储 metadata 未贯通）", v)
	}
	if v := got[0].Metadata["chunk_index"]; v != 2 {
		t.Errorf("chunk_index = %v want 2", v)
	}
	if _, ok := src["chunk_index"]; ok {
		t.Error("转换篡改了调用方的 Metadata map（写入了 chunk_index）")
	}
}

func TestToMerchantChunksUsesStoredMetadata(t *testing.T) {
	svc := &RagSearcher{}
	pairs := []scored{{
		row: chunkRow{
			ID:            1,
			DocumentID:    2,
			Content:       "客户订单内容",
			Metadata:      `{"customer_id":"c-9"}`,
			HasChunkIndex: true,
			ChunkIndex:    0,
		},
		score: 0.9,
	}}

	got := svc.toMerchantChunks(pairs)
	if len(got) != 1 {
		t.Fatalf("MerchantRAGChunk 数 = %d want 1", len(got))
	}
	if v := got[0].Metadata["customer_id"]; v != "c-9" {
		t.Errorf("customer_id = %v want c-9（BM25/向量兜底路径 metadata 未贯通）", v)
	}
	if v, ok := got[0].Metadata["chunk_index"]; !ok || v != 0 {
		t.Errorf("chunk_index = %v (present=%v) want 0（真实读取的 0 不得被漏掉）", v, ok)
	}
}

func TestChunkMatchesMetadataFilter(t *testing.T) {
	cases := []struct {
		name    string
		chunk   ragretrieval.Chunk
		filters map[string]string
		want    bool
	}{
		{
			name:    "stored customer hit",
			chunk:   ragretrieval.Chunk{Metadata: map[string]any{"customer_id": "c-9"}},
			filters: map[string]string{"customer_id": "c-9"},
			want:    true,
		},
		{
			name:    "stored customer miss",
			chunk:   ragretrieval.Chunk{Metadata: map[string]any{"customer_id": "c-9"}},
			filters: map[string]string{"customer_id": "c-x"},
			want:    false,
		},
		{
			name:    "absent index must not be forged",
			chunk:   ragretrieval.Chunk{},
			filters: map[string]string{"chunk_index": "0"},
			want:    false,
		},
		{
			name:    "real zero index",
			chunk:   ragretrieval.Chunk{HasChunkIndex: true, ChunkIndex: 0},
			filters: map[string]string{"chunk_index": "0"},
			want:    true,
		},
		{
			name:    "real nonzero index",
			chunk:   ragretrieval.Chunk{HasChunkIndex: true, ChunkIndex: 1},
			filters: map[string]string{"chunk_index": "0"},
			want:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			converted := chunksToMerchantChunks([]ragretrieval.Chunk{tc.chunk})
			if len(converted) != 1 {
				t.Fatalf("MerchantRAGChunk 数 = %d want 1", len(converted))
			}
			if got := chunkMatchesMetadata(converted[0].Metadata, tc.filters); got != tc.want {
				t.Errorf("chunkMatchesMetadata(%v, %v) = %v want %v",
					converted[0].Metadata, tc.filters, got, tc.want)
			}
		})
	}
}

func TestParseChunkMetadata(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want map[string]any
	}{
		{name: "valid JSON", raw: `{"customer_id":"c-9","n":2}`, want: map[string]any{"customer_id": "c-9", "n": float64(2)}},
		{name: "empty", raw: "", want: map[string]any{}},
		{name: "invalid JSON", raw: `{not json`, want: map[string]any{}},
		{name: "JSON null", raw: `null`, want: map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseChunkMetadata(tc.raw)
			if got == nil {
				t.Fatal("parseChunkMetadata 返回 nil map")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("parseChunkMetadata(%q) = %v want %v", tc.raw, got, tc.want)
			}
		})
	}
}
