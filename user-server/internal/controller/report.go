package controller

import (
	"net/http"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ReportController struct {
	svc *service.ReportService
}

func NewReportController(svc *service.ReportService) *ReportController {
	return &ReportController{svc: svc}
}

func reportRange(ctx *gin.Context) (time.Time, time.Time, bool) {
	now := time.Now()
	to := now
	from := now.AddDate(0, 0, -7)
	if v := ctx.Query("from"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, time.Local)
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		from = t
	}
	if v := ctx.Query("to"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, time.Local)
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		to = t.Add(24 * time.Hour)
	}
	if to.Sub(from) > 92*24*time.Hour || to.Before(from) {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

// @Tags     reports
// @Router   /api/reports/llm/overview [get]
func (c *ReportController) GetOverview(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "报表服务未装配")
		return
	}
	from, to, ok := reportRange(ctx)
	if !ok {
		response.Error(ctx, http.StatusBadRequest, "参数错误：from/to 非法或跨度超 92 天")
		return
	}
	data, err := c.svc.Overview(ctx.Request.Context(), from, to, ctx.Query("model"), ctx.Query("scenario"), ctx.Query("channel"), ctx.Query("source"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, data, "ok")
}

// @Tags     reports
// @Router   /api/reports/llm/timeseries [get]
func (c *ReportController) GetTimeseries(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "报表服务未装配")
		return
	}
	from, to, ok := reportRange(ctx)
	if !ok {
		response.Error(ctx, http.StatusBadRequest, "参数错误：from/to 非法或跨度超 92 天")
		return
	}
	data, err := c.svc.Timeseries(ctx.Request.Context(), from, to,
		ctx.Query("model"), ctx.Query("scenario"), ctx.Query("channel"), ctx.Query("source"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, data, "ok")
}

// @Tags     reports
// @Router   /api/reports/llm/breakdown [get]
func (c *ReportController) GetBreakdown(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "报表服务未装配")
		return
	}
	from, to, ok := reportRange(ctx)
	if !ok {
		response.Error(ctx, http.StatusBadRequest, "参数错误：from/to 非法或跨度超 92 天")
		return
	}
	data, err := c.svc.Breakdown(ctx.Request.Context(), from, to, ctx.Query("by"),
		ctx.Query("model"), ctx.Query("scenario"), ctx.Query("channel"), ctx.Query("source"))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(ctx, data, "ok")
}

// @Tags     reports
// @Router   /api/reports/llm/errors [get]
func (c *ReportController) GetErrors(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "报表服务未装配")
		return
	}
	from, to, ok := reportRange(ctx)
	if !ok {
		response.Error(ctx, http.StatusBadRequest, "参数错误：from/to 非法或跨度超 92 天")
		return
	}
	page, pageSize := 1, 20
	if v := ctx.Query("page"); v != "" {
		if n, err := atoiDefault(v, 1); err == nil && n > 0 {
			page = n
		}
	}
	if v := ctx.Query("page_size"); v != "" {
		if n, err := atoiDefault(v, 20); err == nil && n > 0 && n <= 100 {
			pageSize = n
		}
	}
	data, err := c.svc.ErrorReport(ctx.Request.Context(), from, to, ctx.Query("error_class"), dto.LLMUsageReportFilter{
		Model: ctx.Query("model"), Scenario: ctx.Query("scenario"), Channel: ctx.Query("channel"), Source: ctx.Query("source"),
	}, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, data, "ok")
}

func atoiDefault(s string, def int) (int, error) {
	if s == "" {
		return def, nil
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errNotNumber
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

type errNotNumberType struct{}

func (errNotNumberType) Error() string { return "not a number" }

var errNotNumber = errNotNumberType{}
