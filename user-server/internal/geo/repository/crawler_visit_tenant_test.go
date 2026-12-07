package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// geo_crawler_visits 曾被当成「全局采集事实」不做租户隔离：
// 线上实测租户 1 有 77550 条，接口却按全表 405491 条统计（泄漏 32.8 万）。
// 列表/统计/计数六条读取路径必须都带租户谓词。
func TestGeoCrawlerVisitRepository_ReadsAreTenantScoped(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.GeoCrawlerVisit{})
	repo := NewGeoCrawlerVisitRepository(db)
	ctxA := tenant.WithTenantID(context.Background(), 411)
	ctxB := tenant.WithTenantID(context.Background(), 412)

	for i := 0; i < 3; i++ {
		if err := repo.Create(ctxA, &model.GeoCrawlerVisit{
			Source: model.CrawlerSourceActiveUAProbe,
			Engine: "googlebot",
			Path:   "/a",
			Keyword: "露营",
		}); err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 7; i++ {
		if err := repo.Create(ctxB, &model.GeoCrawlerVisit{
			Source: model.CrawlerSourceActiveUAProbe,
			Engine: "bingbot",
			Path:   "/b",
			Keyword: "钓鱼",
		}); err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	total, err := repo.TotalVisits(ctxA, 3650)
	if err != nil {
		t.Fatalf("TotalVisits: %v", err)
	}
	if total != 3 {
		t.Fatalf("TotalVisits=%d, want 3（本租户 3 条，他租户 7 条不应计入）", total)
	}

	engines, err := repo.ActiveEngines(ctxA, 3650)
	if err != nil {
		t.Fatalf("ActiveEngines: %v", err)
	}
	if engines != 1 {
		t.Fatalf("ActiveEngines=%d, want 1（只应看到本租户的 googlebot）", engines)
	}

	if _, err := repo.StatsByDomain(ctxA, 3650, nil); err != nil {
		t.Fatalf("StatsByDomain: %v", err)
	}
	if _, err := repo.StatsByKeyword(ctxA, 3650); err != nil {
		t.Fatalf("StatsByKeyword: %v", err)
	}
}

func TestGeoJobRunRepository_List_IsolatesTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.GeoJobRun{})
	repo := NewGeoJobRunRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 421)
	ctxB := tenant.WithTenantID(context.Background(), 422)

	if err := repo.Create(ctxA, &model.GeoJobRun{JobName: "geo_verify", Trigger: "cron", Status: "success"}); err != nil {
		t.Fatalf("create A: %v", err)
	}
	for i := 0; i < 4; i++ {
		if err := repo.Create(ctxB, &model.GeoJobRun{JobName: "geo_verify", Trigger: "cron", Status: "success"}); err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	_, total, err := repo.List(ctxA, "", 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 {
		t.Fatalf("List total=%d, want 1（本租户 1 条，他租户 4 条不应出现）", total)
	}
	if latest, err := repo.Latest(ctxA, "geo_verify"); err != nil || latest.TenantID != 421 {
		t.Fatalf("Latest 串租户: %+v err=%v", latest, err)
	}
}

func TestGeoSeedTermRepository_ListActive_IsolatesTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.GeoSeedTerm{})
	repo := NewGeoSeedTermRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 431)
	ctxB := tenant.WithTenantID(context.Background(), 432)

	if _, err := repo.UpsertBatch(ctxA, []*model.GeoSeedTerm{
		{Term: "本租户词一", Active: true},
		{Term: "本租户词二", Active: true},
	}); err != nil {
		t.Fatalf("upsert A: %v", err)
	}
	if _, err := repo.UpsertBatch(ctxB, []*model.GeoSeedTerm{
		{Term: "他租户词一", Active: true},
		{Term: "他租户词二", Active: true},
		{Term: "他租户词三", Active: true},
	}); err != nil {
		t.Fatalf("upsert B: %v", err)
	}

	terms, err := repo.ListActive(ctxA)
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(terms) != 2 {
		t.Fatalf("ListActive=%d, want 2（本租户 2 词，他租户 3 词不应出现）", len(terms))
	}
	for _, tm := range terms {
		if tm.TenantID != 431 {
			t.Fatalf("串租户：tenant_id=%d term=%s", tm.TenantID, tm.Term)
		}
	}
}
