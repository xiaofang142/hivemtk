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
	status, err := c.status(ctx.Request.Context(), tid)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "ok")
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
		c.respondError(ctx, err, "更新版本类型失败")
		return
	}
	// 保存后直接回显三态，前端无需再发一次 GET，避免读到旧缓存。
	status, err := c.status(ctx.Request.Context(), tid)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "更新成功")
}

// @Summary 恢复本租户版本类型为平台默认（清除本地设置）
// @Tags channel
// @Router /api/channels/edition [delete]
func (c *ChannelEditionController) Reset(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	if _, err := c.svc.Reset(ctx.Request.Context(), tid); err != nil {
		c.respondError(ctx, err, "恢复版本类型失败")
		return
	}
	status, err := c.status(ctx.Request.Context(), tid)
	if err != nil {
		c.respondError(ctx, err, "查询版本类型失败")
		return
	}
	response.Success(ctx, status, "已恢复跟随平台")
}

// status 组装三态回显：生效值、本地设置、心跳下发值。
//
// 关键：本地值只以 svc.Local 为准，不再让 edition.Effective 内部再查一次。
// Effective 会经 LocalSetting→Resolve 命中服务缓存，与本方法的 Local 调用可能
// 读到不同快照（重置后 Local 已空、Effective 仍拿到旧行），导致「has_local=false
// 但 effective=custom」这种自相矛盾的回显。
func (c *ChannelEditionController) status(ctx context.Context, tenantID uint) (*dto.ChannelEditionStatus, error) {
	local, hasLocal, err := c.svc.Local(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	heartbeat := edition.Current()
	// 有本地设置取其值；否则回落进程状态（心跳/环境变量/默认）。
	effective, source := heartbeat, edition.SourceHeartbeat
	if !edition.Confirmed() {
		source = edition.SourceDefault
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
		HeartbeatConfirmed: edition.Confirmed(),
		Options:            []string{edition.TypeOpensource, edition.TypeCustom},
	}, nil
}

func (c *ChannelEditionController) respondError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrTenantEditionInvalid):
		response.Error(ctx, http.StatusBadRequest, "版本类型只能是 opensource 或 custom")
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}
