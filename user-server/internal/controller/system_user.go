package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

// SystemUserAdminController 人员管理控制器（阶段 4 新增）
type SystemUserAdminController struct {
	svc           *service.SystemUserService
	authorization *service.AuthorizationService
}

func NewSystemUserAdminController() *SystemUserAdminController {
	return &SystemUserAdminController{
		svc:           service.NewSystemUserService(),
		authorization: service.NewAuthorizationService(),
	}
}

func extractActorID(c *gin.Context) (uint, bool) {
	v, ok := c.Get("user_id")
	if !ok || v == nil {
		response.Error(c, http.StatusUnauthorized, "未授权，请先登录")
		return 0, false
	}
	switch val := v.(type) {
	case uint:
		return val, true
	case int:
		if val < 0 {
			response.Error(c, http.StatusUnauthorized, "user_id 非法")
			return 0, false
		}
		return uint(val), true
	case int64:
		if val < 0 {
			response.Error(c, http.StatusUnauthorized, "user_id 非法")
			return 0, false
		}
		return uint(val), true
	case float64:
		if val < 0 {
			response.Error(c, http.StatusUnauthorized, "user_id 非法")
			return 0, false
		}
		return uint(val), true
	default:
		response.Error(c, http.StatusUnauthorized, "user_id 类型错误")
		return 0, false
	}
}

func parseSysUserIDParam(c *gin.Context, paramName string) (uint, bool) {
	raw := c.Param(paramName)
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "无效的 ID")
		return 0, false
	}
	return uint(id), true
}

func writeServiceError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, service.ErrUserNotFound) {
		response.NotFound(c, "用户不存在")
		return
	}
	if errors.Is(err, service.ErrInvalidInput) || errors.Is(err, service.ErrInitialAdminProtected) {
		response.Error(c, http.StatusBadRequest, serviceErrorMessage(err))
		return
	}
	response.ErrorFromDB(c, err, "操作失败，请稍后重试")
}

func serviceErrorMessage(err error) string {
	msg := err.Error()
	for _, sentinel := range []error{service.ErrInvalidInput, service.ErrInitialAdminProtected} {
		msg = strings.TrimSuffix(msg, ": "+sentinel.Error())
	}
	return msg
}

// @Summary      分页查询系统用户（关键字/角色筛选）
// @Tags      system-user-admin
// @Router    /api/system/users [get]
// GetUsers GET /api/system/users
//
// Query：keyword / role / page / size
func (c *SystemUserAdminController) GetUsers(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(ctx.DefaultQuery("size", "20"))
	req := &service.GetUsersRequest{
		Keyword: ctx.Query("keyword"),
		Role:    ctx.Query("role"),
		Page:    page,
		Size:    size,
	}
	resp, err := c.svc.GetUsersAdmin(ctx.Request.Context(), req)
	if err != nil {
		writeServiceError(ctx, err)
		return
	}
	p := req.Page
	if p < 1 {
		p = 1
	}
	s := req.Size
	if s <= 0 {
		s = 20
	}
	if s > 100 {
		s = 100
	}
	response.SuccessWithPage(ctx, resp.List, int64(p), int64(s), resp.Total)
}

func (c *SystemUserAdminController) GetStats(ctx *gin.Context) {
	stats, err := c.svc.GetStatsAdmin(ctx.Request.Context())
	if err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, stats, "获取账号统计成功")
}

// @Summary GET /api/system/users/:id
// @Tags      system-user-admin
// @Router    /api/system/users/{id} [get]
// GetByID GET /api/system/users/:id
func (c *SystemUserAdminController) GetByID(ctx *gin.Context) {
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	user, err := c.svc.GetByIDAdmin(ctx.Request.Context(), id)
	if err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, user, "获取账号详情成功")
}

// @Summary POST /api/system/users
// @Tags      system-user-admin
// @Router    /api/system/users [post]
// Create POST /api/system/users
func (c *SystemUserAdminController) Create(ctx *gin.Context) {
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}
	var req service.CreateUserByAdminRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	user, err := c.svc.CreateByAdmin(ctx.Request.Context(), actorID, &req)
	if err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, user, "账号创建成功")
}

// @Summary PUT /api/system/users/:id
// @Tags      system-user-admin
// @Router    /api/system/users/{id} [put]
// Update PUT /api/system/users/:id
func (c *SystemUserAdminController) Update(ctx *gin.Context) {
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	var req service.UpdateUserByAdminRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	user, err := c.svc.UpdateByAdmin(ctx.Request.Context(), actorID, id, &req)
	if err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, user, "账号更新成功")
}

// @Summary      启用或禁用账号
// @Tags      system-user-admin
// @Router    /api/system/users/{id}/enabled [put]
func (c *SystemUserAdminController) SetEnabled(ctx *gin.Context) {
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}

	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !response.BindJSON(ctx, &req) {
		return
	}

	if err := c.authorization.SetEnabled(ctx.Request.Context(), actorID, id, req.Enabled); err != nil {
		writeServiceError(ctx, err)
		return
	}

	action := "启用"
	if !req.Enabled {
		action = "禁用"
	}
	response.Success(ctx, nil, "账号"+action+"成功")
}

// @Summary      重置账号密码
// @Tags      system-user-admin
// @Router    /api/system/users/{id}/password [put]
func (c *SystemUserAdminController) ResetPassword(ctx *gin.Context) {
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}

	var req struct {
		Password string `json:"password"`
	}
	if !response.BindJSON(ctx, &req) {
		return
	}
	if req.Password == "" {
		response.Error(ctx, http.StatusBadRequest, "新密码不能为空")
		return
	}

	if err := c.authorization.ResetPassword(ctx.Request.Context(), actorID, id, req.Password); err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, nil, "密码重置成功")
}

// @Summary DELETE /api/system/users/:id
// @Tags      system-user-admin
// @Router    /api/system/users/{id} [delete]
// Delete DELETE /api/system/users/:id
func (c *SystemUserAdminController) Delete(ctx *gin.Context) {
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	if err := c.svc.DeleteByAdmin(ctx.Request.Context(), actorID, id); err != nil {
		writeServiceError(ctx, err)
		return
	}
	response.Success(ctx, nil, "账号删除成功")
}
