package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func (c *InboxController) Reply(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的会话ID")
		return
	}
	var req struct {
		Content   string `json:"content" binding:"required"`
		RequestID string `json:"request_id"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：content 必填")
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		response.Error(ctx, http.StatusBadRequest, "回复内容不能为空")
		return
	}
	if len([]rune(content)) > 5000 {
		response.Error(ctx, http.StatusBadRequest, "回复内容过长，最多 5000 字符")
		return
	}
	agentID := getUserIDFromContext(ctx)
	if agentID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "未登录或无权操作", "missing user_id")
		return
	}

	conv, err := c.svc.GetByIDScoped(ctx.Request.Context(), uint(id), inboxScopeFromCtx(ctx))
	if err != nil {
		writeSessionScopedError(ctx, err, "会话不存在")
		return
	}
	if conv.ConversationID == "" {
		response.Error(ctx, http.StatusBadRequest, "该会话未关联客服会话，无法回复")
		return
	}

	sessionSvc := service.NewCustomerSessionService()
	var session *model.CustomerSession
	var sessErr error
	for _, sid := range service.InboxSessionIDCandidates(conv.GroupCode, conv.AccountID, conv.CustomerID, conv.ConversationID) {
		session, sessErr = sessionSvc.GetSessionByIDStringScoped(ctx.Request.Context(), sid, sessionScopeFromCtx(ctx))
		if sessErr == nil && session != nil {
			break
		}
	}
	if sessErr != nil || session == nil {
		writeSessionScopedError(ctx, sessErr, "客服会话不存在")
		return
	}
	outboundSvc := service.NewInboxReplyOutboundService(c.webhook)
	delivery, msg, err := sessionSvc.ReplyAsAgent(ctx.Request.Context(), session, &service.InboxReplyRequest{
		GroupCode:              session.GroupCode,
		AccountID:              session.AccountID,
		SessionID:              session.SessionID,
		Content:                content,
		AgentID:                agentID,
		SenderName:             ctx.GetString("username"),
		RequestID:              req.RequestID,
		ExpectedConversationID: conv.ConversationID,
	}, outboundSvc)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(ctx, gin.H{
		"conversation_id": conv.ID,
		"session_id":      session.ID,
		"message":         msg,
		"delivery":        delivery,
	}, replySuccessMessage(delivery.Status))
}

func replySuccessMessage(status string) string {
	switch status {
	case service.InboxReplyDelivered:
		return "回复已送达"
	case service.InboxReplyPlatformConfirmed:
		return "平台已受理，等待送达回执"
	case service.InboxReplyAccepted:
		return "回复已受理"
	case service.InboxReplyDelayed:
		return "回复已进入延迟重试队列，稍后重试发送"
	case service.InboxReplyFailed:
		return "回复未送达"
	case service.InboxReplyQueued:
		return "回复已排队，等待渠道发送"
	case service.InboxReplyUnknown:
		return "送达结果未知，请核对会话记录"
	case service.InboxReplyLocal:
		return "回复已保存，等待访客确认"
	case service.InboxReplyNoRoute:
		return "未找到可用的发送渠道"
	default:
		return "回复已提交"
	}
}
