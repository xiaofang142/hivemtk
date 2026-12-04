package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/channelbot/slack"
	"hivemtk-user/internal/channelbot/whatsapp"
)

func (s *WebhookService) validateInboundAccountBinding(ctx context.Context, channel WebhookChannel, accountID string, body []byte) error {
	switch channel {
	case ChannelWhatsapp:
		if s == nil || s.waRepo == nil {
			return fmt.Errorf("whatsapp account repository unavailable")
		}
		id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64)
		if err != nil || id == 0 {
			return fmt.Errorf("invalid whatsapp account_id")
		}
		account, err := s.waRepo.GetByID(ctx, uint(id))
		if err != nil || account == nil || strings.TrimSpace(account.PhoneNumberID) == "" {
			return fmt.Errorf("whatsapp account or phone_number_id unavailable")
		}
		payload, err := whatsapp.ParseWebhook(body)
		if err != nil {
			return fmt.Errorf("whatsapp payload: %w", err)
		}
		if !payload.MatchesPhoneNumber(strings.TrimSpace(account.PhoneNumberID)) {
			return fmt.Errorf("whatsapp phone_number_id does not match callback account")
		}
		for _, entry := range payload.Entry {
			for _, change := range entry.Changes {
				if (len(change.Value.Messages) > 0 || len(change.Value.Statuses) > 0) &&
					strings.TrimSpace(change.Value.Metadata.PhoneNumberID) == "" {
					return fmt.Errorf("whatsapp messages/statuses missing phone_number_id")
				}
			}
		}
	case ChannelSlack:
		account := s.slackAccount(ctx, strings.TrimSpace(accountID))
		if account == nil || strings.TrimSpace(account.TeamID) == "" {
			return fmt.Errorf("slack account or team_id unavailable")
		}
		payload, err := slack.ParseEnvelope(body)
		if err != nil {
			return fmt.Errorf("slack payload: %w", err)
		}
		if strings.TrimSpace(payload.TeamID) == "" || payload.TeamID != strings.TrimSpace(account.TeamID) {
			return fmt.Errorf("slack team_id does not match callback account")
		}
	}
	return nil
}
