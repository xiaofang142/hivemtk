package service

import "context"

type WeComOutboundSender struct{ svc *WebhookService }

func (x *WeComOutboundSender) Channel() WebhookChannel { return ChannelWeCom }

func (x *WeComOutboundSender) Send(ctx context.Context, req *OutboundRequest) *OutboundResult {
	return &OutboundResult{Sent: x.svc.outboundWeCom(ctx, req.Channel, req.AccountID, req.Payload, req.Content, req.Hub, req.Cards, req.Fail)}
}

func init() {
	RegisterChannelSender(ChannelWeCom, func(s *WebhookService) channelSender { return &WeComOutboundSender{svc: s} })
}
