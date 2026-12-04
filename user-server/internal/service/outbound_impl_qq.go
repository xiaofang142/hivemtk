package service

import (
	"context"
	"fmt"
	"strconv"

	"hivemtk-user/internal/model"
)

func (s *WebhookService) outboundQQ(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, fail func(error)) (sent bool) {
	accID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accID == 0 {
		fail(preSendFailure(channel, CategoryBadRequest,
			fmt.Sprintf("QQ 出站账号 id 非法(account_id=%q)，无法定位机器人", accountID)))
		return
	}
	convID := ""
	if hubMsg != nil && hubMsg.ConversationID != "" {
		convID = hubMsg.ConversationID
	}
	if convID == "" {
		fail(preSendFailure(channel, CategoryBadRequest, "QQ 出站缺少会话 id，无被动回复目标"))
		return
	}
	if QQOutboundMsgID(hubMsg) == "" {
		fail(preSendFailure(channel, CategoryBadRequest, "QQ 出站缺少入站原消息 id，无被动回复目标"))
		return
	}
	if s.qqIntegration == nil {
		s.qqIntegration = s.integrations.qq()
	}
	if err := s.qqIntegration.SendMessage(ctx, uint(accID), convID, QQOutboundMsgID(hubMsg), content); err != nil {
		fail(err)
	} else {
		sent = true
	}
	return
}
