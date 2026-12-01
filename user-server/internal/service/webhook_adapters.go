package service

import (
	"context"

	"hivemtk-user/internal/model"
)

// webhookInboundAdapter 是 Webhook 入站渠道适配器的统一签名。
type webhookInboundAdapter func(
	s *WebhookService, ctx context.Context, channel WebhookChannel,
	accountID string, p *ParsedPayload, raw []byte, headers map[string]string,
) (*model.MessageHub, *tgDispatchExtra, error)

// webhookInboundAdapters 是渠道 → 适配器的唯一注册表。
// 渠道特有业务（企微媒体转存、TG 门控/mention）仍留在各自 dispatchXxx 内。
var webhookInboundAdapters = map[WebhookChannel]webhookInboundAdapter{
	ChannelWeCom: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, headers map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchWeCom(ctx, accountID, p, raw, headers)
		return hub, nil, err
	},
	ChannelWhatsapp: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchWhatsApp(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelTelegram: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		return s.dispatchTelegram(ctx, accountID, p, raw)
	},
	ChannelQQ: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchQQ(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelFeishu: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchFeishu(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelDouyin: func(s *WebhookService, ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		return s.dispatchDouyin(ctx, channel, accountID, p, raw)
	},
	ChannelTiktok: func(s *WebhookService, ctx context.Context, channel WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		return s.dispatchDouyin(ctx, channel, accountID, p, raw)
	},
	ChannelSlack: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchSlack(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelOneBot: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchOneBot(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelWeCombBot: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchWeCombBot(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelCustom: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchCustom(ctx, accountID, p, raw)
		return hub, nil, err
	},
	ChannelWeComCS: func(s *WebhookService, ctx context.Context, _ WebhookChannel, accountID string, p *ParsedPayload, raw []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		hub, err := s.dispatchWeComCS(ctx, accountID, p, raw)
		return hub, nil, err
	},
}
