package service

import (
	"context"
	"fmt"
	"strconv"

	"hivemtk-user/internal/model"
)

func (s *WebhookService) outboundQQ(ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, content string, hubMsg *model.MessageHub, cards []model.RichCard, fail func(error)) *OutboundResult {
	result := &OutboundResult{}
	accID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || accID == 0 {
		fail(preSendFailure(channel, CategoryBadRequest,
			fmt.Sprintf("QQ 出站账号 id 非法(account_id=%q)，无法定位机器人", accountID)))
		return result
	}
	convID := ""
	if hubMsg != nil && hubMsg.ConversationID != "" {
		convID = hubMsg.ConversationID
	}
	if convID == "" {
		fail(preSendFailure(channel, CategoryBadRequest, "QQ 出站缺少会话 id，无被动回复目标"))
		return result
	}
	passiveMsgID := QQOutboundMsgID(hubMsg)
	if passiveMsgID == "" {
		reason := "QQ 出站缺少入站原消息 id，无被动回复目标"
		if qqSourceIsGateway(hubMsg) {
			reason = "QQ 出站无被动回复目标：来源为 SageX/网关通知消息，不携带 QQ 官方机器人消息 id"
		}
		fail(preSendFailure(channel, CategoryBadRequest, reason))
		return result
	}
	if s.qqIntegration == nil {
		s.qqIntegration = s.integrations.qq()
	}
	response, err := s.qqIntegration.SendMessageWithReceipts(ctx, uint(accID), convID, passiveMsgID, content)
	result.PlatformMsgID = response.PlatformMsgID
	result.Partial = response.Partial
	result.Unknown = response.Unknown
	for _, receipt := range response.Receipts {
		result.Receipts = append(result.Receipts, OutboundArtifactReceipt{
			ArtifactID: receipt.ArtifactID, PlatformMsgID: receipt.PlatformMsgID, Status: receipt.Status, Error: receipt.Error,
		})
	}
	if err != nil {
		fail(err)
	} else {
		result.Sent = true
	}
	return result
}
