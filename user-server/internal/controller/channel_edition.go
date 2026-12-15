package controller

import (
	"context"
	"net/http"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

type ChannelEditionController struct{}

func (ChannelEditionController) Get(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	version, source := edition.Effective(context.Background())
	response.Success(ctx, dto.ChannelEditionStatus{
		Effective:          version,
		Source:             source,
		Heartbeat:          version,
		HeartbeatConfirmed: source == edition.SourceHeartbeat,
	}, "ok")
}

func (ChannelEditionController) RejectWrite(ctx *gin.Context) {
	response.Error(ctx, http.StatusForbidden, "版本类型由平台商户管理统一设置")
}
