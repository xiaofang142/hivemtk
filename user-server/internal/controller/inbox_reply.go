package controller

// 收件箱人工回复口（2026-11-04 T1 线上验收 BUG-1 的收件箱侧入口）。
//
// 统一收件箱此前没有任何人工回复 UI/API：访客消息进得来，坐席的回复出不去
// （SmartCSOrchestrator.AgentReply 有实现但从未挂路由，message-hub push 对
// web_embed 也无人认领）。本口与 /api/customer-sessions/:id/reply 同一落点——
// 都走 CustomerSessionService.SendMessage 的 agent 通道（计数、首次人工回复
// 时间、坐席日报、访客 WebSocket 实时推送全在那一处）；区别只在寻址方式：
// 这里按收件箱会话主键（前端 currentConv.id）寻址，前端不用再换算 chat 主键。
//
// 数据隔离：收件箱侧 GetByIDScoped 过 assigned_to 口径，chat 会话侧再用
// GetSessionByIDStringScoped 复核一次（两层 scope 与 lock-human 同款）。

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// Reply 收件箱人工回复
//
//	POST /api/inbox/conversations/:id/reply
//	body: {"content": "..."}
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
	// 桥接渠道的收件箱会话键是渠道原始 conversation_id，而 AI/坐席会话键是
	// sess_<platform>_<account>_<customer>；只查前者会让人工回复 404
	// 「客服会话不存在」（2026-11-28 分支审计实测）。按候选键逐个查，命中即用。
	var session *model.CustomerSession
	var sessErr error
	for _, sid := range service.InboxSessionIDCandidates(conv.Platform, conv.AccountID, conv.CustomerID, conv.ConversationID) {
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
		Platform:               session.Platform,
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

// replySuccessMessage 按真实投递状态给出诚实的结果文案，避免外部渠道未送达却显示"回复成功"。
func replySuccessMessage(status string) string {
	switch status {
	case service.InboxReplyDelivered:
		return "回复已送达"
	case service.InboxReplyPlatformConfirmed:
		return "平台已受理，等待送达回执"
	case service.InboxReplyAccepted:
		return "回复已受理"
	case service.InboxReplyNoRoute:
		return "回复已记录，但当前平台无出站发送器"
	case service.InboxReplyDelayed:
		return "回复已进入延迟队列，将于免打扰结束后发送"
	case service.InboxReplyFailed:
		return "回复未送达"
	case service.InboxReplyQueued:
		return "回复已排队，等待渠道发送"
	case service.InboxReplyUnknown:
		return "送达结果未知，请核对会话记录"
	case service.InboxReplyLocal:
		return "回复已保存，等待访客确认"
	default:
		return "回复已提交"
	}
}
