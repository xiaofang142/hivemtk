package controller

import (
	"errors"
	"net/http"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ChannelEditionController struct {
	svc *service.TenantEditionService
}

func NewChannelEditionController(svc *service.TenantEditionService) *ChannelEditionController {
	return &ChannelEditionController{svc: svc}
}

// @Summary 查询本租户版本类型（开源版/定制版）
// @Tags channel
// @Router /api/channels/edition [get]
func (c *ChannelEditionController) Get(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	view, err := c.svc.View(ctx.Request.Context(), tid)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, view, "ok")
}

// @Summary 设置本租户版本类型（仅管理员）
// @Tags channel
// @Router /api/channels/edition [put]
func (c *ChannelEditionController) Set(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var in dto.ChannelEditionSave
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if err := c.svc.Set(ctx.Request.Context(), tid, in.VersionType, currentStaffUserID(ctx)); err != nil {
		if errors.Is(err, service.ErrTenantEditionInvalid) {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
		response.ErrorFromDB(ctx, err, "更新版本类型失败")
		return
	}
	response.Success(ctx, nil, "更新成功")
}
