package ragretrieval

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// whereHasTenantPredicate 判断 ScopeQuery 是否追加了 `tenant_id = want`。
// GORM 把带占位符的字符串条件编译成 clause.Expr（不是 clause.Eq）。
func whereHasTenantPredicate(t *testing.T, db *gorm.DB, want uint) bool {
	t.Helper()
	c, ok := db.Statement.Clauses["WHERE"]
	if !ok {
		return false
	}
	w, ok := c.Expression.(clause.Where)
	if !ok {
		return false
	}
	for _, e := range w.Exprs {
		expr, ok := e.(clause.Expr)
		if !ok || !strings.Contains(expr.SQL, "tenant_id") || len(expr.Vars) != 1 {
			continue
		}
		if v, ok := expr.Vars[0].(uint); ok && v == want {
			return true
		}
	}
	return false
}

// F-S072-06：检索 SQL 的租户谓词语义（off 不变 / on 绑定追加 / on 未绑定 fail-closed）。
func TestScopeQueryModes(t *testing.T) {
	db := testutil.NewTestDB(t)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	tenant.SetMode(tenant.ModeOff)
	q, err := tenant.ScopeQuery(context.Background(), db.Table("knowledge_chunks"))
	if err != nil || q == nil {
		t.Fatalf("off 模式不得报错：err=%v", err)
	}
	if _, ok := q.Statement.Clauses["WHERE"]; ok {
		t.Fatal("off 模式不得追加 tenant 谓词（SQL 形状须与旧版本一致）")
	}

	tenant.SetMode(tenant.ModeOn)
	if _, err := tenant.ScopeQuery(context.Background(), db.Table("knowledge_chunks")); err == nil {
		t.Fatal("on 模式无租户 ctx 必须 fail-closed，而不是全库扫描")
	}

	ctxA := tenant.WithTenantID(context.Background(), 7)
	q, err = tenant.ScopeQuery(ctxA, db.Table("knowledge_chunks"))
	if err != nil {
		t.Fatalf("on 模式绑定租户不应报错：%v", err)
	}
	if !whereHasTenantPredicate(t, q, 7) {
		t.Fatalf("on 模式未追加 tenant_id 谓词：%v", q.Statement.Clauses["WHERE"])
	}

	if _, err := tenant.ScopeQuery(tenant.WithSystemScope(context.Background()), db.Table("knowledge_chunks")); err != nil {
		t.Fatalf("SystemScope 与隔离 callback 同口径直通，不应报错：%v", err)
	}
}

// F-S072-06 端到端：两个租户共用同一个 product_id，向量召回只允许看到自己的分段。
func TestVectorRetriever_SameProductDifferentTenantsIsolated(t *testing.T) {
	db := setupHybridTestDB(t)
	// on 模式要求租户登记表已装配（隔离 callback 的 fail-closed 前置）；
	// 本夹具自建了 knowledge_chunks，须重新内省。
	testutil.RefreshTenancy(t, db)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	tenant.SetMode(tenant.ModeOn)

	ctxSys := tenant.WithSystemScope(context.Background())
	vec := vecToPGString(makeFixedVector(1024, 1.0))
	if err := db.WithContext(ctxSys).Exec(`
		INSERT INTO knowledge_chunks (tenant_id, document_id, product_id, content, embedding, embed_status, embedding_source)
		VALUES (11, 9001, 'dup_product', '租户 A 私有内容', $1::vector, 'indexed', 'tei'),
		       (22, 9002, 'dup_product', '租户 B 私有内容', $1::vector, 'indexed', 'tei')
	`, vec).Error; err != nil {
		t.Fatalf("灌入双租户同 product 分段失败：%v", err)
	}

	r := NewVectorRetriever(db, nil, 80)
	ctxA := tenant.WithTenantID(context.Background(), 11)
	chunks, err := r.SearchVector(ctxA, "dup_product", makeFixedVector(1024, 1.0), 10)
	if err != nil {
		t.Fatalf("SearchVector: %v", err)
	}
	if len(chunks) == 0 {
		t.Fatal("租户 A 未召回自己的分段")
	}
	for _, c := range chunks {
		if c.DocumentID == "9002" {
			t.Fatalf("串租户：租户 A 召回了租户 B 的分段 %+v", c)
		}
	}

	if _, err := r.SearchVector(context.Background(), "dup_product", makeFixedVector(1024, 1.0), 10); err == nil {
		t.Fatal("on 模式无租户 ctx 的检索必须 fail-closed")
	}
}
