package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type FollowUpController struct {
	svc *service.FollowUpService
}

func NewFollowUpController(svc *service.FollowUpService) *FollowUpController {
	return &FollowUpController{svc: svc}
}

func requireOwner(ctx *gin.Context) (string, bool) {
	if ctx.GetString("role") != "admin" {
		op, ok := contextOperatorID(ctx)
		if !ok {
			response.Error(ctx, http.StatusUnauthorized, "未登录或无权访问")
			return "", false
		}
		return op, true
	}
	owner := ctx.Query("owner_id")
	if owner == "" {
		response.Error(ctx, http.StatusBadRequest, "owner_id 必填（管理员需显式指定跟进负责人）")
		return "", false
	}
	return owner, true
}

// @Summary      跟进服务未装配
// @Tags      follow-up
// @Router    /api/followups/today [get]
func (c *FollowUpController) GetToday(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务未装配")
		return
	}
	owner, ok := requireOwner(ctx)
	if !ok {
		return
	}
	date := time.Now()
	if raw := ctx.Query("date"); raw != "" {
		parsed, err := timeutil.ParseBusinessDate(raw)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "date 格式非法：需为 YYYY-MM-DD")
			return
		}
		date = parsed
	}
	list, err := c.svc.GetDailyCalendarWithError(ctx.Request.Context(), owner, date)
	if err != nil {
		logger.Errorf("[followup] 读取今日跟进失败: %v", err)
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务暂不可用")
		return
	}
	response.Success(ctx, gin.H{
		"date": timeutil.BusinessDate(date),
		"list": list,
	}, "ok")
}

// @Summary      跟进服务未装配
// @Tags      follow-up
// @Router    /api/followups/pending [get]
func (c *FollowUpController) GetPending(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务未装配")
		return
	}
	owner, ok := requireOwner(ctx)
	if !ok {
		return
	}
	limit := 50
	if raw := ctx.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			response.Error(ctx, http.StatusBadRequest, "limit 必须是 1-500 之间的整数")
			return
		}
		limit = n
	}
	list, err := c.svc.ListPendingWithError(ctx.Request.Context(), owner, limit)
	if err != nil {
		logger.Errorf("[followup] 读取待跟进失败: %v", err)
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务暂不可用")
		return
	}
	response.Success(ctx, gin.H{"list": list}, "ok")
}

// @Summary      跟进服务未装配
// @Tags      follow-up
// @Router    /api/followups/overdue [get]
func (c *FollowUpController) GetOverdue(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务未装配")
		return
	}
	owner, ok := requireOwner(ctx)
	if !ok {
		return
	}
	list, err := c.svc.ListOverdueWithError(ctx.Request.Context(), owner)
	if err != nil {
		logger.Errorf("[followup] 读取逾期跟进失败: %v", err)
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务暂不可用")
		return
	}
	response.Success(ctx, gin.H{"list": list}, "ok")
}

var followupResults = map[string]bool{
	"contacted":   true,
	"interested":  true,
	"quoted":      true,
	"converted":   true,
	"rejected":    true,
	"lost":        true,
	"no_response": true,
}

func writeErr(ctx *gin.Context, err error, action string) {
	switch {
	case strings.Contains(err.Error(), "不存在"):
		response.Error(ctx, http.StatusNotFound, err.Error())
	case strings.Contains(err.Error(), "已处理"):
		response.Error(ctx, http.StatusConflict, err.Error())
	default:
		response.Error(ctx, http.StatusInternalServerError, action+"失败")
	}
}

// @Summary      跟进服务未装配
// @Tags      follow-up
// @Router    /api/followups/{id}/complete [post]
func (c *FollowUpController) Complete(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务未装配")
		return
	}
	id := ctx.Param("id")
	if id == "" {
		response.Error(ctx, http.StatusBadRequest, "id 必须是数字跟进 ID")
		return
	}
	var body struct {
		Result string `json:"result"`
		Note   string `json:"note"`
	}
	_ = ctx.ShouldBindJSON(&body)
	result := body.Result
	if result == "" {
		result = string(service.FollowUpResultContacted)
	}
	if !followupResults[result] {
		response.Error(ctx, http.StatusBadRequest, "result 只能是 contacted / interested / quoted / converted / rejected / lost / no_response")
		return
	}
	operatorID, ok := contextOperatorID(ctx)
	if !ok {
		response.Error(ctx, http.StatusUnauthorized, "未登录或无权访问")
		return
	}
	isAdmin := ctx.GetString("role") == "admin" || ctx.GetString("role") == "super_admin"
	err := c.svc.CompleteWithResultFor(ctx.Request.Context(), id, operatorID, isAdmin, service.FollowUpResult(result), body.Note)
	if err != nil {
		writeErr(ctx, err, "完成跟进")
		return
	}
	response.Success(ctx, gin.H{"id": id, "status": "done"}, "ok")
}

// @Summary      跟进服务未装配
// @Tags      follow-up
// @Router    /api/followups/{id}/cancel [post]
func (c *FollowUpController) Cancel(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "跟进服务未装配")
		return
	}
	id := ctx.Param("id")
	if id == "" {
		response.Error(ctx, http.StatusBadRequest, "id 必须是数字跟进 ID")
		return
	}
	operatorID, ok := contextOperatorID(ctx)
	if !ok {
		response.Error(ctx, http.StatusUnauthorized, "未登录或无权访问")
		return
	}
	isAdmin := ctx.GetString("role") == "admin" || ctx.GetString("role") == "super_admin"
	if err := c.svc.CancelFor(ctx.Request.Context(), id, operatorID, isAdmin); err != nil {
		writeErr(ctx, err, "取消跟进")
		return
	}
	response.Success(ctx, gin.H{"id": id, "status": "canceled"}, "ok")
}
