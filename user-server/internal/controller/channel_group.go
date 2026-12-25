package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ChannelGroupController struct {
	svc service.ChannelGroupService
}

func NewChannelGroupController(svc service.ChannelGroupService) *ChannelGroupController {
	return &ChannelGroupController{svc: svc}
}

func channelGroupListEnabled(ctx *gin.Context) *bool {
	raw := ctx.Query("enabled")
	if raw == "" {
		return nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return nil
	}
	return &enabled
}

func channelGroupWriteError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrChannelGroupInvalid):
		response.Error(ctx, http.StatusBadRequest, "渠道分组参数错误")
	case errors.Is(err, service.ErrChannelGroupNotFound):
		response.Error(ctx, http.StatusNotFound, "渠道分组不存在")
	case errors.Is(err, service.ErrChannelGroupExists):
		response.Error(ctx, http.StatusConflict, "渠道分组已存在")
	case errors.Is(err, service.ErrChannelGroupInUse):
		response.Error(ctx, http.StatusConflict, "渠道分组正在使用，无法删除")
	case errors.Is(err, service.ErrChannelGroupProtected):
		response.Error(ctx, http.StatusBadRequest, "内置渠道分组不可删除")
	case errors.Is(err, service.ErrChannelAccountInvalid):
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}

func (c *ChannelGroupController) List(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	rows, err := c.svc.List(ctx.Request.Context(), tid, ctx.Query("keyword"), channelGroupListEnabled(ctx))
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询渠道分组失败")
		return
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *ChannelGroupController) Options(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	enabled := true
	rows, err := c.svc.List(ctx.Request.Context(), tid, ctx.Query("keyword"), &enabled)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询渠道分组下拉失败")
		return
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *ChannelGroupController) Get(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	row, err := c.svc.GetByCodeForTenant(ctx.Request.Context(), tid, ctx.Param("group_code"))
	if err != nil {
		channelGroupWriteError(ctx, err, "查询渠道分组失败")
		return
	}
	response.Success(ctx, row, "ok")
}

func (c *ChannelGroupController) SetTenantEnabled(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode := strings.TrimSpace(ctx.Param("group_code"))
	var in dto.ChannelToggleSave
	if groupCode == "" || ctx.ShouldBindJSON(&in) != nil || in.Enabled == nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	err := c.svc.SetTenantEnabledByCode(ctx.Request.Context(), tid, groupCode, *in.Enabled)
	recordGrantAction(ctx, "tenant_enabled", "channel_group", groupCode, err == nil, "enabled="+strconv.FormatBool(in.Enabled != nil && *in.Enabled))
	if err != nil {
		channelGroupWriteError(ctx, err, "更新渠道分组开关失败")
		return
	}
	response.Success(ctx, nil, "更新成功")
}

func (c *ChannelGroupController) Create(ctx *gin.Context) {
	var in dto.ChannelGroupSave
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.svc.Create(ctx.Request.Context(), &in)
	resourceID := strings.ToLower(strings.TrimSpace(in.GroupCode))
	if row != nil {
		resourceID = row.GroupCode
	}
	recordGrantAction(ctx, "create", "channel_group", resourceID, err == nil, "group_code="+resourceID)
	if err != nil {
		channelGroupWriteError(ctx, err, "创建渠道分组失败")
		return
	}
	response.Success(ctx, row, "创建成功")
}

func (c *ChannelGroupController) Update(ctx *gin.Context) {
	var in dto.ChannelGroupSave
	if ctx.ShouldBindJSON(&in) != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	groupCode := strings.TrimSpace(ctx.Param("group_code"))
	if groupCode == "" {
		groupCode = strings.TrimSpace(in.GroupCode)
	}
	if groupCode == "" {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.svc.Update(ctx.Request.Context(), groupCode, &in)
	recordGrantAction(ctx, "update", "channel_group", groupCode, err == nil, "group_code="+groupCode)
	if err != nil {
		channelGroupWriteError(ctx, err, "更新渠道分组失败")
		return
	}
	response.Success(ctx, row, "更新成功")
}

func (c *ChannelGroupController) Delete(ctx *gin.Context) {
	groupCode := strings.TrimSpace(ctx.Param("group_code"))
	if groupCode == "" {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	err := c.svc.Delete(ctx.Request.Context(), groupCode)
	recordGrantAction(ctx, "delete", "channel_group", groupCode, err == nil, "group_code="+groupCode)
	if err != nil {
		channelGroupWriteError(ctx, err, "删除渠道分组失败")
		return
	}
	response.Success(ctx, nil, "删除成功")
}
