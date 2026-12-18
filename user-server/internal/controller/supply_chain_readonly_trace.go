package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainReadonlyTraceController struct {
	service service.SupplyChainReadonlyTraceService
}

func NewSupplyChainReadonlyTraceController(traceService service.SupplyChainReadonlyTraceService) *SupplyChainReadonlyTraceController {
	return &SupplyChainReadonlyTraceController{service: traceService}
}

func (controller *SupplyChainReadonlyTraceController) GetTrace(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	request := service.SupplyChainReadonlyTraceRequest{
		TenantID:       tenantID,
		EventID:        ctx.Query("event_id"),
		MsgID:          ctx.Query("msg_id"),
		TaskID:         ctx.Query("task_id"),
		ItemID:         ctx.Query("item_id"),
		PairID:         ctx.Query("pair_id"),
		NotificationID: ctx.Query("notification_id"),
	}
	if hubIDText := strings.TrimSpace(ctx.Query("hub_id")); hubIDText != "" {
		hubID, err := strconv.ParseUint(hubIDText, 10, 64)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "无效的追踪锚点")
			return
		}
		request.HubID = hubID
	}
	result, err := controller.service.GetSupplyChainReadonlyTrace(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainReadonlyTraceError(ctx, err)
		return
	}
	response.Success(ctx, result, "查询成功")
}

func respondSupplyChainReadonlyTraceError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainReadonlyTraceUnauthorized):
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户或租户上下文")
	case errors.Is(err, service.ErrSupplyChainReadonlyTraceForbidden):
		response.Error(ctx, http.StatusForbidden, "无权查看供应链追踪信息")
	case errors.Is(err, service.ErrSupplyChainReadonlyTraceInvalidAnchor):
		response.Error(ctx, http.StatusBadRequest, "无效的追踪锚点")
	case errors.Is(err, service.ErrSupplyChainReadonlyTraceNotFound):
		response.Error(ctx, http.StatusNotFound, "未找到追踪记录")
	default:
		response.Error(ctx, http.StatusInternalServerError, "追踪服务暂不可用")
	}
}
