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
		Content string `json:"content" binding:"required"`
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
	// 仍在 AI/待处理态时先接管为人工，避免「人已经回了、会话还标 AI 处理中」的漂移。
	// 连 AgentID 一起判：关键词转人工只写 handler_type 不挂坐席（agent_id=0、
	// status 仍 ai_handling），AI 会继续抢答——坐席没真正挂上就补接管。
	if session.HandlerType != model.HandlerTypeHuman || session.AgentID == 0 {
		if err := sessionSvc.TakeoverByAgent(ctx.Request.Context(), &service.TakeoverRequest{
			SessionID:   session.ID,
			AgentID:     agentID,
			Reason:      "inbox_reply",
			SelfService: true,
		}); err != nil {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
	}
	// FA-IM-01：按平台路由到统一出站发送器，分别返回受理/平台确认/送达/失败/无路由，
	// 不再对所有平台一律回「回复成功」（外部渠道本地消息行不等于真实投递）。
	outboundSvc := service.NewInboxReplyOutboundService()
	// B01：给外部渠道出站提供完整 Hub 上下文（会话/收件人/方向/租户），
	// 缺收件人时发送器应明确拒绝，而不是记录一条本地消息假装已发送。
	hub := &model.MessageHub{
		TenantID:       session.TenantID,
		Platform:       string(session.Platform),
		AccountID:      session.AccountID,
		SenderID:       session.UserID,
		// 必须用收件箱渠道会话键，不能用 sess_<platform>... 的 AI 会话键：
		// 桥接扩展按收件箱 conversation_id 拉 outbox，用 sess_ 键会永远拉不到。
		ConversationID: conv.ConversationID,
		Direction:      "outbound",
		Content:        content,
	}
	delivery, msg, err := outboundSvc.Reply(ctx.Request.Context(), &service.InboxReplyRequest{
		Platform:   session.Platform,
		AccountID:  session.AccountID,
		SessionID:  session.SessionID,
		Content:    content,
		AgentID:    agentID,
		SenderName: ctx.GetString("username"),
		Hub:        hub,
	})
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
	default:
		return "回复已提交"
	}
}
