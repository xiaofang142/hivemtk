package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

// MessageJourneyController 消息旅程监测读口。
//
// 只解析入参与包装响应；分段判定与分母口径都在 service（纯函数，可单测）。
type MessageJourneyController struct {
	svc *service.MessageJourneyService
}

func NewMessageJourneyController(svc *service.MessageJourneyService) *MessageJourneyController {
	return &MessageJourneyController{svc: svc}
}

// @Summary      消息旅程全链路读数
// @Tags         message-journey
// @Router       /api/message-journey [get]
func (c *MessageJourneyController) Snapshot(ctx *gin.Context) {
	hours, _ := strconv.Atoi(ctx.DefaultQuery("hours", "24"))
	view, err := c.svc.Snapshot(ctx.Request.Context(), hours)
	if err != nil {
		response.Error(ctx, http.StatusServiceUnavailable, "消息旅程读数不可用："+err.Error())
		return
	}
	response.Success(ctx, view, "ok")
}
