package controller

import (
	"errors"
	"io"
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
	svc     *service.FollowUpService
	records *FollowupRecordController
}

func NewFollowUpController(svc *service.FollowUpService) *FollowUpController {
	ctrl := &FollowUpController{svc: svc}
	if svc.Persistent() {
		ctrl.records = NewFollowupRecordController(svc)
	}
	return ctrl
}

func (c *FollowUpController) visible(ctx *gin.Context, plans []*service.Reminder) ([]*service.Reminder, error) {
	if c.records == nil || len(plans) == 0 {
		return plans, nil
	}
	return c.records.svc.VisiblePlans(ctx.Request.Context(), c.records.followupScope(ctx), plans)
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
	if err == nil {
		list, err = c.visible(ctx, list)
	}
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
	list, err := c.svc.ListPendingWithError(ctx.Request.Context(), owner, 0)
	if err == nil {
		list, err = c.visible(ctx, list)
	}
	if len(list) > limit {
		list = list[:limit]
	}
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
	if err == nil {
		list, err = c.visible(ctx, list)
	}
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
	case errors.Is(err, service.ErrFollowUpForbidden), errors.Is(err, service.ErrFollowupForbidden):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case strings.Contains(err.Error(), "不存在"):
		response.Error(ctx, http.StatusNotFound, "提醒不存在")
	case strings.Contains(err.Error(), "已处理"):
		response.Error(ctx, http.StatusConflict, "提醒已处理")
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
	if err := ctx.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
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
	var err error
	if c.records != nil {
		if _, ok := channelTenantID(ctx); !ok {
			return
		}
		scope := c.records.followupScope(ctx)
		err = c.records.svc.CompleteScoped(ctx.Request.Context(), scope, id, service.FollowUpResult(result), body.Note)
		service.RecordCRMAction(ctx.Request.Context(), scope, "complete", "followup_reminder", id, err == nil, "完成提醒并保存跟进记录")
		if err != nil {
			followupError(ctx, err)
			return
		}
	} else {
		err = c.svc.CompleteWithResultFor(ctx.Request.Context(), id, operatorID, isAdmin, service.FollowUpResult(result), body.Note)
	}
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
	if c.records != nil {
		if _, ok := channelTenantID(ctx); !ok {
			return
		}
		scope := c.records.followupScope(ctx)
		err := c.records.svc.CancelScoped(ctx.Request.Context(), scope, id)
		service.RecordCRMAction(ctx.Request.Context(), scope, "cancel", "followup_reminder", id, err == nil, "取消跟进计划")
		if err != nil {
			followupError(ctx, err)
			return
		}
	} else if err := c.svc.CancelFor(ctx.Request.Context(), id, operatorID, isAdmin); err != nil {
		writeErr(ctx, err, "取消跟进")
		return
	}
	response.Success(ctx, gin.H{"id": id, "status": "canceled"}, "ok")
}
