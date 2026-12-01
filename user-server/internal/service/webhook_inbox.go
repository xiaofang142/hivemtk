package service

import (
	"context"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

func (s *WebhookService) upsertInboxFromHub(ctx context.Context, hub *model.MessageHub, customerName string) {
	if s.inboxConvRepo == nil || hub == nil {
		return
	}
	// 渠道的 pending 行可能永远没人认领（T1 实测 id=866 就是这么挂住的），把
	// 它写成"最后一条消息"会让坐席看到一条客户根本没收到的话。入站照旧，
	// 出站只在 delivered/sent 时刷新，且不增加客户侧未读数。
	outboundPending := hub.Direction == "outbound" &&
		hub.Status != "delivered" && hub.Status != "sent"
	if outboundPending {
		return
	}

	// 与 inbox.go / chat_visitor.go 同一取值口径：「customer」表示最后一条是
	// 客户发的（未读+1、等待首响），其余（ai/agent/staff）视为我方消息。
	lastFrom := "customer"
	if hub.Direction == "outbound" {
		lastFrom = "ai"
		if hub.AIAgent == "" {
			lastFrom = "agent"
		}
	}

	// 走统一入口 UpsertFromMessage（事务 + 行锁 + 完整字段集），不再自建
	// LastMessageSeq / SenderAvatar / LastActivityAt / TotalCount / LastMessageFrom
	// ——线上实测 sender_avatar 全平台为 0、last_message_seq 几乎全空。
	// 自建还绕过了行锁，并发 webhook 重发时 unread/total 会互相覆盖丢增量。
	seq := hub.ClientSeq
	in := repository.UpsertFromMessageInput{
		Platform:           hub.Platform,
		AccountID:          hub.AccountID,
		CustomerID:         hub.SenderID,
		CustomerName:       customerName,
		CustomerAvatar:     hub.SenderAvatar,
		ConversationID:     hub.ConversationID,
		LastMessageID:      hub.ID,
		LastMessagePreview: hub.Content,
		LastMessageAt:      hub.SentAt,
		LastMessageSeq:     seq,
		LastMessageFrom:    lastFrom,
	}
	if err := s.inboxConvRepo.UpsertFromMessage(ctx, in); err != nil {
		logger.Warnf("[Webhook] upsert inbox conversation 失败 platform=%s account=%s customer=%s: %v",
			hub.Platform, hub.AccountID, hub.SenderID, err)
	}
}
