package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

// KnowledgeVectorMigration RAG 向量存储迁移
//
// 背景:
//   - pgvector 扩展已安装(v0.8.5)
//   - knowledge_chunks 表存在但只有 embedding_id(string)和 similarity_score(numeric),
//     没有真正的 vector 列 → RAG 检索只能走 BM25-lite 文本匹配,无法发挥向量召回效果
//   - rag_products.vector_table 字段虽然声明了"每产品一张向量表",但实际从未创建过这些表
//
// 本迁移:
//  1. 给 knowledge_chunks 增加 embedding vector(1024) 列(与 TEI bge-m3 维度一致)
//  2. 给该列加 HNSW 索引(vector_cosine_ops),支持高效 ANN 检索
//  3. 幂等:列/索引已存在时不报错,可重入
//  4. 不删除 rag_products.vector_table 字段(架构文档约束),实际召回使用 knowledge_chunks.embedding
type KnowledgeVectorMigration struct {
	db *gorm.DB
}

func NewKnowledgeVectorMigration(db *gorm.DB) *KnowledgeVectorMigration {
	return &KnowledgeVectorMigration{db: db}
}

func (m *KnowledgeVectorMigration) Version() string {
	return "v2.6.0"
}

func (m *KnowledgeVectorMigration) Name() string {
	return "RAG 向量存储(pgvector)"
}

func (m *KnowledgeVectorMigration) Description() string {
	return "为 knowledge_chunks 表增加 embedding vector(1024) 列与 HNSW 索引,使 RAG 检索走真正的余弦相似度而非 BM25-lite"
}

func (m *KnowledgeVectorMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}

	var extCount int64
	if err := m.db.Raw(`SELECT COUNT(*) FROM pg_extension WHERE extname = 'vector'`).Scan(&extCount).Error; err != nil {
		return fmt.Errorf("查询 pgvector 扩展失败: %w", err)
	}
	if extCount == 0 {
		if err := m.db.Exec(`CREATE EXTENSION IF NOT EXISTS vector`).Error; err != nil {
			return fmt.Errorf("pgvector 扩展未安装且创建失败: %w(请先在数据库中安装 pgvector)", err)
		}
	}

	addColumnSQL := `ALTER TABLE knowledge_chunks ADD COLUMN IF NOT EXISTS embedding vector(1024)`
	if err := m.db.Exec(addColumnSQL).Error; err != nil {
		return fmt.Errorf("添加 embedding 列失败: %w", err)
	}

	createIndexSQL := `CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_embedding
		ON knowledge_chunks
		USING hnsw (embedding vector_cosine_ops)`
	if err := m.db.Exec(createIndexSQL).Error; err != nil {
		return fmt.Errorf("创建 HNSW 索引失败: %w", err)
	}

	return nil
}

// Down 不销毁在用的向量列与 ANN 索引（F-S023-04）。
//
// embedding 是 RAG 读路径的活数据：internal/aiagent/knowledge/repository/rag_search.go
// 的 VectorSearchRows 直接 `embedding <=> ?::vector` 排序。旧 Down 一句
// `DROP COLUMN` 会删掉所有 1024 维向量，rollback 记录又让下次启动重跑 Up，
// 于是列被以「空列」形式补回——向量召回静默退化为 BM25，直到全库重新 embedding。
// 这与 down_drop_policy.go 的纪律（列与表是数据丢失，降级不销毁在用对象）相悖。
//
// 真要物理删除必须由运维单独确认并先具备重新 embedding 的能力，不走本迁移。
func (m *KnowledgeVectorMigration) Down(ctx context.Context) error {
	declineIndexDrop(m.Version(), "idx_knowledge_chunks_embedding")
	declineColumnDrop(m.Version(), "knowledge_chunks.embedding")
	return nil
}

var _ migration.Migration = (*KnowledgeVectorMigration)(nil)
