package controller

import (
	"errors"
	"net/http"
	"strconv"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func channelTenantID(ctx *gin.Context) (uint, bool) {
	tid, ok := tenant.FromContext(ctx.Request.Context())
	if !ok || tid == 0 {
		response.Error(ctx, http.StatusForbidden, "缺少租户上下文")
		return 0, false
	}
	return tid, true
}

func channelIDParam(ctx *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的渠道 ID")
		return 0, false
	}
	return uint(id), true
}

type ChannelCompatController struct {
	groups service.ChannelGroupService
}

func NewChannelCompatController(groups service.ChannelGroupService) *ChannelCompatController {
	return &ChannelCompatController{groups: groups}
}

func (c *ChannelCompatController) List(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	rows, err := c.groups.ListOptions(ctx.Request.Context(), tid, dto.ChannelListQuery{Keyword: ctx.Query("keyword")})
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询渠道失败")
		return
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *ChannelCompatController) Options(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	enabled := true
	rows, err := c.groups.ListOptions(ctx.Request.Context(), tid, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询渠道下拉失败")
		return
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *ChannelCompatController) Get(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	id, ok := channelIDParam(ctx)
	if !ok {
		return
	}
	row, err := c.groups.GetOption(ctx.Request.Context(), tid, id)
	if err != nil {
		if errors.Is(err, service.ErrChannelGroupNotFound) {
			response.Error(ctx, http.StatusNotFound, "渠道不存在")
			return
		}
		response.ErrorFromDB(ctx, err, "查询渠道失败")
		return
	}
	response.Success(ctx, row, "ok")
}

func (c *ChannelCompatController) LegacyWrite(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	response.Success(ctx, nil, "ok")
}
