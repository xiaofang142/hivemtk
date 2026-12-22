package controller

import (
	"net/http"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainQualityController struct {
	service service.SupplyChainQualityService
}

func NewSupplyChainQualityController(qualityService service.SupplyChainQualityService) *SupplyChainQualityController {
	return &SupplyChainQualityController{service: qualityService}
}

func (controller *SupplyChainQualityController) Summary(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链质量监督不可用")
		return
	}
	result, err := controller.service.GetSupplyChainQualitySummary(ctx.Request.Context(), tenantID)
	if err != nil || result == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链质量监督暂不可用")
		return
	}
	response.Success(ctx, result, "查询成功")
}
