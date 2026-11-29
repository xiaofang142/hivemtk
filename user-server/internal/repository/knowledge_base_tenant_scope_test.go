// knowledge_base_tenant_scope_test.go 知识库仓储的租户隔离契约。
//
// 背景：控制器/仓储方法本身不写 tenant_id 谓词，隔离由 tenancyidx 的 GORM 回调
// 自动注入。本测试用实库钉住这条隐含契约，防止回调注册被摘掉后静默越权。
package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestKnowledgeBaseRepository_GetByIDIsTenantScoped(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})

	db := testutil.NewTestDB(t, &model.KnowledgeBase{})
	if db == nil {
		t.Fatal("测试库不可达：隔离契约无法验证（不 Skip）")
	}

	const tenantA, tenantB = uint(93), uint(94)
	kbB := &model.KnowledgeBase{
		TenantID:  tenantB,
		KBCode:    "KB-TENANT-SCOPE-B",
		Type:      model.KnowledgeBaseTypeFAQ,
		Name:      "租户 B 的知识库",
		OwnerType: model.KnowledgeBaseOwnerPrivate,
	}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(kbB).Error; err != nil {
		t.Fatalf("seed tenant B kb: %v", err)
	}

	repo := NewKnowledgeBaseRepository(db)
	ctxA := tenant.WithTenantID(context.Background(), tenantA)
	got, err := repo.GetByID(ctxA, kbB.ID)
	if err != nil {
		// 无租户上下文时回调 fail-closed 也算正确；但这里 ctx 已绑定 A。
		t.Fatalf("tenant-A GetByID(tenant-B row) returned error instead of not-found: %v", err)
	}
	if got != nil {
		t.Fatalf("tenant escape: tenant A read tenant B kb id=%d (%q)", got.ID, got.Name)
	}

	// 正向对照：B 读自己的行必须命中，证明测试不是因模型未注册而"恰好 nil"。
	ctxB := tenant.WithTenantID(context.Background(), tenantB)
	own, err := repo.GetByID(ctxB, kbB.ID)
	if err != nil || own == nil {
		t.Fatalf("tenant B must read its own kb: got=%v err=%v", own, err)
	}
}
