package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/channelbot/slack"
	"hivemtk-user/internal/channelbot/whatsapp"
	"hivemtk-user/internal/pkg/channelgroup"
)

type webhookGroupPayloadParser func(channel WebhookChannel, body []byte) (*ParsedPayload, error)

type webhookGroupBindingValidator func(s *WebhookService, ctx context.Context, channel WebhookChannel, accountID string, body []byte) error

type webhookGroupIngressVerifier func(s *WebhookService, ctx context.Context, req *ReceiveRequest, payload *ParsedPayload) (*ParsedPayload, error)

type webhookGroupAIGate func(s *WebhookService, ctx context.Context, accountID string, accountNumber uint64) bool

var (
	webhookGroupPayloadParsers    = map[string]webhookGroupPayloadParser{}
	webhookGroupBindingValidators = map[string]webhookGroupBindingValidator{}
	webhookGroupIngressVerifiers  = map[string]webhookGroupIngressVerifier{}
	webhookGroupAIGates           = map[string]webhookGroupAIGate{}
	webhookChannelAIGates         = map[string]webhookGroupAIGate{}
)

func init() {
	webhookGroupPayloadParsers[channelgroup.CodeSlack] = func(_ WebhookChannel, body []byte) (*ParsedPayload, error) {
		return parseSlackPayload(body)
	}
	webhookGroupPayloadParsers[channelgroup.CodeOneBot] = func(_ WebhookChannel, body []byte) (*ParsedPayload, error) {
		return parseOneBotPayload(body)
	}
	webhookGroupPayloadParsers[channelgroup.CodeCustom] = parseCustomWebhookPayload
	webhookGroupPayloadParsers[channelgroup.CodeWeComBot] = parseWeComBotWebhookPayload
	webhookGroupPayloadParsers[channelgroup.CodeWeCom] = parseGenericWebhookPayload
	webhookGroupPayloadParsers[channelgroup.CodeWeComCS] = parseGenericWebhookPayload

	webhookGroupBindingValidators[channelgroup.CodeWhatsApp] = validateWhatsAppInboundBinding
	webhookGroupBindingValidators[channelgroup.CodeSlack] = validateSlackInboundBinding

	webhookGroupIngressVerifiers[channelgroup.CodeWeCom] = verifyWeComWebhookIngress
	webhookGroupIngressVerifiers[channelgroup.CodeWeComCS] = verifyWeComCSWebhookIngress

	webhookGroupAIGates[channelgroup.CodeWeComCS] = gateWeComCSAccountAI
	webhookGroupAIGates[channelgroup.CodeWeCom] = gateWeComAccountAI
	webhookGroupAIGates[channelgroup.CodeFeishu] = gateFeishuAccountAI
	webhookGroupAIGates[channelgroup.CodeTelegram] = gateTelegramAccountAI
	webhookGroupAIGates[channelgroup.CodeWhatsApp] = gateWhatsAppAccountAI
	webhookChannelAIGates[string(ChannelQQ)] = gateQQAccountAI
}

func parseCustomWebhookPayload(channel WebhookChannel, body []byte) (*ParsedPayload, error) {
	if p, err := parseCustomPayload(body); err == nil {
		return p, nil
	}
	return parseGenericWebhookPayload(channel, body)
}

func parseWeComBotWebhookPayload(_ WebhookChannel, _ []byte) (*ParsedPayload, error) {
	return &ParsedPayload{Extra: map[string]any{}}, nil
}

func parseGenericWebhookPayload(channel WebhookChannel, body []byte) (*ParsedPayload, error) {
	raw, err := webhookEnvelopeMap(channel, body)
	if err != nil {
		return nil, err
	}
	p := &ParsedPayload{Extra: raw}
	p.EventID = getString(raw, "event_id", "EventID", "msg_id", "MsgId")
	p.EventType = getString(raw, "event_type", "EventType", "event", "Event", "type", "Type", "msg_type", "MsgType")
	p.Sender = getString(raw, "from_user", "FromUserName", "sender", "sender_id", "from")
	p.Content = getString(raw, "content", "text", "Text", "Content", "message")
	p.ChatID = getString(raw, "chat_id", "ChatID", "conversation_id", "to_user", "ToUserName")
	return p, nil
}

func (s *WebhookService) validateInboundAccountBinding(ctx context.Context, channel WebhookChannel, accountID string, body []byte) error {
	groupCode := channelGroupCodeOrNormalized(string(channel))
	if validate, ok := webhookGroupBindingValidators[groupCode]; ok {
		return validate(s, ctx, channel, accountID, body)
	}
	return nil
}

func validateWhatsAppInboundBinding(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, body []byte) error {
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
	return nil
}

func validateSlackInboundBinding(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, body []byte) error {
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
	return nil
}

func verifyWeComWebhookIngress(s *WebhookService, ctx context.Context, req *ReceiveRequest, _ *ParsedPayload) (*ParsedPayload, error) {
	payload, err := s.verifiedWeComPayload(ctx, req)
	if err != nil {
		return nil, errors.New("invalid wecom callback")
	}
	return payload, nil
}

func verifyWeComCSWebhookIngress(s *WebhookService, ctx context.Context, req *ReceiveRequest, _ *ParsedPayload) (*ParsedPayload, error) {
	account := s.wecomCSAccount(ctx, req.AccountID)
	if account == nil || !VerifyWeComCS(account.Token, req.Body, req.Query) {
		return nil, errors.New("invalid wecomcs callback")
	}
	ciphertext := ParseWeComCSEnvelope(req.Body).Encrypt
	notice, err := decryptWeComCSNotice(account, ciphertext)
	if err != nil {
		return nil, errors.New("invalid wecomcs callback")
	}
	return &ParsedPayload{EventID: s.generateEventID(ctx, req.Channel, req.AccountID, []byte(ciphertext)), EventType: notice.Event}, nil
}

func gateWeComCSAccountAI(s *WebhookService, ctx context.Context, accountID string, _ uint64) bool {
	account := s.wecomCSAccount(ctx, accountID)
	return account != nil && account.Status == 1 && account.AIAgentEnabled
}

func gateWeComAccountAI(s *WebhookService, ctx context.Context, _ string, accountNumber uint64) bool {
	if s.wecomRepo == nil {
		return false
	}
	acc, err := s.wecomRepo.GetByID(ctx, uint(accountNumber))
	return err == nil && acc != nil && acc.Status == 1 && acc.LoginState != WeComLoginBanned && acc.WebhookEnabled && acc.AIAgentEnabled
}

func gateFeishuAccountAI(s *WebhookService, ctx context.Context, _ string, accountNumber uint64) bool {
	if s.feishuRepo == nil {
		return false
	}
	acc, err := s.feishuRepo.GetByID(ctx, uint(accountNumber))
	if err != nil {
		return false
	}
	return acc.AIAgentEnabled
}

func gateTelegramAccountAI(s *WebhookService, ctx context.Context, _ string, accountNumber uint64) bool {
	if s.telegramRepo == nil {
		return false
	}
	acc, err := s.telegramRepo.GetByID(ctx, uint(accountNumber))
	if err != nil {
		return false
	}
	return acc.AIAgentEnabled && acc.Status == 1
}

func gateWhatsAppAccountAI(s *WebhookService, ctx context.Context, _ string, accountNumber uint64) bool {
	if s.waRepo == nil {
		return false
	}
	acc, err := s.waRepo.GetByID(ctx, uint(accountNumber))
	if err != nil {
		return false
	}
	return acc.AIAgentEnabled
}

func gateQQAccountAI(s *WebhookService, ctx context.Context, _ string, accountNumber uint64) bool {
	if s.qqRepo == nil {
		return false
	}
	acc, err := s.qqRepo.GetByID(ctx, uint(accountNumber))
	if err != nil {
		return false
	}
	return acc.AIAgentEnabled && acc.Status == 1
}

func webhookPeerIsBridgeIngress(channel string) bool {
	if isBridgeChannel(channel) {
		return true
	}
	groupCode := channelGroupCodeOf(channel)
	if groupCode == "" || len(bridgeChannels) == 0 {
		return false
	}
	for member := range bridgeChannels {
		if channelGroupCodeOf(member) == groupCode {
			return true
		}
	}
	return false
}
