package controller

import (
	"net/http"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SalesCockpitController struct {
	svc *service.SalesCockpitService
}

func NewSalesCockpitController() *SalesCockpitController {
	return &SalesCockpitController{svc: service.NewSalesCockpitService()}
}

// @Summary      获取销售驾驶舱数据
// @Tags      sales-cockpit
// @Router    /api/ai/sales-cockpit [get]
func (c *SalesCockpitController) GetCockpit(ctx *gin.Context) {
	statistics, err := c.svc.GetCockpit(ctx.Request.Context())
	if err != nil {
		logger.Ctx(ctx.Request.Context()).Error().Err(err).Msg("sales cockpit query failed")
		response.Error(ctx, http.StatusInternalServerError, response.ErrGetFailed)
		return
	}
	response.Success(ctx, statistics, "ok")
}
