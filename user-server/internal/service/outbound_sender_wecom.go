package service

import "context"

type WeComOutboundSender struct{ svc *WebhookService }

func (x *WeComOutboundSender) Channel() WebhookChannel { return ChannelWeCom }

func (x *WeComOutboundSender) Send(ctx context.Context, req *OutboundRequest) *OutboundResult {
	return x.svc.outboundWeCom(ctx, req)
}

func init() {
	RegisterChannelSender(ChannelWeCom, func(s *WebhookService) channelSender { return &WeComOutboundSender{svc: s} })
}
