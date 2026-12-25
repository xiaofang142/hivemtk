package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWeComCSSyncRequiresActiveAccountInTenant(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AdapterAccount{})
	accounts := NewAdapterAccountRepositoryWithDB("wecomcs", database)
	owner := tenant.WithTenantID(context.Background(), 7)
	other := tenant.WithTenantID(context.Background(), 8)
	account := &model.AdapterAccount{TenantID: 7, AccountName: "support", CorpID: "corp", OpenKfID: "kf", SyncCursor: "saved", Status: 1}
	if err := database.WithContext(owner).Create(account).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []context.Context{other, context.Background(), tenant.WithSystemScope(owner)} {
		if found, err := accounts.GetByID(scope, account.ID); err == nil || found != nil {
			t.Error("账号仅允许所属租户读取")
		}
		if active, _ := accounts.ListActive(scope); len(active) != 0 {
			t.Error("补拉范围包含其他租户的账号")
		}
		if err := accounts.UpdateSyncCursor(scope, account.ID, "wrong"); err == nil {
			t.Error("越过租户范围更新游标应返回失败")
		}
	}
	active, err := accounts.ListActive(owner)
	if err != nil || len(active) != 1 || active[0].ID != account.ID || active[0].SyncCursor != "saved" {
		t.Fatalf("所属租户补拉账号或游标错误，数量 %d，错误 %v", len(active), err)
	}
	if err := accounts.UpdateSyncCursor(owner, account.ID, "next"); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.UpdateConfiguration(owner, account.ID, map[string]any{"status": 0}); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpdateSyncCursor(owner, account.ID, "disabled"); err == nil {
		t.Error("拉取期间停用账号应保留上次成功的游标")
	}
	saved, err := accounts.GetByID(owner, account.ID)
	if err != nil || saved.SyncCursor != "next" || saved.CursorUpdated == nil {
		t.Fatalf("已保存游标错误，错误 %v", err)
	}
}
