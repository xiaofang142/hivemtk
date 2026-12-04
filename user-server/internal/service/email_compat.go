package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/email"
)

type EmailService = email.EmailService

type EmailTrackingService = email.EmailTrackingService

type EmailOpenTrackerService = email.EmailOpenTrackerService

type EmailUnsubscribeService = email.EmailUnsubscribeService

func NewEmailService() *EmailService {
	return email.NewEmailService(NewMessageHubService())
}

func NewEmailServiceAuto() *EmailService {
	return email.NewEmailServiceAuto(NewMessageHubService())
}

func NewEmailTrackingService(repo repository.EmailTrackingRepository) *EmailTrackingService {
	return email.NewEmailTrackingService(repo)
}

func NewEmailOpenTrackerService(tracking *EmailTrackingService, repo repository.EmailTrackingRepository) *EmailOpenTrackerService {
	return email.NewEmailOpenTrackerService(tracking, repo)
}

func NewEmailUnsubscribeService(repo repository.EmailUnsubscribeRepository) *EmailUnsubscribeService {
	return email.NewEmailUnsubscribeService(repo)
}

func (s *MessageHubService) PushEmailOutbound(ctx context.Context, rec email.EmailOutboundRecord) {
	_, _ = s.Push(ctx, &PushMessageRequest{
		Platform:       model.ChannelEmail,
		AccountID:      rec.AccountID,
		MsgID:          rec.MsgID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        "text",
		ReceiverID:     rec.ReceiverID,
		Content:        rec.Content,
		ConversationID: "email-" + rec.ReceiverID,
		IsAIReply:      true,
	})
}
