package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/service/cards"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type tikTokStatsResult struct {
	TotalViews     int64                        `json:"total_views"`
	ViewCount      int64                        `json:"view_count"`
	RangeViews     *int64                       `json:"range_views"`
	DailyStats     []dto.TikTokCardDailyStat    `json:"daily_stats"`
	RecentActivity []dto.TikTokCardActivityItem `json:"recent_activity"`
	PopularCards   []dto.TikTokCardResponse     `json:"popular_cards"`
}

func requestTikTokStats(t *testing.T, ctx context.Context, path string, wantStatus int) tikTokStatsResult {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewTikTokCardController(cards.NewTikTokCardService()).RegisterRoutes(router.Group("/api"))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/tiktok-card/"+path, nil).WithContext(ctx))
	var result struct {
		Code  json.RawMessage   `json:"code"`
		Stats tikTokStatsResult `json:"data"`
	}
	if recorder.Code != wantStatus || json.Unmarshal(recorder.Body.Bytes(), &result) != nil || len(result.Code) == 0 || (string(result.Code) == "0") != (wantStatus == http.StatusOK) || strings.Contains(recorder.Body.String(), "synthetic failure") {
		t.Fatalf("%s 期望 HTTP %d，实际 %d %s", path, wantStatus, recorder.Code, recorder.Body.String())
	}
	return result.Stats
}

func TestTikTokCardStats_ShanghaiWindowAndGrouping(t *testing.T) {
	database := setupTikTokCardTestDB(t)
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ctx := tenant.WithTenantID(context.Background(), 17)
	otherTenant := tenant.WithTenantID(context.Background(), 18)
	if err := database.WithContext(ctx).Create(&[]model.TikTokCard{
		{Platform: model.CardPlatformTiktok, ID: 41, Title: "A", ViewCount: 80},
		{Platform: model.CardPlatformTiktok, ID: 42, Title: "B", ViewCount: 19},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(otherTenant).Create(&model.TikTokCard{Platform: model.CardPlatformTiktok, ID: 43, Title: "C", ViewCount: 100}).Error; err != nil {
		t.Fatal(err)
	}
	addActivity := func(owner context.Context, id uint, action, timestamp string) {
		t.Helper()
		at, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(owner).Create(&model.TikTokCardActivity{Platform: model.CardPlatformTiktok, CardID: id, ActivityType: action, CreatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	addActivity(ctx, 41, "view", "2026-12-07T15:59:59.999999Z")
	addActivity(ctx, 41, "view", "2026-12-07T16:00:00Z")
	addActivity(ctx, 42, "view", "2026-12-13T15:59:59Z")
	addActivity(ctx, 41, "view", "2026-12-13T16:00:00Z")
	addActivity(ctx, 41, "like", "2026-12-14T17:00:00Z")
	addActivity(ctx, 41, "view", "2026-12-15T15:59:59.999999Z")
	addActivity(ctx, 41, "view", "2026-12-15T16:00:00Z")
	addActivity(otherTenant, 41, "view", "2026-12-13T16:00:00Z")
	addActivity(ctx, 41, "view", "2026-12-31T15:59:59Z")
	addActivity(ctx, 41, "view", "2026-12-31T16:00:00Z")
	addActivity(ctx, 41, "view", "2027-01-03T16:00:00Z")
	const selected = "?startDate=2026-12-08&endDate=2026-12-15&groupBy="
	const yearEnd = "?startDate=2026-12-31&endDate=2027-01-04&groupBy="
	for _, test := range []struct {
		path       string
		labels     string
		views      []int64
		activities int
	}{
		{"stats/overall" + selected + "day", "2026-12-08 2026-12-09 2026-12-10 2026-12-11 2026-12-12 2026-12-13 2026-12-14 2026-12-15", []int64{1, 0, 0, 0, 0, 1, 1, 1}, 5},
		{"41/stats" + selected + "day", "2026-12-08 2026-12-09 2026-12-10 2026-12-11 2026-12-12 2026-12-13 2026-12-14 2026-12-15", []int64{1, 0, 0, 0, 0, 0, 1, 1}, 4},
		{"stats/overall" + selected + "week", "2026-12-07 2026-12-14", []int64{2, 2}, 5},
		{"41/stats" + selected + "week", "2026-12-07 2026-12-14", []int64{1, 2}, 4},
		{"stats/overall" + selected + "month", "2026-12", []int64{4}, 5},
		{"41/stats" + selected + "month", "2026-12", []int64{3}, 4},
		{"stats/overall?startDate=2026-12-09&endDate=2026-12-11&groupBy=day", "2026-12-09 2026-12-10 2026-12-11", []int64{0, 0, 0}, 0},
		{"stats/overall" + yearEnd + "week", "2026-12-28 2027-01-04", []int64{2, 1}, 3},
		{"stats/overall" + yearEnd + "month", "2026-12 2027-01", []int64{1, 2}, 3},
		{"41/stats" + yearEnd + "month", "2026-12 2027-01", []int64{1, 2}, 3},
		{"41/stats?startDate=2026-12-08&endDate=2026-12-08", "2026-12-08", []int64{1}, 1},
		{"stats/overall?start_date=2026-11-29&end_date=2026-12-01&group_by=month", "2026-11 2026-12", []int64{0, 0}, 0},
	} {
		t.Run(test.path, func(t *testing.T) {
			stats := requestTikTokStats(t, ctx, test.path, http.StatusOK)
			var total int64
			var want []dto.TikTokCardDailyStat
			for index, label := range strings.Fields(test.labels) {
				total += test.views[index]
				want = append(want, dto.TikTokCardDailyStat{Date: label, ViewCount: test.views[index]})
			}
			if !reflect.DeepEqual(stats.DailyStats, want) || stats.RangeViews == nil || *stats.RangeViews != total || len(stats.RecentActivity) != test.activities {
				t.Fatalf("期望趋势 %+v、区间浏览量 %d、活动 %d 条，实际 %+v", want, total, test.activities, stats)
			}
			if strings.HasPrefix(test.path, "stats/overall") {
				if stats.TotalViews != 99 || len(stats.PopularCards) != 2 || stats.PopularCards[0].ID != 41 {
					t.Fatalf("期望本租户累计 99 且 A 排首位，实际 %+v", stats)
				}
			} else if stats.ViewCount != 80 {
				t.Fatalf("期望单卡累计 80，实际 %d", stats.ViewCount)
			}
		})
	}
	longRange := requestTikTokStats(t, ctx, "stats/overall?startDate=2016-12-08&endDate=2026-12-15&groupBy=month", http.StatusOK)
	if len(longRange.DailyStats) != 121 || longRange.DailyStats[120].ViewCount != 5 {
		t.Fatalf("跨十年的按月趋势应有 121 个月，末月 5 次浏览，实际 %+v", longRange.DailyStats)
	}
	requestTikTokStats(t, ctx, "43/stats"+selected+"day", http.StatusNotFound)
	requestTikTokStats(t, context.Background(), "stats/overall", http.StatusInternalServerError)
	requestTikTokStats(t, context.Background(), "41/stats", http.StatusInternalServerError)
}

func TestTikTokCardStats_DefaultsAndInvalidFilters(t *testing.T) {
	database := setupTikTokCardTestDB(t)
	ctx := tenant.ContextWithDefault(context.Background())
	if err := database.WithContext(ctx).Create(&model.TikTokCard{Platform: model.CardPlatformTiktok, ID: 41, Title: "A"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"stats/overall", "41/stats"} {
		stats := requestTikTokStats(t, ctx, path, http.StatusOK)
		today := timeutil.StartOfBusinessDay(time.Now())
		if len(stats.DailyStats) != 7 || stats.DailyStats[0].Date != timeutil.BusinessDate(today.AddDate(0, 0, -6)) || stats.DailyStats[6].Date != timeutil.BusinessDate(today) {
			t.Fatalf("无参数请求应包含截至上海今天的七天，实际 %+v", stats.DailyStats)
		}
		for _, query := range []string{"startDate=2026-02-29", "endDate=bad", "startDate=2026-12-08&endDate=2026-12-07", "groupBy=quarter"} {
			t.Run(path+query, func(t *testing.T) { requestTikTokStats(t, ctx, path+"?"+query, http.StatusBadRequest) })
		}
	}
	requestTikTokStats(t, ctx, "0/stats", http.StatusBadRequest)
}

func TestTikTokCardStats_ActivityQueryBudgetAndFailures(t *testing.T) {
	database := setupTikTokCardTestDB(t)
	ctx := tenant.ContextWithDefault(context.Background())
	if err := database.WithContext(ctx).Create(&model.TikTokCard{Platform: model.CardPlatformTiktok, ID: 41, Title: "A"}).Error; err != nil {
		t.Fatal(err)
	}
	var reads int
	var failQuery string
	observe := func(query *gorm.DB) {
		if query.Statement.Table != "card_activities" {
			return
		}
		reads++
		_, recent := query.Statement.Clauses["LIMIT"]
		if (recent && failQuery == "recent") || (!recent && failQuery == "trend") {
			query.AddError(errors.New("synthetic failure"))
		}
	}
	if err := database.Callback().Query().Before("gorm:query").Register("tiktok:observe", observe); err != nil {
		t.Fatal(err)
	}
	if err := database.Callback().Row().Before("gorm:row").Register("tiktok:observe", observe); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"stats/overall", "41/stats"} {
		for _, failure := range []string{"", "trend", "recent"} {
			t.Run(path+"/"+failure, func(t *testing.T) {
				reads, failQuery = 0, failure
				status := http.StatusOK
				if failure != "" {
					status = http.StatusInternalServerError
				}
				requestTikTokStats(t, ctx, path+"?startDate=2026-01-01&endDate=2026-12-31&groupBy=day", status)
				if reads > 2 {
					t.Fatalf("趋势和最近活动最多查询两次，实际 %d 次", reads)
				}
			})
		}
	}
}
