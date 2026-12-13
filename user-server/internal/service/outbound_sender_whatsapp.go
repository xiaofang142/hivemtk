package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/channelbot/whatsapp"
)

func IsWhatsAppReceiptMissing(err error) bool {
	return errors.Is(err, whatsapp.ErrMissingReceipt)
}

type WhatsappOutboundSender struct{ svc *WebhookService }

func (x *WhatsappOutboundSender) Channel() WebhookChannel { return ChannelWhatsapp }

func (x *WhatsappOutboundSender) Send(ctx context.Context, req *OutboundRequest) *OutboundResult {
	result := &OutboundResult{}
	result.Sent = x.svc.outboundWhatsapp(ctx, req.Channel, req.AccountID, req.Payload, req.Content, req.Hub, req.Cards, func(err error) {
		result.Unknown = IsWhatsAppReceiptMissing(err)
		req.Fail(err)
	})
	return result
}

func init() {
	RegisterChannelSender(ChannelWhatsapp, func(s *WebhookService) channelSender { return &WhatsappOutboundSender{svc: s} })
}
