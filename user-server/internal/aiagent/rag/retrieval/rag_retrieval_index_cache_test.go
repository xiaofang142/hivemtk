package ragretrieval

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

func indexTestConfig() *RetrievalConfig {
	return &RetrievalConfig{
		DefaultTopK:                5,
		DefaultSimilarityThreshold: 0.3,
		MaxTopK:                    10,
		MinSimilarityThreshold:     0.1,
		CacheTTL:                   time.Minute,
		MaxChunkSize:               1000,
		DefaultChunkOverlap:        50,
		MaxQueryLength:             1000,
		MaxDocLength:               10000,
	}
}

func newIndexTestService(t *testing.T) (*RagRetrievalServiceImpl, *InMemoryIndexManager, *InMemoryStorage) {
	t.Helper()
	idx := NewInMemoryIndexManager(128)
	storage := NewInMemoryStorage()
	svc := NewRagRetrievalService(&constantVectorizer{dimension: 128}, idx, storage, NewInMemoryCache(), indexTestConfig())
	return svc, idx, storage
}

// F-S072-02(a)：删除知识库的最后一篇文档必须成功（旧实现 rebuild 空索引直接报错，
// storage 的删除永远执行不到）。
func TestDeleteLastDocumentFromKB(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	svc, idx, storage := newIndexTestService(t)
	ctx := context.Background()
	if err := svc.IndexDocuments(ctx, "kb_last", []Document{{ID: "d1", Content: "唯一文档"}}); err != nil {
		t.Fatalf("IndexDocuments: %v", err)
	}
	if err := svc.DeleteDocumentFromKB(ctx, "kb_last", "d1"); err != nil {
		t.Fatalf("删除最后一篇文档失败：%v", err)
	}
	docs, err := storage.ListDocuments(ctx, "kb_last")
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("storage 仍残留 %d 篇文档", len(docs))
	}
	stats, err := idx.GetIndexStats(ctx, "kb_last")
	if err != nil {
		t.Fatalf("GetIndexStats: %v", err)
	}
	if stats.VectorCount != 0 {
		t.Fatalf("索引未清空：VectorCount=%d", stats.VectorCount)
	}
	info, err := svc.GetKnowledgeBaseInfo(ctx, "kb_last")
	if err != nil {
		t.Fatalf("GetKnowledgeBaseInfo: %v", err)
	}
	if info.DocCount != 0 || info.TotalChunks != 0 {
		t.Fatalf("计数未归零：DocCount=%d TotalChunks=%d", info.DocCount, info.TotalChunks)
	}
}

// F-S072-02(b)(c)：更新一篇文档不得把同库其它文档从索引里抹掉。
func TestUpdateDocumentKeepsOtherDocumentsIndexed(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	svc, idx, _ := newIndexTestService(t)
	ctx := context.Background()
	// 本用例只关心索引/缓存行为；显式声明为公开库，不涉及归属守卫。
	if err := svc.CreateKnowledgeBase(ctx, KnowledgeBaseInfo{ID: "kb_upd", IsPublic: true}); err != nil {
		t.Fatalf("CreateKnowledgeBase: %v", err)
	}
	if err := svc.IndexDocuments(ctx, "kb_upd", []Document{
		{ID: "d1", Content: "苹果 香蕉"},
		{ID: "d2", Content: "橙子 葡萄"},
	}); err != nil {
		t.Fatalf("IndexDocuments: %v", err)
	}

	if err := svc.UpdateDocumentInKB(ctx, "kb_upd", "d1", Document{Content: "苹果 西瓜"}); err != nil {
		t.Fatalf("UpdateDocumentInKB: %v", err)
	}

	stats, err := idx.GetIndexStats(ctx, "kb_upd")
	if err != nil {
		t.Fatalf("GetIndexStats: %v", err)
	}
	if stats.VectorCount != 2 {
		t.Fatalf("更新一篇后索引只剩 %d 条，期望 2（同库其它文档被抹掉）", stats.VectorCount)
	}

	results, err := svc.Search(ctx, "kb_upd", "内容", SearchParams{TopK: 5, SimilarityThreshold: 0.3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	byDoc := map[string]string{}
	for _, r := range results {
		byDoc[r.DocumentID] = r.Content
	}
	if _, ok := byDoc["d2"]; !ok {
		t.Fatalf("未更新的文档 d2 从检索结果中消失：%+v", byDoc)
	}
	if got := byDoc["d1"]; !strings.Contains(got, "西瓜") || strings.Contains(got, "香蕉") {
		t.Fatalf("更新后的 d1 内容不对：%q", got)
	}
}

// F-S072-03：删除文档后，同一查询不得再命中删除前写入的检索缓存。
func TestSearchCacheInvalidatedOnDocumentDelete(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	svc, _, _ := newIndexTestService(t)
	ctx := context.Background()
	// 本用例只关心缓存代际失效；显式声明为公开库，不涉及归属守卫。
	if err := svc.CreateKnowledgeBase(ctx, KnowledgeBaseInfo{ID: "kb_cache", IsPublic: true}); err != nil {
		t.Fatalf("CreateKnowledgeBase: %v", err)
	}
	if err := svc.IndexDocuments(ctx, "kb_cache", []Document{
		{ID: "d1", Content: "缓存文档一"},
		{ID: "d2", Content: "缓存文档二"},
	}); err != nil {
		t.Fatalf("IndexDocuments: %v", err)
	}

	params := SearchParams{TopK: 5, SimilarityThreshold: 0.3}
	first, err := svc.Search(ctx, "kb_cache", "缓存", params)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(first) == 0 {
		t.Fatal("首次检索无结果，用例前提不成立")
	}

	if err := svc.DeleteDocumentFromKB(ctx, "kb_cache", "d1"); err != nil {
		t.Fatalf("DeleteDocumentFromKB: %v", err)
	}
	if gen := svc.kbCacheGeneration(ctx, "kb_cache"); gen == 0 {
		t.Fatal("删除后缓存代际未自增，旧缓存仍可达")
	}

	second, err := svc.Search(ctx, "kb_cache", "缓存", params)
	if err != nil {
		t.Fatalf("第二次 Search: %v", err)
	}
	for _, r := range second {
		if r.DocumentID == "d1" {
			t.Fatalf("删除后仍返回已删除文档（缓存未失效）：%+v", r)
		}
	}
}
