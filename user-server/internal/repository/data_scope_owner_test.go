package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestLookupRowOwner_NullOwnerIsFound 回归行级隔离的 NULL 归属：
// AllowUnowned=true 的客户/会话行 owner_agent_id 为 NULL 时，必须返回
// found=true + owner=""，不能因为指针 nil 被当成“行不存在”而回 404。
// 2026-11-29 实测：cs01 打开未分配客户 360 被 DataScopeGuard 404，超管却正常。
func TestLookupRowOwner_NullOwnerIsFound(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	c := &model.Customer{TenantID: 1, ID: "scope-null-owner", UnifiedID: "scope-null-owner", Name: "unowned"}
	if err := db.WithContext(ctx).Create(c).Error; err != nil {
		t.Fatalf("seed customer: %v", err)
	}
	owner, found, err := LookupRowOwner(ctx, "customers", "id", "owner_agent_id", c.ID)
	if err != nil || !found || owner != "" {
		t.Fatalf("NULL 归属应 found=true owner=\"\"，实际 owner=%q found=%v err=%v", owner, found, err)
	}
}
