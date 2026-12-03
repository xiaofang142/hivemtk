package controller

import (
	"errors"
	"net/http"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func (c *InboxController) GenerateConversationSummary(ctx *gin.Context) {
	ctx.Header("Cache-Control", "no-store")
	var request struct {
		ConversationID uint   `json:"conversation_id" binding:"required"`
		Language       string `json:"language" binding:"omitempty,oneof=zh en"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的会话总结参数")
		return
	}
	poster, err := c.svc.GenerateConversationSummary(ctx.Request.Context(), service.InboxSummaryRequest{
		ConversationID: request.ConversationID,
		Language:       request.Language,
	}, inboxScopeFromCtx(ctx))
	switch {
	case err == nil:
		response.Success(ctx, poster, "ok")
	case errors.Is(err, service.ErrInboxSummaryEmpty):
		response.Error(ctx, http.StatusConflict, "暂无聊天记录")
	case errors.Is(err, service.ErrInboxSummaryNoText):
		response.Error(ctx, http.StatusUnprocessableEntity, "没有可总结的文字消息")
	case errors.Is(err, service.ErrInboxSummaryUnavailable):
		response.Error(ctx, http.StatusServiceUnavailable, "本地总结服务暂不可用")
	default:
		writeScopedError(ctx, err)
	}
}
