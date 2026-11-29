package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestListCustomerPageByAccounts 回归 /api/customer-360/list 的账号数据权限：
// 受限员工只应看到授权渠道账号下的客户；空授权必须返回空，不能退回未分配池/全量。
func TestListCustomerPageByAccounts(t *testing.T) {
	db := testutil.NewTestDB(t, &model.CustomerSession{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	rows := []*model.CustomerSession{
		{TenantID: 1, SessionID: "scope-a", UserID: "cust-a", AccountID: "1", AgentID: 0},
		{TenantID: 1, SessionID: "scope-b", UserID: "cust-b", AccountID: "2", AgentID: 0},
		{TenantID: 1, SessionID: "scope-c", UserID: "cust-c", AccountID: "", AgentID: 0},
	}
	for _, row := range rows {
		row.CreatedAt = time.Now()
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed session: %v", err)
		}
	}
	repo := NewCustomerSessionRepositoryWithDB(db)
	got, total, err := repo.ListCustomerPageByAccounts(ctx, 1, 20, "", []string{"1"})
	if err != nil || total != 1 || len(got) != 1 || got[0].UserID != "cust-a" {
		t.Fatalf("账号 1 应只返回 cust-a，实际 total=%d rows=%+v err=%v", total, got, err)
	}
	empty, total, err := repo.ListCustomerPageByAccounts(ctx, 1, 20, "", []string{})
	if err != nil || total != 0 || len(empty) != 0 {
		t.Fatalf("零授权必须返回空，实际 total=%d rows=%d err=%v", total, len(empty), err)
	}
}
