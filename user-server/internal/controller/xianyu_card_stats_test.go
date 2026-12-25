package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service/cards"

	"github.com/gin-gonic/gin"
)

type xianyuTrendResponse struct {
	Dates  []string
	Views  []int
	Clicks []int
	Shares []int
}

type xianyuStatsResponse struct {
	Chart   xianyuTrendResponse
	Overall map[string]int
	Stats   map[string]float64
	Ranking []struct {
		ID        uint
		ViewCount int `json:"view_count"`
	}
	Details struct {
		Page     int
		PageSize int `json:"page_size"`
		Total    int
		List     []struct {
			Date           string
			Views          int
			Clicks         int
			Shares         int
			ClickRate      float64 `json:"click_rate"`
			UniqueVisitors *int    `json:"unique_visitors"`
		}
	}
}

func requestXianyuStats(t *testing.T, ctx context.Context, router *gin.Engine, path string, status int) xianyuStatsResponse {
	t.Helper()
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/xianyu/stats/"+path, nil).WithContext(ctx))
	var result struct {
		Code  json.RawMessage
		Stats xianyuStatsResponse `json:"data"`
	}
	if recorder.Code != status || json.Unmarshal(recorder.Body.Bytes(), &result) != nil || len(result.Code) == 0 || (string(result.Code) == "0") != (status == http.StatusOK) {
		t.Fatalf("%s 期望 HTTP %d，实际 %d %s", path, status, recorder.Code, recorder.Body.String())
	}
	return result.Stats
}

func TestXianyuCardStats_ShanghaiTrendsAndDailyPages(t *testing.T) {
	database := setupXianyuTrackTestDB(t)
	ctx := tenant.ContextWithDefault(context.Background())
	controller := NewXianyuCardStatsController(cards.NewXianyuCardStatsService(database))
	router := gin.New()
	router.GET("/api/xianyu/stats/overall", controller.GetOverallStats)
	router.GET("/api/xianyu/stats/card/:id", controller.GetCardStats)
	if err := database.WithContext(ctx).Create(&[]model.XianyuCard{
		{Platform: model.CardPlatformXianyu, ID: 41, Title: "A", IsActive: true, ViewCount: 91},
		{Platform: model.CardPlatformXianyu, ID: 42, Title: "B", IsActive: true},
	}).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("missing-card", func(t *testing.T) {
		requestXianyuStats(t, ctx, router, "card/99999", http.StatusNotFound)
	})
	addActivity := func(id uint, action, timestamp string) {
		t.Helper()
		at, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Create(&model.XianyuCardActivity{Platform: model.CardPlatformXianyu, CardID: id, ActivityType: action, CreatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	addActivity(41, "view", "2026-11-29T16:00:00Z")
	addActivity(41, "click", "2026-11-30T16:00:00Z")
	addActivity(41, "share", "2026-12-01T15:59:59.999999Z")
	addActivity(41, "view", "2026-12-01T16:00:00Z")
	addActivity(41, "view", "2026-12-30T15:59:59.999999Z")
	addActivity(41, "view", "2026-12-30T16:00:00Z")
	addActivity(41, "share", "2026-12-31T15:59:59Z")
	addActivity(41, "click", "2026-12-31T16:00:00Z")
	addActivity(41, "view", "2027-01-03T15:59:58Z")
	addActivity(41, "click", "2027-01-03T15:59:59Z")
	addActivity(41, "share", "2027-01-03T16:00:00Z")
	addActivity(42, "view", "2027-01-04T00:00:00Z")
	addActivity(41, "view", "2027-01-04T15:59:59.999999Z")
	addActivity(41, "view", "2027-01-04T16:00:00Z")
	const window = "?start_date=2026-12-31&end_date=2027-01-04&page=2&page_size=1&group_by="
	for _, test := range []struct {
		path string
		want xianyuTrendResponse
	}{
		{"card/41" + window + "day", xianyuTrendResponse{[]string{"2026-12-31", "2027-01-01", "2027-01-03", "2027-01-04"}, []int{1, 0, 1, 1}, []int{0, 1, 1, 0}, []int{1, 0, 0, 1}}},
		{"card/41" + window + "week", xianyuTrendResponse{[]string{"2026-12-28", "2027-01-04"}, []int{2, 1}, []int{2, 0}, []int{1, 1}}},
		{"card/41" + window + "month", xianyuTrendResponse{[]string{"2026-12", "2027-01"}, []int{1, 2}, []int{0, 2}, []int{1, 1}}},
		{"overall" + window + "day", xianyuTrendResponse{[]string{"2026-12-31", "2027-01-01", "2027-01-03", "2027-01-04"}, []int{1, 0, 1, 2}, []int{0, 1, 1, 0}, []int{1, 0, 0, 1}}},
		{"overall" + window + "week", xianyuTrendResponse{[]string{"2026-12-28", "2027-01-04"}, []int{2, 2}, []int{2, 0}, []int{1, 1}}},
		{"overall" + window + "month", xianyuTrendResponse{[]string{"2026-12", "2027-01"}, []int{1, 3}, []int{0, 2}, []int{1, 1}}},
	} {
		t.Run(test.path, func(t *testing.T) {
			stats := requestXianyuStats(t, ctx, router, test.path, http.StatusOK)
			if !reflect.DeepEqual(stats.Chart, test.want) {
				t.Errorf("期望趋势 %+v，实际 %+v", test.want, stats.Chart)
			}
			if strings.HasPrefix(test.path, "overall") {
				if !reflect.DeepEqual(stats.Overall, map[string]int{"total_cards": 2, "active_cards": 2, "total_views": 4, "total_clicks": 2, "total_shares": 2}) || len(stats.Ranking) != 2 || stats.Ranking[0].ID != 41 || stats.Ranking[0].ViewCount != 3 {
					t.Fatalf("总览累计或排行错误 %+v", stats)
				}
				return
			}
			if !reflect.DeepEqual(stats.Stats, map[string]float64{"total_views": 3, "total_clicks": 2, "total_shares": 2, "click_rate": 2.0 / 3}) {
				t.Fatalf("单卡累计错误 %+v", stats.Stats)
			}
			page := stats.Details
			if page.Total != 4 || page.Page != 2 || page.PageSize != 1 || len(page.List) != 1 {
				t.Fatalf("期望四个活动日中的第 2 页，每页 1 行，实际 %+v", page)
			}
			row := page.List[0]
			if row.Date != "2027-01-03T00:00:00Z" || row.Views != 1 || row.Clicks != 1 || row.Shares != 0 || row.ClickRate != 1 || row.UniqueVisitors == nil {
				t.Fatalf("期望按日倒序的 1 月 3 日明细，实际 %+v", row)
			}
		})
	}
	for _, path := range []string{"overall", "card/41"} {
		t.Run(path+"/legacy", func(t *testing.T) {
			for _, test := range []struct {
				start, legacyStart string
				want               xianyuTrendResponse
			}{
				{"2026-11-30", "2026-11-29T16:00:00.000Z", xianyuTrendResponse{[]string{"2026-11", "2026-12"}, []int{1, 0}, []int{0, 1}, []int{0, 1}}},
				{"2026-12-01", "2026-11-30T16:00:00.000Z", xianyuTrendResponse{[]string{"2026-12"}, []int{0}, []int{1}, []int{1}}},
			} {
				t.Run(test.start, func(t *testing.T) {
					legacy := requestXianyuStats(t, ctx, router, path+"?start_date="+test.legacyStart+"&end_date=2026-11-30T16:00:00.000Z&group_by=month", http.StatusOK)
					selected := requestXianyuStats(t, ctx, router, path+"?start_date="+test.start+"&end_date=2026-12-01&group_by=month", http.StatusOK)
					if !reflect.DeepEqual(legacy, selected) || !reflect.DeepEqual(legacy.Chart, test.want) {
						t.Fatalf("上海日历与旧时间戳应返回相同趋势 %+v，实际 %+v 和 %+v", test.want, selected, legacy)
					}
				})
			}
		})
		t.Run(path+"/empty", func(t *testing.T) {
			stats := requestXianyuStats(t, ctx, router, path+"?start_date=2027-01-02&end_date=2027-01-02&group_by=month&page=3&page_size=20", http.StatusOK)
			if !reflect.DeepEqual(stats.Chart, xianyuTrendResponse{[]string{}, []int{}, []int{}, []int{}}) {
				t.Fatalf("期望空趋势数组，实际 %+v", stats.Chart)
			}
			if path == "overall" && (stats.Overall["total_cards"] != 2 || stats.Ranking == nil || len(stats.Ranking) != 0) {
				t.Fatalf("无活动时应保留卡片数及空排行，实际 %+v", stats)
			}
			if path == "card/41" && (stats.Details.Page != 3 || stats.Details.PageSize != 20 || stats.Details.Total != 0 || stats.Details.List == nil || len(stats.Details.List) != 0) {
				t.Fatalf("无活动时应保留空分页，实际 %+v", stats.Details)
			}
		})
		for _, query := range []string{"start_date=2026-02-29", "end_date=bad", "start_date=2027-01-03&end_date=2027-01-02", "group_by=quarter"} {
			t.Run(path+query, func(t *testing.T) {
				requestXianyuStats(t, ctx, router, path+"?"+query, http.StatusBadRequest)
			})
		}
		t.Run(path+"/cancelled", func(t *testing.T) {
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			requestXianyuStats(t, cancelled, router, path, http.StatusInternalServerError)
		})
	}
}
