package service

import (
	"context"
	"fmt"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

func (s *WebhookService) outboundFeishu(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, fail func(error)) (sent bool) {
	if s.feishuIntegration == nil {
		s.feishuIntegration = s.integrations.feishu()
	}
	accID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accID == 0 {
		fail(preSendFailure(channel, CategoryBadRequest,
			fmt.Sprintf("飞书出站账号 id 非法(account_id=%q)，无法定位发送账号", accountID)))
		return
	}

	target := p.Sender
	idType := "open_id"
	if hubMsg != nil && hubMsg.IsGroup && hubMsg.GroupID != "" {
		target = hubMsg.GroupID
		idType = "open_chat_id"
	}
	outConv := ""
	if hubMsg != nil {
		outConv = hubMsg.ConversationID
	}
	if err := s.feishuIntegration.SendMessage(ctx, uint(accID), target, content, idType, outConv); err != nil {
		fail(err)
	} else {
		sent = true
	}
	for _, card := range cards {
		cardJSON, merr := feishuCardToInteractiveJSON(&card)
		if merr != nil {
			logger.Ctx(ctx).Warn().Err(merr).Str("channel", "feishu").Msg("feishu card marshal failed, skip")
			continue
		}
		interactionID := planCardInteraction(card)
		platformMsgID, cerr := s.feishuIntegration.SendInteractiveCardWithReceipt(ctx, uint(accID), target, cardJSON, idType, outConv)
		if cerr != nil {
			logger.Ctx(ctx).Error().Err(cerr).Str("channel", "feishu").Str("open_id", target).Msg("outbound feishu card failed")
			continue
		}
		sent = true
		s.registerCardInteraction(ctx, ChannelFeishu, accountID, platformMsgID, interactionID, card, hubMsg)
	}
	return
}
