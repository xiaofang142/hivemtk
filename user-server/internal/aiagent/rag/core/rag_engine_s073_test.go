package rag_core

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// TestGetConfig_ReturnsCopy 回归 F-S073-02 的一部分：
// GetConfig 必须返回副本，调用方改动返回值不得影响引擎。
func TestGetConfig_ReturnsCopy(t *testing.T) {
	engine := newTestRAGEngine(nil)
	cfg := engine.GetConfig()
	if cfg == nil {
		t.Fatal("GetConfig 返回 nil")
	}
	original := cfg.ChunkSize
	cfg.ChunkSize = original + 1
	if got := engine.GetConfig().ChunkSize; got != original {
		t.Fatalf("GetConfig 必须返回副本：改动返回值后引擎配置变成 %d，want %d", got, original)
	}
}

// TestSearchWithConfig_DoesNotMutateEngineConfig 回归 F-S073-02：
// per-call 检索配置只能影响本次调用，不能写回共享引擎。
func TestSearchWithConfig_DoesNotMutateEngineConfig(t *testing.T) {
	ctx := context.Background()
	engine := newTestRAGEngine(nil)
	if err := engine.AddDocuments(ctx, []Document{{ID: "d1", Content: "退款政策：7 天无理由退款。"}}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	before := engine.GetConfig()
	cfg := &RAGConfig{
		ChunkSize:           128,
		ChunkOverlap:        8,
		MaxChunksToRetrieve: 1,
		SimilarityThreshold: 0,
		VectorDimension:     768,
	}
	results, err := engine.SearchWithConfig(ctx, "退款政策", 0, cfg)
	if err != nil {
		t.Fatalf("SearchWithConfig: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("按本次调用配置应返回 1 条，got %d", len(results))
	}

	after := engine.GetConfig()
	if after.MaxChunksToRetrieve != before.MaxChunksToRetrieve ||
		after.SimilarityThreshold != before.SimilarityThreshold ||
		after.ChunkSize != before.ChunkSize ||
		after.ChunkOverlap != before.ChunkOverlap {
		t.Fatalf("SearchWithConfig 不应写回共享配置: before=%+v after=%+v", before, after)
	}
}

// TestSearchWithConfig_ConcurrentPerCallIsolation 并发回归 F-S073-02：
// 不同请求带不同 topK/threshold 并发检索时，各自结果条数必须只由自己的配置决定。
func TestSearchWithConfig_ConcurrentPerCallIsolation(t *testing.T) {
	const docCount = 10

	ctx := context.Background()
	engine := newTestRAGEngine(nil)
	docs := make([]Document, 0, docCount)
	for i := 0; i < docCount; i++ {
		docs = append(docs, Document{
			ID:      fmt.Sprintf("doc-%02d", i),
			Content: "同一份可召回内容",
		})
	}
	if err := engine.AddDocuments(ctx, docs); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, docCount)
	for want := 1; want <= docCount; want++ {
		want := want
		wg.Add(1)
		go func() {
			defer wg.Done()
			cfg := &RAGConfig{
				ChunkSize:           512,
				ChunkOverlap:        50,
				MaxChunksToRetrieve: want,
				SimilarityThreshold: 0,
				VectorDimension:     768,
			}
			results, err := engine.SearchWithConfig(ctx, "同一份可召回内容", 0, cfg)
			if err != nil {
				errCh <- fmt.Errorf("topK=%d: %w", want, err)
				return
			}
			if len(results) != want {
				errCh <- fmt.Errorf("topK=%d 的调用返回 %d 条，共享配置被并发改写", want, len(results))
			}
		}()
	}
	// 同时读写引擎配置，确保 UpdateConfig / SearchWithConfig 之间无数据竞争（-race 下可复现）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < docCount; i++ {
			_ = engine.UpdateConfig(&RAGConfig{
				ChunkSize:           512,
				ChunkOverlap:        50,
				MaxChunksToRetrieve: i + 1,
				SimilarityThreshold: 0.5,
				VectorDimension:     768,
			})
			_ = engine.GetConfig()
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

// TestGetDocument_ConcurrentWithAddDocuments 守护 rag_engine.go 的文档表读写：
// GetDocument 若不加读锁，与 AddDocuments 并发会在 Go 运行时直接
// fatal "concurrent map read and map write"（S073-2-new）。
func TestGetDocument_ConcurrentWithAddDocuments(t *testing.T) {
	ctx := context.Background()
	engine := newTestRAGEngine(nil)
	if err := engine.AddDocuments(ctx, []Document{{ID: "d1", Content: "退款政策"}}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_, _ = engine.GetDocument(ctx, "d1")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = engine.AddDocuments(ctx, []Document{{ID: "d1", Content: "退款政策"}})
		}
	}()
	wg.Wait()
}

// TestSearch_ClampsOversizedTopK 超大 topK 必须被截断到 MaxTopK（S073 P2 unbounded topK）。
func TestSearch_ClampsOversizedTopK(t *testing.T) {
	ctx := context.Background()
	engine := newTestRAGEngine(nil)
	docs := make([]Document, 0, MaxTopK+10)
	for i := 0; i < MaxTopK+10; i++ {
		docs = append(docs, Document{
			ID:      fmt.Sprintf("clamp-doc-%03d", i),
			Content: "可召回内容",
		})
	}
	if err := engine.AddDocuments(ctx, docs); err != nil {
		t.Fatalf("seed: %v", err)
	}

	results, err := engine.Search(ctx, "可召回内容", MaxTopK+1000)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != MaxTopK {
		t.Fatalf("topK 应被截断为 %d，got %d", MaxTopK, len(results))
	}
}
