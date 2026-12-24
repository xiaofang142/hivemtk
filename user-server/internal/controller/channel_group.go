package controller

import (
	"errors"
	"net/http"
	"strconv"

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
	_, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	row, err := c.svc.GetByCode(ctx.Request.Context(), ctx.Param("group_code"))
	if err != nil {
		if errors.Is(err, service.ErrChannelGroupNotFound) {
			response.Error(ctx, http.StatusNotFound, "渠道分组不存在")
			return
		}
		response.ErrorFromDB(ctx, err, "查询渠道分组失败")
		return
	}
	response.Success(ctx, row, "ok")
}
