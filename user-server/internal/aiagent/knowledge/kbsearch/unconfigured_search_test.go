package kbsearch

import "testing"

func TestSearchWithoutStorageDistinguishesEmptyInputFromUnavailableDocument(t *testing.T) {
	ctx := t.Context()
	cache := NewCachedEmbeddingClientFromRepo(nil, nil, nil)
	t.Cleanup(cache.Close)
	vectors, err := cache.Embed(ctx, nil, nil)
	if err != nil || len(vectors) != 0 {
		t.Fatalf("空输入向量数 %d，错误 %v", len(vectors), err)
	}
	searcher := NewHybridSearcherFromRepo(nil, cache, nil, nil, nil, nil)
	chunks, err := searcher.Search(ctx, "  ", 0)
	if err != nil || len(chunks) != 0 {
		t.Fatalf("空查询命中 %d，错误 %v", len(chunks), err)
	}
	enhancer := NewContextualEnhancerFromRepo(nil, nil, nil, nil)
	if err := enhancer.EnhanceDocument(ctx, 1); err == nil {
		t.Fatal("缺少存储时不能报告文档增强成功")
	}
}
