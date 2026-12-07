package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 智能体编辑页的「挂载知识库」只写 agent_kb_bindings，而检索按
// knowledge_chunks.product_id 分区。若没有人把绑定翻译成产品 ID，
// 挂载就是一个纯装饰：配置看起来生效了，检索一条都召回不到。
// 本用例钉住这条翻译链：绑定 → 成员 → 文档 → 产品 ID。
func TestAgentKBBindingRepository_ResolveBoundRagProductIDs(t *testing.T) {
	db := testutil.NewTestDB(t,
		&model.AgentKBBinding{}, &model.KnowledgeBase{},
		&model.KBItemBinding{}, &model.KnowledgeDocument{},
	)
	ctx := context.Background()

	const (
		agentID      = 9001
		ragKBID      = 8001
		faqKBID      = 8002
		ragDocID     = 7001
		unboundDocID = 7002
	)
	if err := db.Exec("TRUNCATE TABLE agent_kb_bindings, kb_item_bindings, knowledge_documents RESTART IDENTITY CASCADE").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	docs := []model.KnowledgeDocument{
		{TenantID: 1, ID: ragDocID, ProductID: "prod-bound", Title: "已挂载文档"},
		{TenantID: 1, ID: unboundDocID, ProductID: "prod-unbound", Title: "未挂载文档"},
	}
	for i := range docs {
		if err := db.WithContext(ctx).Create(&docs[i]).Error; err != nil {
			t.Fatalf("create document: %v", err)
		}
	}
	items := []model.KBItemBinding{
		{TenantID: 1, KBID: ragKBID, ItemType: model.KBItemRag, ItemID: ragDocID},
	}
	for i := range items {
		if err := db.WithContext(ctx).Create(&items[i]).Error; err != nil {
			t.Fatalf("create item binding: %v", err)
		}
	}
	bindings := []model.AgentKBBinding{
		{TenantID: 1, AgentID: agentID, KBID: ragKBID, KBType: model.KBItemRag, Role: "primary", Enabled: boolPtr(true)},
		// 类型不是 rag 的绑定不产生检索产品：FAQ 库走条目匹配，不走切片召回。
		{TenantID: 1, AgentID: agentID, KBID: faqKBID, KBType: model.KBItemFAQ, Role: "reference", Enabled: boolPtr(true)},
	}
	for i := range bindings {
		if err := db.WithContext(ctx).Create(&bindings[i]).Error; err != nil {
			t.Fatalf("create agent binding: %v", err)
		}
	}

	repo := NewAgentKBBindingRepository(db)
	got, err := repo.ResolveBoundRagProductIDs(ctx, agentID)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(got) != 1 || got[0] != "prod-bound" {
		t.Fatalf("只应解析出被挂载 RAG 知识库的文档所属产品，实际 %v", got)
	}

	other, err := repo.ResolveBoundRagProductIDs(ctx, 12345)
	if err != nil {
		t.Fatalf("未绑定智能体解析失败: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("未挂载任何 RAG 知识库时必须返回空，实际 %v", other)
	}
}
