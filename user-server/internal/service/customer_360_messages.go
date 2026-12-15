package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func (s *Customer360Service) customerSourceMessages(ctx context.Context, customer *model.Customer) ([]model.MessageHub, error) {
	if customer == nil || s.hubRepo == nil || strings.TrimSpace(customer.SourceChannel) == "" ||
		strings.TrimSpace(customer.SourceAccountID) == "" || strings.TrimSpace(customer.SourceConversationID) == "" ||
		strings.TrimSpace(customer.SourceMessageID) == "" || strings.TrimSpace(customer.UnifiedID) == "" {
		return nil, nil
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || customer.TenantID != tenantID {
		return nil, errCustomer360TenantRequired
	}
	origin, err := s.hubRepo.GetByMessageIdentity(ctx, &model.MessageHub{
		Platform: customer.SourceChannel, AccountID: customer.SourceAccountID, ConversationID: customer.SourceConversationID,
		Direction: "inbound", MsgID: customer.SourceMessageID,
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if origin == nil || inboxHubIsSelf(origin, inboxHubSenderType(origin)) {
		return nil, nil
	}
	if isPersonalWechatPlatform(origin.Platform) || isPersonalWechatPlatform(customer.SourceChannel) {
		identity, err := newPersonalWechatIdentity(ctx, origin.TenantID, origin.Platform, origin.AccountID, origin.SenderID)
		if err != nil {
			return nil, nil
		}
		if owns, err := identity.ownsHistory(ctx, s.customerRepo, customer); err != nil || !owns {
			return nil, err
		}
	} else if leadMiningUnifiedIDFor(origin.Platform, origin.AccountID, origin.SenderID) != customer.UnifiedID {
		return nil, nil
	}
	return s.hubRepo.ListRecentCustomerMessages(ctx, origin, 100)
}

type customerMessageEcho struct {
	platform, direction, correlationID, content string
}

func customerMessageHistory(sessions []*model.CustomerSession, messageMap map[string][]*model.SessionMessage, sourceMessages []model.MessageHub) []*MessageHistoryItem {
	history := make([]*MessageHistoryItem, 0, len(sourceMessages))
	echoes := make(map[customerMessageEcho]int)
	for _, session := range sessions {
		for _, message := range messageMap[session.SessionID] {
			platform := string(session.Platform)
			if id := strings.TrimSpace(message.CorrelationID); id != "" && len(sourceMessages) > 0 &&
				(session.AccountID == "" || session.AccountID == sourceMessages[0].AccountID) {
				echoes[customerMessageEcho{platform, sessionMessageDirection(message.SenderType), id, message.Content}]++
			}
			history = append(history, &MessageHistoryItem{
				SessionID: message.SessionID, Platform: platform, Content: message.Content,
				SenderType: message.SenderType, SenderName: message.SenderName, ContentType: string(message.ContentType),
				CreatedAt: message.CreatedAt.Format("2006-01-02 15:04:05"), AIConfidence: message.AIConfidence,
			})
		}
	}
	for i := range sourceMessages {
		message := &sourceMessages[i]
		senderType := inboxHubSenderType(message)
		if inboxHubIsSelf(message, senderType) {
			if message.IsGroup {
				continue
			}
			if sessionMessageDirection(senderType) == "inbound" {
				senderType = "agent"
			}
		} else {
			senderType = "customer"
		}
		echo := customerMessageEcho{message.Platform, sessionMessageDirection(senderType), hubCorrelationID(message.Extra), message.Content}
		if echoes[echo] > 0 {
			echoes[echo]--
			continue
		}
		sentAt := message.SentAt
		if message.OccurredAt != nil {
			sentAt = *message.OccurredAt
		} else if sentAt.IsZero() {
			sentAt = message.CreatedAt
		}
		history = append(history, &MessageHistoryItem{
			Platform: message.Platform, Content: message.Content, SenderType: senderType, SenderName: message.SenderName,
			ContentType: message.MsgType, CreatedAt: sentAt.Format("2006-01-02 15:04:05"),
		})
	}
	if len(sourceMessages) > 0 {
		sort.SliceStable(history, func(i, j int) bool { return history[i].CreatedAt > history[j].CreatedAt })
	}
	return history
}
