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
	outboundPending := hub.Direction == "outbound" &&
		hub.Status != "delivered" && hub.Status != "sent"
	if outboundPending {
		return
	}

	lastFrom := "customer"
	if hub.Direction == "outbound" {
		lastFrom = "ai"
		if hub.AIAgent == "" {
			lastFrom = "agent"
		}
	}

	seq := hub.ClientSeq
	in := repository.UpsertFromMessageInput{
		GroupCode:          hub.GroupCode,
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
			hub.GroupCode, hub.AccountID, hub.SenderID, err)
	}
}
