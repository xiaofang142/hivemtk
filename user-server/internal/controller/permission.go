package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type PermissionAuditController struct {
	svc *service.AuthorizationService
}

func NewPermissionAuditController() *PermissionAuditController {
	return &PermissionAuditController{svc: service.NewAuthorizationService()}
}

// @Summary      查询权限变更审计日志（按人/动作筛选）
// @Tags      permission
// @Router    /api/system/permissions/audit-logs [get]
func (ctrl *PermissionAuditController) ListAuditLogs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 64)
	action := c.Query("action")

	req := &service.ListAuditLogsRequest{
		Action:   action,
		Page:     page,
		PageSize: size,
	}
	if userID > 0 {
		req.UserID = uint(userID)
	}

	resp, err := ctrl.svc.ListAuditLogs(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	p := req.Page
	if p < 1 {
		p = 1
	}
	s := req.PageSize
	if s <= 0 {
		s = 20
	}
	if s > 100 {
		s = 100
	}
	response.SuccessWithPage(c, resp.List, int64(p), int64(s), resp.Total)
}
