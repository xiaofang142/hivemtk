package controller

import (
	"net/http"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"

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
