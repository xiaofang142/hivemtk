package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 资产包列表曾经只按 deleted_at 过滤、不带租户谓词：
// 线上实测租户 1 有效 13 条，接口却返回全表有效 45 条（泄漏 32 条）。
func TestAssetBundleRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.AssetBundle{})
	if err := db.Exec("TRUNCATE TABLE asset_bundles RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewAssetBundleRepository(db)
	ctx := context.Background()

	seed := []model.AssetBundle{
		{TenantID: 1, AssetID: "own-1", Title: "本租户包1"},
		{TenantID: 1, AssetID: "own-2", Title: "本租户包2"},
		{TenantID: 7, AssetID: "other-1", Title: "他租户包1"},
		{TenantID: 9, AssetID: "other-2", Title: "他租户包2"},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	list, total, err := repo.List(ctx, AssetBundleFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 2 {
		t.Fatalf("total=%d, want 2（只应看到本租户）", total)
	}
	for _, b := range list {
		if b.TenantID != 1 {
			t.Fatalf("串租户：返回了 tenant_id=%d 的资产包 %q", b.TenantID, b.AssetID)
		}
	}
}
