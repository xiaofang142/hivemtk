package repository

import (
	"context"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSystemUserRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SystemUser{})
	if err := db.Exec("DELETE FROM system_users").Error; err != nil {
		t.Fatalf("clear: %v", err)
	}
	repo := &systemUserRepo{db: db}
	ctx := context.Background()
	for i, seed := range []model.SystemUser{
		{TenantID: 1, Username: "own-one", Password: "x"},
		{TenantID: 1, Username: "own-two", Password: "x"},
		{TenantID: 6, Username: "other-one", Password: "x"},
	} {
		s := seed
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	list, total, err := repo.List(ctx, 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2（只应看到本租户）", total, len(list))
	}
	for _, u := range list {
		if u.TenantID != 1 {
			t.Fatalf("串租户：tenant_id=%d username=%s", u.TenantID, u.Username)
		}
	}
}

func TestModuleOrderRepository_ListOrders_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ModuleOrder{})
	if err := db.Exec("DELETE FROM module_orders").Error; err != nil {
		t.Fatalf("clear: %v", err)
	}
	repo := NewModuleOrderRepositoryWithDB(db)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		o := &model.ModuleOrder{ID: "own-" + strconv.Itoa(i), TenantID: 1, OrderNo: "OWN" + strconv.Itoa(i)}
		if err := db.Create(o).Error; err != nil {
			t.Fatalf("create own %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		o := &model.ModuleOrder{ID: "oth-" + strconv.Itoa(i), TenantID: 11, OrderNo: "OTH" + strconv.Itoa(i)}
		if err := db.Create(o).Error; err != nil {
			t.Fatalf("create other %d: %v", i, err)
		}
	}
	list, total, err := repo.List(ctx, 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 3 {
		t.Fatalf("total=%d, want 3（本租户 3 条，他租户 5 条不应出现）", total)
	}
	for _, o := range list {
		if o.TenantID != 1 {
			t.Fatalf("串租户：tenant_id=%d order_no=%s", o.TenantID, o.OrderNo)
		}
	}
}
