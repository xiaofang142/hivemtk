package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"hivemtk-user/internal/channelbot/qq"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// ChannelQQ webhook 渠道常量（与 model.ChannelQQ 对齐）
const ChannelQQ WebhookChannel = "qq"

// VerifyQQ Ed25519 webhook 验签（secret 为官方 BotSecret 派生种子）
//
// QQ 官方无 secret-token 头模式，必须 Ed25519；secret 缺失直接拒绝。
// 开发环境放行走全局 ALLOW_INSECURE_WEBHOOK（在 WebhookService.Verify 入口统一处理）。
func VerifyQQ(secret, sigHex, timestamp string, body []byte) bool {
	return qq.VerifySignature(secret, sigHex, timestamp, body)
}

// HandleQQCallbackChallenge Op13 回调地址验证短路处理。
// 返回 handled=true 时调用方应直接以 JSON 应答（不走 webhook 入队流程）。
//
// 安全缓解（P1-2 签名预言机）：op13 必须在验签前处理（协议先有鸡还是先有蛋），
// 但对 challenge 参数做严格校验——plain_token 长度约束 + event_ts 新鲜度（±5 分钟），
// 使该端点无法被滥用为任意消息的签名预言机。
func (s *WebhookService) HandleQQCallbackChallenge(ctx context.Context, accountID string, raw []byte) (handled bool, payload any) {
	e, err := qq.ParseEvent(raw)
	if err != nil || !e.IsCallbackVerify() {
		return false, nil
	}
	if !qq.IsValidChallenge(e.PlainToken, e.EventTS) {
		logger.Errorf("[QQ] op13 challenge rejected: invalid plain_token/event_ts account=%s", accountID)
		return true, map[string]any{"plain_token": "", "signature": ""}
	}
	// ARC-01：直接使用 s.qqRepo 取 secret，等价于原 NewQQService(s.db).getWebhookSecret
	var secret string
	if s.qqRepo != nil {
		if id, perr := strconv.ParseUint(accountID, 10, 64); perr == nil && id > 0 {
			if acc, gerr := s.qqRepo.GetByID(ctx, uint(id)); gerr == nil && acc != nil {
				secret = acc.WebhookSecret
			}
		}
	}
	if secret == "" || e.PlainToken == "" {
		logger.Errorf("[QQ] op13 callback verify failed account=%s: secret missing", accountID)
		return true, map[string]any{"plain_token": "", "signature": ""}
	}
	sig, err := qq.GenerateCallbackTestSignature(secret, e.EventTS, e.PlainToken)
	if err != nil {
		logger.Errorf("[QQ] op13 callback verify failed account=%s: %v", accountID, err)
		return true, map[string]any{"plain_token": "", "signature": ""}
	}
	logger.Infof("[QQ] op13 callback verify ok account=%s", accountID)
	return true, map[string]any{"plain_token": e.PlainToken, "signature": sig}
}

// dispatchQQ QQ 入站消息分发（与 dispatchTelegram 同构）
//
// 流程：解析事件 → Ingress 进消息中台（幂等 EventID）→ upsert inbox → 返回 hub 消息供 AI 触发判定。
func (s *WebhookService) dispatchQQ(ctx context.Context, accountID string, p *ParsedPayload, raw []byte) (*model.MessageHub, error) {
	if !s.connected() {
		return nil, nil
	}
	s.ensureReposFromDB(ctx)

	e, err := qq.ParseEvent(raw)
	if err != nil {
		return nil, fmt.Errorf("qq parse event: %w", err)
	}
	if e.IsCallbackVerify() {
		// Op13 验证请求已在 Verify 阶段短路，正常不应到达 dispatch
		return nil, nil
	}

	// 回填 ParsedPayload 通用字段（供 ToHistoryMessage / 触发 AI 使用）
	inbound := e.ToInbound(accountID)
	if inbound != nil {
		p.Content = inbound.Content
		p.Sender = inbound.SenderID
		p.ChatID = inbound.ConversationID
	}

	// 经消息中台 Ingress（幂等 + AI 串行锁 + message_hub 落库 + 触发 AgentRuntime 由中台统一负责）
	if err := e.Ingress(ctx, s.ingressHandler(ctx), accountID); err != nil {
		return nil, err
	}

	if inbound == nil {
		return nil, nil
	}
	// 这里不能再返回 hub —— 返回了会被 handleJob 当成一条客户消息去触发 AI。
	if inbound.EventType != "" && inbound.EventType != model.EventTypeMessageReceived {
		return nil, nil
	}

	// 同步构造 hub 记录供 sendOutbound / AI 触发使用（Ingress 内部已落库，此处为内存视图）。
	// MsgID/Extra 与 Ingress 落库口径对齐：MsgID=HubMsgID()（媒体回填按它找行），
	// Extra.channel_msg_id 供 QQOutboundMsgID 取被动回复关联 ID，必须是官方 d.id 原值
	// ——官方发送接口写的是「msg_id 从 GROUP_AT_MESSAGE_CREATE 等事件的 d.id 获取，5 分钟内有效」，
	// 带内部命名空间前缀的值平台不认，每条 AI 回复都会 400。
	hub := &model.MessageHub{
		Platform:       model.ChannelQQ,
		AccountID:      accountID,
		MsgID:          e.HubMsgID(),
		Direction:      "inbound",
		SenderID:       inbound.SenderID,
		ConversationID: inbound.ConversationID,
		MsgType:        inbound.MsgType,
		Content:        inbound.Content,
		SentAt:         time.Now(),
		IsGroup:        inbound.IsGroup,
		GroupID:        inbound.GroupID,
		Extra:          map[string]any{"channel_msg_id": e.OfficialMsgID()},
	}
	if hub.MsgType == "" {
		hub.MsgType = model.MsgTypeText
	}
	if hub.Content == "" {
		hub.Content = "[qq]"
	}

	// 富媒体（图片/视频/语音/文件）当场转存：附件 url 是 CDN 临时链接且官方未公布有效期。
	s.persistQQMediaAsync(ctx, accountID, hub.MsgID, e.Attachments())
	return hub, nil
}

// QQOutboundMsgID 出站回复关联的原消息 ID（从 hub Extra 取 channel_msg_id）
func QQOutboundMsgID(hubMsg *model.MessageHub) string {
	if hubMsg == nil || hubMsg.Extra == nil {
		return ""
	}
	if v, ok := hubMsg.Extra["channel_msg_id"].(string); ok {
		return v
	}
	return ""
}

func qqSourceIsGateway(hubMsg *model.MessageHub) bool {
	if hubMsg == nil || hubMsg.Extra == nil {
		return false
	}
	if bridged, _ := hubMsg.Extra["bridge"].(bool); bridged {
		return true
	}
	namespace, _ := hubMsg.Extra["account_namespace"].(string)
	return namespace == AccountNamespaceChannel
}

func (s *WebhookService) hydrateQQPassiveReplyAnchor(ctx context.Context, channel WebhookChannel, accountID string, hubMsg *model.MessageHub) *model.MessageHub {
	if channel != ChannelQQ || hubMsg == nil || QQOutboundMsgID(hubMsg) != "" {
		return hubMsg
	}
	sourceID := ""
	if hubMsg.Extra != nil {
		sourceID, _ = hubMsg.Extra["source_message_id"].(string)
	}
	if sourceID == "" && hubMsg.Direction == "inbound" {
		sourceID = hubMsg.MsgID
	}
	if sourceID == "" {
		return hubMsg
	}
	repo := s.messageHubRepo
	if repo == nil {
		repo = repository.NewMessageHubRepository()
	}
	source, err := repo.GetByPlatformAccountMsgID(ctx, string(model.ChannelQQ), accountID, sourceID)
	if err != nil || source == nil || source.Direction != "inbound" {
		return hubMsg
	}
	if hubMsg.TenantID != 0 && source.TenantID != 0 && source.TenantID != hubMsg.TenantID {
		logger.Ctx(ctx).Warn().
			Uint("source_tenant_id", source.TenantID).
			Uint("outbound_tenant_id", hubMsg.TenantID).
			Str("source_message_id", sourceID).
			Msg("[QQ] 入站锚点租户不一致，拒绝借用")
		return hubMsg
	}
	anchor := QQOutboundMsgID(source)
	if anchor == "" {
		return hubMsg
	}
	hydrated := *hubMsg
	hydrated.Extra = cloneJSONMap(hubMsg.Extra)
	if hydrated.Extra == nil {
		hydrated.Extra = model.JSONMap{}
	}
	hydrated.Extra["channel_msg_id"] = anchor
	return &hydrated
}
