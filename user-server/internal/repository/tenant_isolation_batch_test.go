package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 这一批列表都曾缺租户谓词，线上实测「接口 total == 全表条数」而不是本租户条数。
// 统一用「双租户种子 + 断言只见本租户」的方式锁住。

func TestDomainPoolRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DomainPool{})
	if err := db.Exec("TRUNCATE TABLE domain_pool RESTART IDENTITY CASCADE").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDomainPoolRepository(db)
	ctx := context.Background()
	for i, seed := range []model.DomainPool{
		{TenantID: 1, Domain: "own-a.com"},
		{TenantID: 1, Domain: "own-b.com"},
		{TenantID: 8, Domain: "other-a.com"},
	} {
		s := seed
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	list, total, err := repo.List(ctx, 1, 20, "", 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2", total, len(list))
	}
	for _, d := range list {
		if d.TenantID != 1 {
			t.Fatalf("串租户：tenant_id=%d domain=%s", d.TenantID, d.Domain)
		}
	}
}

func TestKnowledgeBaseRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.KnowledgeBase{})
	if err := db.Exec("TRUNCATE TABLE knowledge_bases RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewKnowledgeBaseRepository(db)
	ctx := context.Background()
	for i, seed := range []model.KnowledgeBase{
		{TenantID: 1, Name: "本租户库"},
		{TenantID: 5, Name: "他租户库"},
	} {
		s := seed
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	list, total, err := repo.List(ctx, KBListFilter{Limit: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("total=%d rows=%d, want 1", total, len(list))
	}
	if list[0].TenantID != 1 {
		t.Fatalf("串租户：tenant_id=%d", list[0].TenantID)
	}
}

func TestLocalAssetRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.LocalAsset{})
	if err := db.Exec("TRUNCATE TABLE local_assets RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewLocalAssetRepository(db)
	ctx := context.Background()
	for i, seed := range []model.LocalAsset{
		{TenantID: 1, AssetID: "own-x", Name: "本租户资产"},
		{TenantID: 3, AssetID: "other-x", Name: "他租户资产"},
	} {
		s := seed
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	list, total, err := repo.List(ctx, LocalAssetFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("total=%d rows=%d, want 1", total, len(list))
	}
	if list[0].TenantID != 1 {
		t.Fatalf("串租户：tenant_id=%d", list[0].TenantID)
	}
}
