package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// churn_warnings 的 GetAll / GetUnhandled 只按 is_handled 过滤、无租户谓词：
// 线上实测租户 1 288 条，接口返回全表 290 条（泄漏 2 条）。
func TestChurnWarningRepository_ListsAreTenantScoped(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.ChurnWarning{})
	repo := NewChurnWarningRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 511)
	ctxB := tenant.WithTenantID(context.Background(), 512)

	for i := 0; i < 3; i++ {
		w := &model.ChurnWarning{UserID: "a-user-" + string(rune('1'+i)), WarningLevel: "high", IsHandled: false}
		if err := db.WithContext(ctxA).Create(w).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 6; i++ {
		w := &model.ChurnWarning{UserID: "b-user-" + string(rune('1'+i)), WarningLevel: "high", IsHandled: false}
		if err := db.WithContext(ctxB).Create(w).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.GetAll(ctxA, 1, 20)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if total != 3 || len(list) != 3 {
		t.Fatalf("GetAll total=%d rows=%d, want 3（本租户 3 条，他租户 6 条不应出现）", total, len(list))
	}
	for _, w := range list {
		if w.TenantID != 511 {
			t.Fatalf("串租户：tenant_id=%d user=%s", w.TenantID, w.UserID)
		}
	}

	_, unhandledTotal, err := repo.GetUnhandled(ctxA, 1, 20)
	if err != nil {
		t.Fatalf("GetUnhandled: %v", err)
	}
	if unhandledTotal != 3 {
		t.Fatalf("GetUnhandled total=%d, want 3", unhandledTotal)
	}
}

// churn_predictions 列表同样缺租户谓词。
func TestChurnPredictionRepository_GetAllIsTenantScoped(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.ChurnPrediction{})
	repo := NewChurnPredictionRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 521)
	ctxB := tenant.WithTenantID(context.Background(), 522)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.ChurnPrediction{
			UserID: "a" + string(rune('1'+i)), ChurnScore: 0.8, ChurnRisk: "high",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.WithContext(ctxB).Create(&model.ChurnPrediction{
			UserID: "b" + string(rune('1'+i)), ChurnScore: 0.9, ChurnRisk: "high",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.GetAll(ctxA, 1, 20)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2", total, len(list))
	}
	for _, p := range list {
		if p.TenantID != 521 {
			t.Fatalf("串租户：tenant_id=%d user=%s", p.TenantID, p.UserID)
		}
	}
}
