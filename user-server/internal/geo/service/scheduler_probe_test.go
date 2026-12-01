package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/geo/model"
	hivemodel "hivemtk-user/internal/model"
	pkgdb "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func scheduledProbeTestDB(t *testing.T) (*gorm.DB, context.Context) {
	t.Helper()
	mode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	database := testutil.NewTestDB(t, &model.GeoConfig{}, &model.GeoKeyword{},
		&hivemodel.LLMProvider{}, &model.GeoProbeRun{}, &model.GeoDailyStat{}, &model.GeoAlert{})
	previous := testGlobalDBSwap(t, database)
	t.Cleanup(func() {
		pkgdb.SetTestDB(previous)
		tenant.SetMode(mode)
	})
	return database, tenant.ContextWithDefault(context.Background())
}

func TestScheduledProbeJobs_NoAvailableEngines(t *testing.T) {
	jobs := []struct {
		name string
		run  func(context.Context) (string, error)
	}{
		{name: "negative_monitor", run: negativeMonitorJob},
		{name: "sov_refresh", run: sovRefreshJob},
	}
	providers := []struct {
		name     string
		provider *hivemodel.LLMProvider
	}{
		{name: "absent"},
		{name: "disabled", provider: cloudProvider("disabled", "model", "https://example.com", 0, false)},
		{name: "empty_model", provider: cloudProvider("empty-model", "", "https://example.com", 0, true)},
		{name: "local_endpoint", provider: cloudProvider("local", "model", "http://127.0.0.1:9999", 0, true)},
	}
	for _, job := range jobs {
		for _, provider := range providers {
			t.Run(job.name+"/"+provider.name, func(t *testing.T) {
				database, ctx := scheduledProbeTestDB(t)
				if err := database.WithContext(ctx).Create(&model.GeoConfig{
					BrandName: "review-brand", NegativeKeywords: "投诉,差评",
				}).Error; err != nil {
					t.Fatal(err)
				}
				if err := database.WithContext(ctx).Create(&model.GeoKeyword{Keyword: "review-keyword"}).Error; err != nil {
					t.Fatal(err)
				}
				if provider.provider != nil {
					row := *provider.provider
					if err := database.WithContext(ctx).Create(&row).Error; err != nil {
						t.Fatal(err)
					}
				}
				providerReads := 0
				if err := database.Callback().Query().Before("gorm:query").Register("scheduled_probe_provider_reads", func(tx *gorm.DB) {
					if tx.Statement.Table == "llm_providers" {
						providerReads++
					}
				}); err != nil {
					t.Fatal(err)
				}

				summary, err := job.run(ctx)
				if err == nil || !strings.Contains(err.Error(), "无可用的 GEO 搜索探针引擎") {
					t.Errorf("应明确报告引擎不可用，实际 summary=%q err=%v", summary, err)
				}
				if providerReads != 1 {
					t.Errorf("无可用引擎时不得逐查询重复装配，实际读取 provider %d 次", providerReads)
				}
			})
		}
	}
}

func TestScheduledProbeJobs_NoWorkStillSkips(t *testing.T) {
	for _, job := range []struct {
		name string
		run  func(context.Context) (string, error)
	}{
		{name: "negative_monitor", run: negativeMonitorJob},
		{name: "sov_refresh", run: sovRefreshJob},
	} {
		t.Run(job.name, func(t *testing.T) {
			_, ctx := scheduledProbeTestDB(t)
			summary, err := job.run(ctx)
			if err != nil || !strings.Contains(summary, "跳过本轮") {
				t.Fatalf("没有品牌或关键词仍应正常跳过，实际 summary=%q err=%v", summary, err)
			}
		})
	}
}
