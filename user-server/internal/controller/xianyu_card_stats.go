package controller

import (
	"net/http"
	"strconv"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils/response"
	cardsvc "hivemtk-user/internal/service/cards"

	"github.com/gin-gonic/gin"
)

type XianyuCardStatsController struct {
	service cardsvc.XianyuCardStatsService
}

func NewXianyuCardStatsController(service cardsvc.XianyuCardStatsService) *XianyuCardStatsController {
	return &XianyuCardStatsController{
		service: service,
	}
}

func xianyuStatsFilter(ctx *gin.Context) (dto.XianyuCardOverallStatsRequest, bool) {
	filter := dto.XianyuCardOverallStatsRequest{GroupBy: ctx.DefaultQuery("group_by", "day")}
	if filter.GroupBy != "day" && filter.GroupBy != "week" && filter.GroupBy != "month" {
		return filter, false
	}
	end := timeutil.StartOfBusinessDay(time.Now())
	var err error
	if value := ctx.Query("end_date"); value != "" {
		end, err = cardsvc.ParseXianyuStatsDate(value)
		if err != nil || end.Year() > 9999 {
			return filter, false
		}
	}
	start := end.AddDate(0, 0, -7)
	if value := ctx.Query("start_date"); value != "" {
		start, err = cardsvc.ParseXianyuStatsDate(value)
		if err != nil {
			return filter, false
		}
	}
	if start.Year() < 1 || start.After(end) {
		return filter, false
	}
	filter.StartDate = timeutil.BusinessDate(start)
	filter.EndDate = timeutil.BusinessDate(end)
	return filter, true
}

func xianyuStatsChart(daily []dto.StatsByDate, groupBy string) (gin.H, error) {
	trend, err := cardsvc.XianyuStatsTrend(daily, groupBy)
	if err != nil {
		return nil, err
	}
	dates := make([]string, len(trend))
	views := make([]int, len(trend))
	clicks := make([]int, len(trend))
	shares := make([]int, len(trend))
	for index, period := range trend {
		dates[index] = period.Date
		views[index] = period.Views
		clicks[index] = period.Clicks
		shares[index] = period.Shares
	}
	return gin.H{"dates": dates, "views": views, "clicks": clicks, "shares": shares}, nil
}

// @Summary      获取闲鱼卡片统计数据
// @Tags      xianyu-card-stats
// @Router    /api/xianyu-card/stats/{id} [get]
func (c *XianyuCardStatsController) GetCardStats(ctx *gin.Context) {
	cardID, err := strconv.ParseUint(ctx.Param("id"), 10, strconv.IntSize)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidIDFormat)
		return
	}
	filter, valid := xianyuStatsFilter(ctx)
	if !valid {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}

	raw, err := c.service.GetCardStatsRaw(ctx.Request.Context(), uint(cardID), filter.StartDate, filter.EndDate)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, response.ErrGetFailed)
		return
	}
	chart, err := xianyuStatsChart(raw.StatsByDate, filter.GroupBy)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, response.ErrGetFailed)
		return
	}

	totalViews := raw.Views
	totalClicks := raw.Clicks
	totalShares := raw.Shares
	clickRate := 0.0
	if totalViews > 0 {
		clickRate = float64(totalClicks) / float64(totalViews)
	}

	pageStr := ctx.DefaultQuery("page", "1")
	sizeStr := ctx.DefaultQuery("page_size", "10")
	page, _ := strconv.Atoi(pageStr)
	pageSize, _ := strconv.Atoi(sizeStr)
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	start := len(raw.StatsByDate)
	if page-1 <= start/pageSize {
		start = (page - 1) * pageSize
	}
	end := start + min(pageSize, len(raw.StatsByDate)-start)
	details := make([]gin.H, 0, end-start)
	for _, d := range raw.StatsByDate[start:end] {
		cr := 0.0
		if d.Views > 0 {
			cr = float64(d.Clicks) / float64(d.Views)
		}
		details = append(details, gin.H{
			"date":            d.Date,
			"views":           d.Views,
			"clicks":          d.Clicks,
			"shares":          d.Shares,
			"click_rate":      cr,
			"unique_visitors": 0,
		})
	}

	response.Success(ctx, gin.H{
		"stats": gin.H{
			"total_views":  totalViews,
			"total_clicks": totalClicks,
			"total_shares": totalShares,
			"click_rate":   clickRate,
		},
		"chart": chart,
		"details": gin.H{
			"list":      details,
			"total":     len(raw.StatsByDate),
			"page":      page,
			"page_size": pageSize,
		},
	}, response.ErrGetSuccess)
}

// @Summary      获取闲鱼卡片整体统计
// @Tags      xianyu-card-stats
// @Router    /api/xianyu-card/overall-stats [get]
func (c *XianyuCardStatsController) GetOverallStats(ctx *gin.Context) {
	filter, valid := xianyuStatsFilter(ctx)
	if !valid {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	stats, err := c.service.GetOverallStatsRaw(ctx.Request.Context(), filter.StartDate, filter.EndDate)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, response.ErrGetFailed)
		return
	}
	chart, err := xianyuStatsChart(stats.StatsByDate, filter.GroupBy)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, response.ErrGetFailed)
		return
	}

	overall := gin.H{
		"total_cards":  int(stats.TotalCards),
		"active_cards": int(stats.ActiveCards),
		"total_views":  stats.TotalViewCount,
		"total_clicks": stats.TotalClickCount,
		"total_shares": stats.TotalShareCount,
	}

	ranking := make([]gin.H, len(stats.TopCards))
	for i, p := range stats.TopCards {
		ranking[i] = gin.H{
			"id":          p.ID,
			"title":       p.Title,
			"view_count":  p.ViewCount,
			"click_count": 0,
			"click_rate":  0,
		}
	}

	response.Success(ctx, gin.H{
		"overall": overall,
		"chart":   chart,
		"ranking": ranking,
	}, response.ErrGetSuccess)
}
