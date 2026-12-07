package repository

import (
	"context"
	"testing"

	contentmodel "hivemtk-user/internal/content/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// batch_operation_histories：租户1 5 条，接口返回 9（泄漏 4）。
// ListHistories 的 Count 与 Find 两条链都缺租户谓词。
func TestBatchOperationRepository_ListHistories_IsolatesTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &contentmodel.BatchOperationHistory{})
	repo := NewBatchOperationRepository(db)
	ctxA := tenant.WithTenantID(context.Background(), 801)
	ctxB := tenant.WithTenantID(context.Background(), 802)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&contentmodel.BatchOperationHistory{
			OperationType: "update", Status: "completed",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.WithContext(ctxB).Create(&contentmodel.BatchOperationHistory{
			OperationType: "update", Status: "completed",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.ListHistories(ctxA, 1, 20)
	if err != nil {
		t.Fatalf("ListHistories: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2（本租户 2 条，他租户 5 条不应出现）", total, len(list))
	}
	for _, h := range list {
		if h.TenantID != 801 {
			t.Fatalf("串租户：tenant_id=%d", h.TenantID)
		}
	}
}
