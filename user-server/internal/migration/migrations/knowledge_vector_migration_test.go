package migrations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestKnowledgeVectorMigrationDownKeepsLiveEmbedding 钉住 F-S023-04：
// embedding 列与 HNSW 索引是 RAG 读路径的在用对象，rollback 不得销毁。
// 旧 Down 一条 DROP COLUMN 会清空所有向量，而 rolled_back 记录又让下次启动
// 重跑 Up 把列以空形状补回——向量召回静默退化到 BM25。
func TestKnowledgeVectorMigrationDownKeepsLiveEmbedding(t *testing.T) {
	db := testutil.NewTestDB(t, &model.KnowledgeChunk{})
	t.Cleanup(func() { testutil.ResetSchema(t, db, &model.KnowledgeChunk{}) })
	ctx := tenant.WithSystemScope(context.Background())

	m := NewKnowledgeVectorMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up 失败: %v", err)
	}
	if !db.Migrator().HasColumn("knowledge_chunks", "embedding") {
		t.Fatal("Up 后 embedding 列不存在")
	}
	if !db.Migrator().HasIndex("knowledge_chunks", "idx_knowledge_chunks_embedding") {
		t.Fatal("Up 后 HNSW 索引不存在")
	}

	// 放一条真实向量：Down 若删列，这条数据与向量召回一起消失。
	vec := "[" + strings.Repeat("0,", 1023) + "0]"
	if err := db.Exec(`INSERT INTO knowledge_chunks (document_id, product_id, chunk_index, content, embedding)
		VALUES (1, 'p1', 0, '向量数据', ?::vector)`, vec).Error; err != nil {
		t.Fatalf("写入向量行失败: %v", err)
	}

	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down 失败: %v", err)
	}
	if !db.Migrator().HasColumn("knowledge_chunks", "embedding") {
		t.Fatal("Down 删掉了在用的 embedding 列（向量数据丢失）")
	}
	if !db.Migrator().HasIndex("knowledge_chunks", "idx_knowledge_chunks_embedding") {
		t.Fatal("Down 删掉了在用的 HNSW 索引")
	}

	var kept int64
	if err := db.Raw(`SELECT count(*) FROM knowledge_chunks WHERE embedding IS NOT NULL`).Scan(&kept).Error; err != nil {
		t.Fatalf("统计向量行失败: %v", err)
	}
	if kept != 1 {
		t.Fatalf("Down 后向量行数=%d want=1", kept)
	}

	// rag_search.VectorSearchRows 的核心表达式在 Down 之后仍可执行。
	var score float64
	err := db.Raw(`SELECT (1 - (embedding <=> ?::vector))::float8
		FROM knowledge_chunks WHERE embedding IS NOT NULL LIMIT 1`, vec).Row().Scan(&score)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Down 后向量检索 SQL 不可执行: %v", err)
	}

	// Down 幂等。
	if err := m.Down(ctx); err != nil {
		t.Fatalf("二次 Down 应幂等: %v", err)
	}
	if !db.Migrator().HasColumn("knowledge_chunks", "embedding") {
		t.Fatal("二次 Down 后 embedding 列丢失")
	}
}
