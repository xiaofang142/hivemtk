package controller

import (
	"errors"
	"net/http"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type MessageRetentionController struct {
	svc *service.MessageRetentionService
}

func NewMessageRetentionController(svc *service.MessageRetentionService) *MessageRetentionController {
	return &MessageRetentionController{svc: svc}
}

// @Summary      按客户或会话清理消息
// @Tags         inbox
// @Router       /api/inbox/purge [post]
func (c *MessageRetentionController) Purge(ctx *gin.Context) {
	var body struct {
		ConversationID string `json:"conversation_id"`
		CustomerID     string `json:"customer_id"`
		SessionID      string `json:"session_id"`
		DryRun         *bool  `json:"dry_run"`
		Reason         string `json:"reason"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	svcCtx := service.WithOperator(ctx.Request.Context(), service.Operator{
		UserID:   getUserIDFromContext(ctx),
		Username: ctx.GetString("username"),
	})
	result, err := c.svc.Purge(svcCtx, service.MessagePurgeRequest{
		ConversationID: body.ConversationID,
		CustomerID:     body.CustomerID,
		SessionID:      body.SessionID,
		DryRun:         body.DryRun,
		Reason:         body.Reason,
	})
	switch {
	case errors.Is(err, service.ErrMessagePurgeTarget):
		response.Error(ctx, http.StatusBadRequest, "清理目标必须且只能填写 conversation_id、customer_id、session_id 中的一项")
	case errors.Is(err, service.ErrMessagePurgeReason):
		response.Error(ctx, http.StatusBadRequest, "实际清理消息时必须填写原因（reason）")
	case errors.Is(err, service.ErrMessageRetentionNotReady):
		response.Error(ctx, http.StatusServiceUnavailable, "消息清理仓储未就绪")
	case err != nil:
		response.ErrorFromDB(ctx, err, "清理失败，请稍后重试")
	default:
		response.Success(ctx, result, "处理完成")
	}
}
