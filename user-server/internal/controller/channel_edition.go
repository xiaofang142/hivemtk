package controller

import (
	"context"
	"errors"
	"net/http"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ChannelEditionController struct {
	svc service.TenantEditionService
}

func NewChannelEditionController(svc service.TenantEditionService) *ChannelEditionController {
	return &ChannelEditionController{svc: svc}
}

// @Summary 读取本租户版本类型（当前生效值与来源）
// @Tags channel
// @Router /api/channels/edition [get]
func (c *ChannelEditionController) Get(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	status, err := c.status(ctx.Request.Context(), tenantID)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "ok")
}

// @Summary 修改本租户版本类型（开源版/定制版）
// @Tags channel
// @Router /api/channels/edition [put]
func (c *ChannelEditionController) Update(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var in dto.ChannelEditionSave
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if err := c.svc.Save(ctx.Request.Context(), tenantID, in.VersionType, ctx.GetUint("user_id")); err != nil {
		c.respondError(ctx, err, "保存版本类型失败")
		return
	}
	status, err := c.status(ctx.Request.Context(), tenantID)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "保存成功")
}

// @Summary 恢复本租户版本类型为平台默认
// @Tags channel
// @Router /api/channels/edition [delete]
func (c *ChannelEditionController) Reset(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	if err := c.svc.Reset(ctx.Request.Context(), tenantID); err != nil {
		c.respondError(ctx, err, "恢复版本类型失败")
		return
	}
	status, err := c.status(ctx.Request.Context(), tenantID)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "已恢复跟随平台")
}

func (c *ChannelEditionController) status(ctx context.Context, tenantID uint) (*dto.ChannelEditionStatus, error) {
	local, hasLocal, err := c.svc.Local(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	heartbeat := edition.Current()
	heartbeatConfirmed := edition.Confirmed()
	effective := heartbeat
	source := edition.SourceDefault
	if heartbeatConfirmed {
		source = edition.SourceHeartbeat
	}
	if hasLocal {
		effective = local
		source = edition.SourceLocal
	}
	return &dto.ChannelEditionStatus{
		Effective:          effective,
		Source:             source,
		Local:              local,
		HasLocal:           hasLocal,
		Heartbeat:          heartbeat,
		HeartbeatConfirmed: heartbeatConfirmed,
		Options:            []string{edition.TypeOpensource, edition.TypeCustom},
	}, nil
}

func (c *ChannelEditionController) respondError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrTenantEditionValueInvalid):
		response.Error(ctx, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrTenantEditionTenantAbsent):
		response.Error(ctx, http.StatusForbidden, err.Error())
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}
