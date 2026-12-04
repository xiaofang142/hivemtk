package service

func init() {
	RegisterChannelSender(ChannelSlack, func(s *WebhookService) channelSender { return &SlackOutboundSender{svc: s} })
	RegisterChannelSender(ChannelOneBot, func(s *WebhookService) channelSender { return &OneBotOutboundSender{svc: s} })
	RegisterChannelSender(ChannelWeComCS, func(s *WebhookService) channelSender { return &WeComCSOutboundSender{svc: s} })
	RegisterChannelSender(ChannelWeCombBot, func(s *WebhookService) channelSender { return &WeCombBotOutboundSender{svc: s} })
	RegisterChannelSender(ChannelCustom, func(s *WebhookService) channelSender { return &CustomOutboundSender{svc: s} })
}
