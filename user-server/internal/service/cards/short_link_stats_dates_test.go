package cards

import (
	"context"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestShortLinkStats_PreservesBusinessDatesFromPostgres(t *testing.T) {
	database := setupShortLinkServiceTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	links := []model.ShortLink{
		{TenantID: 1, ShortCode: "stats-date-first", OriginalURL: "https://example.invalid/first", Status: 1},
		{TenantID: 1, ShortCode: "stats-date-second", OriginalURL: "https://example.invalid/second", Status: 1},
	}
	if err := database.WithContext(ctx).Create(&links).Error; err != nil {
		t.Fatal(err)
	}
	accesses := []model.ShortLinkAccess{
		{TenantID: 1, ShortLinkID: links[0].ID, IP: "192.0.2.1", AccessTime: time.Date(2026, 12, 3, 15, 59, 59, 0, time.UTC)},
		{TenantID: 1, ShortLinkID: links[0].ID, IP: "192.0.2.2", AccessTime: time.Date(2026, 12, 4, 15, 59, 59, 0, time.UTC)},
		{TenantID: 1, ShortLinkID: links[0].ID, IP: "192.0.2.3", AccessTime: time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)},
		{TenantID: 1, ShortLinkID: links[0].ID, IP: "192.0.2.4", AccessTime: time.Date(2026, 12, 5, 15, 59, 59, 0, time.UTC)},
		{TenantID: 1, ShortLinkID: links[0].ID, IP: "192.0.2.5", AccessTime: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)},
		{TenantID: 1, ShortLinkID: links[1].ID, IP: "192.0.2.6", AccessTime: time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)},
	}
	if err := database.WithContext(ctx).Create(&accesses).Error; err != nil {
		t.Fatal(err)
	}
	service := newTestShortLinkService(database)
	for _, test := range []struct {
		name      string
		loadStats func() ([]dto.DailyStats, int64, error)
		wantTotal int64
		wantDaily []dto.DailyStats
	}{
		{
			name: "单链统计",
			loadStats: func() ([]dto.DailyStats, int64, error) {
				response, err := service.GetStats(ctx, &dto.ShortLinkStatsRequest{
					ID: links[0].ID, StartDate: "2026-12-04", EndDate: "2026-12-05",
				})
				if err != nil {
					return nil, 0, err
				}
				return response.DailyStats, response.TotalAccess, nil
			},
			wantTotal: 3,
			wantDaily: []dto.DailyStats{{Date: "2026-12-04", Count: 1}, {Date: "2026-12-05", Count: 2}},
		},
		{
			name: "总体统计",
			loadStats: func() ([]dto.DailyStats, int64, error) {
				response, err := service.GetAllStats(ctx, &dto.AllShortLinksStatsRequest{
					StartDate: "2026-12-04", EndDate: "2026-12-05",
				})
				if err != nil {
					return nil, 0, err
				}
				return response.DailyStats, response.TotalAccess, nil
			},
			wantTotal: 4,
			wantDaily: []dto.DailyStats{{Date: "2026-12-04", Count: 1}, {Date: "2026-12-05", Count: 3}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dailyStats, totalAccess, err := test.loadStats()
			if err != nil {
				t.Fatalf("读取短链统计失败: %v", err)
			}
			if totalAccess != test.wantTotal {
				t.Errorf("业务日期窗口内访问总数 = %d，期望 %d", totalAccess, test.wantTotal)
			}
			if !reflect.DeepEqual(dailyStats, test.wantDaily) {
				t.Errorf("每日统计必须保留上海业务日期及计数: 实际 %+v，期望 %+v", dailyStats, test.wantDaily)
			}
		})
	}
}
