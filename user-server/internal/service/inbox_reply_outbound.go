package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

// FA-IM-01：统一收件箱人工回复必须按平台路由到真实出站发送器，并把
// 「已受理 / 平台确认 / 送达 / 失败 / 无路由」分开返回；不能再用一条本地消息行
// 替代真实投递，也不能无条件回「回复成功」。

// 投递状态：三段正常态 + 两种明确失败态。
const (
	InboxReplyAccepted          = "accepted"           // 仅本地落库
	InboxReplyPlatformConfirmed = "platform_confirmed" // 平台已受理但无 ACK 回执
	InboxReplyDelivered         = "delivered"          // 平台确认且有回执 / web 本地 WS 已推
	InboxReplyFailed            = "failed"             // 离线 / 拒收 / 本地写失败
	InboxReplyDelayed           = "delayed"            // 命中免打扰，已进入延迟出站队列
	InboxReplyNoRoute           = "no_route"           // 平台无出站发送器
	InboxReplyQueued            = "queued"
	InboxReplyLocal             = "local"
	InboxReplyUnknown           = "unknown"
)

// ErrOutboundDelayed 命中免打扰窗且已成功进入延迟队列：不是失败，不能回“未送达”。
var ErrOutboundDelayed = errors.New("outbound delayed by quiet hours")
var ErrOutboundQueued = errors.New("outbound queued for retry")
var ErrOutboundUnknown = errors.New("outbound settlement unknown")

// InboxReplyDelivery 是人工回复的投递事实，供 controller 原样回给前端。
type InboxReplyDelivery struct {
	Status        string `json:"delivery_status"`
	Channel       string `json:"channel,omitempty"`
	PlatformMsgID string `json:"platform_msg_id,omitempty"`
	Error         string `json:"error,omitempty"`
}

// InboxReplyRequest 是统一出站的最小输入（controller 已做人工接管）。
// Hub 可选：外部渠道出站须传完整 Hub（会话/收件人/租户），否则出站发送器
// 无法构造可投递消息与失败轨迹；controller 从客服会话构造并注入。
type InboxReplyRequest struct {
	Platform               model.Platform
	AccountID              string
	SessionID              string
	Content                string
	AgentID                uint
	SenderName             string
	RequestID              string
	ExpectedConversationID string
	Hub                    *model.MessageHub
}

// 可注入 seam：默认绑真实实现；测试注入 fake 计数/可配置回执，不依赖真实 HTTP/DB。
type inboxReplyDispatchFn func(ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (sent bool, platformMsgID string, err error)
type inboxReplyLocalSendFn func(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error)

// InboxReplyOutboundService 按平台把人工回复路由到统一出站意图。
type InboxReplyOutboundService struct {
	dispatch  inboxReplyDispatchFn
	localSend inboxReplyLocalSendFn
}

func NewInboxReplyOutboundService(webhookServices ...*WebhookService) *InboxReplyOutboundService {
	var webhookService *WebhookService
	if len(webhookServices) > 0 {
		webhookService = webhookServices[0]
	}
	if webhookService == nil {
		webhookService = NewWebhookService()
	}
	return &InboxReplyOutboundService{
		dispatch: func(ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
			return defaultInboxReplyDispatch(webhookService, ctx, ch, accountID, eventID, content, hub)
		},
		localSend: defaultInboxReplyLocalSend,
	}
}

func defaultInboxReplyLocalSend(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
	return NewCustomerSessionService().SendMessage(ctx, &SendMessageRequest{
		SessionID:     sessionID,
		CorrelationID: OutboundCorrelationFromContext(ctx),
		Content:       content,
		SenderType:    "agent",
		SenderID:      senderID,
		SenderName:    senderName,
	})
}

func defaultInboxReplyDispatch(svc *WebhookService, ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
	if svc == nil {
		return false, "", errors.New("出站服务不可用")
	}
	p := &ParsedPayload{EventID: eventID, EventType: "human_reply", Content: content, Sender: hub.SenderID, ChatID: hub.ConversationID}
	// sendOutbound 只回 sent/error；Sent=至少一跳成功，无平台消息 ID 视为「平台确认但 ACK 丢失」。
	// B01：必须传 Hub，缺会话/收件人时出站发送器无法形成可投递消息。
	sent, err := svc.sendOutbound(ctx, ch, accountID, p, content, hub, nil)
	if !sent && hub != nil && hub.ConversationID != "" && svc.delayedRepo != nil {
		if correlationID := OutboundCorrelationFromContext(ctx); correlationID != "" {
			delayed, lookupErr := svc.delayedRepo.FindByCorrelationID(ctx, tenant.WriteTenantID(ctx), correlationID)
			if lookupErr == nil && delayed != nil {
				switch delayed.Status {
				case model.DelayedStatusPending:
					if delayed.Kind == model.DelayedKindQuietHours {
						return false, "", ErrOutboundDelayed
					}
					return false, "", ErrOutboundQueued
				case model.DelayedStatusSending, model.DelayedStatusUnknown:
					return false, "", ErrOutboundUnknown
				case model.DelayedStatusSent:
					return false, "", ErrOutboundQueued
				}
			}
		}
		if channelError := AsChannelError(err); channelError != nil && channelError.Retryable {
			return false, "", ErrOutboundQueued
		}
	}
	return sent, "", err
}

// Reply 先验证目标，再按唯一请求标识保存并派发。
func (s *InboxReplyOutboundService) Reply(ctx context.Context, req *InboxReplyRequest) (*InboxReplyDelivery, *model.SessionMessage, error) {
	if req == nil {
		return nil, nil, errors.New("回复请求不能为空")
	}
	if strings.TrimSpace(req.SessionID) == "" || strings.TrimSpace(req.Content) == "" || req.AgentID == 0 {
		return nil, nil, errors.New("回复会话、内容和坐席身份不能为空")
	}
	if s == nil || s.localSend == nil || s.dispatch == nil {
		return nil, nil, errors.New("回复服务未初始化")
	}
	ch, external := mapInboxPlatformToChannel(req.Platform)
	localChannel := req.Platform == model.PlatformWeb || req.Platform == model.PlatformWebEmbed
	if !external && !localChannel {
		return &InboxReplyDelivery{Status: InboxReplyNoRoute, Error: "平台无对应出站发送器"}, nil, nil
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil, nil, errors.New("回复租户上下文不可用")
	}
	if external {
		if err := validateInboxReplyTarget(req, tenantID, ch); err != nil {
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(ch), Error: err.Error()}, nil, nil
		}
		if strings.TrimSpace(req.ExpectedConversationID) != "" && strings.TrimSpace(req.Hub.ConversationID) != strings.TrimSpace(req.ExpectedConversationID) {
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(ch), Error: "当前收件箱会话与客服会话不匹配"}, nil, nil
		}
	}
	requestID := strings.TrimSpace(req.RequestID)
	idempotent := requestID != ""
	if requestID == "" {
		requestID = uuid.NewString()
	}
	if len(requestID) > 100 || strings.ContainsAny(requestID, " \t\r\n") {
		return nil, nil, errors.New("回复请求标识无效")
	}
	correlationID := newOutboundCorrelation(ch, req.AccountID, req.SessionID, "human:"+requestID)
	if external {
		correlationID = newOutboundCorrelation(ch, req.AccountID, req.Hub.ConversationID, "human:"+req.SessionID+":"+requestID)
	}
	var lockKey string
	if idempotent {
		if delivery, message, found, err := findExistingInboxReply(ctx, req, ch, correlationID); err != nil {
			return nil, nil, err
		} else if found {
			return delivery, message, nil
		}
		lockKey = tenant.RedisKey(ctx, "hivemtk:session:human-reply:"+correlationID)
		claimed, err := cache.GetGlobalCache().SetNX(ctx, lockKey, correlationID, 24*time.Hour)
		if err != nil {
			return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(ch), Error: "无法确认该回复是否已提交"}, nil, nil
		}
		if !claimed {
			delivery, message, found, lookupErr := findExistingInboxReply(ctx, req, ch, correlationID)
			if lookupErr != nil {
				return nil, nil, lookupErr
			}
			if found {
				return delivery, message, nil
			}
			return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(ch), Error: "相同回复正在处理，请核对会话记录"}, nil, nil
		}
	}
	eventID := "human_reply:" + correlationID
	ctx = OutboundCorrelationToContext(ctx, correlationID)
	ctx = OutboundOriginToContext(ctx, OutboundOriginHuman)
	ctx = OutboundSessionIDToContext(ctx, req.SessionID)
	msg, err := s.localSend(ctx, req.SessionID, req.Content, strconv.FormatUint(uint64(req.AgentID), 10), req.SenderName)
	if err != nil {
		status := InboxReplyFailed
		if idempotent {
			status = InboxReplyUnknown
		}
		return &InboxReplyDelivery{Status: status, Error: "本地消息写入结果未确认"}, nil, nil
	}
	if localChannel {
		status := InboxReplyLocal
		if msg.DeliveredAt != nil {
			status = InboxReplyDelivered
		}
		return &InboxReplyDelivery{Status: status, Channel: string(req.Platform)}, msg, nil
	}
	sent, platformMsgID, err := s.dispatch(ctx, ch, req.AccountID, eventID, req.Content, req.Hub)
	if errors.Is(err, ErrOutboundDelayed) {
		return &InboxReplyDelivery{Status: InboxReplyDelayed, Channel: string(ch)}, msg, nil
	}
	if errors.Is(err, ErrOutboundQueued) || (err == nil && sent && isBridgeOutboundChannel(ch) && platformMsgID == "") {
		return &InboxReplyDelivery{Status: InboxReplyQueued, Channel: string(ch)}, msg, nil
	}
	if errors.Is(err, ErrOutboundUnknown) {
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(ch), Error: "已提交但结算未确认，请核对后再操作"}, msg, nil
	}
	if sent && err != nil {
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(ch), Error: "已提交但结算未确认，请核对后再操作"}, msg, nil
	}
	if err != nil {
		if channelError := AsChannelError(err); channelError != nil && channelError.Category == CategoryUnknown {
			return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(ch), Error: err.Error()}, msg, nil
		}
		return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(ch), Error: err.Error()}, msg, nil
	}
	if !sent {
		return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(ch), Error: "平台拒收或未送达"}, msg, nil
	}
	delivery := &InboxReplyDelivery{Status: InboxReplyPlatformConfirmed, Channel: string(ch), PlatformMsgID: platformMsgID}
	if platformMsgID != "" {
		delivery.Status = InboxReplyDelivered
	}
	return delivery, msg, nil
}

func (s *CustomerSessionService) ReplyAsAgent(ctx context.Context, session *model.CustomerSession, req *InboxReplyRequest, outbound *InboxReplyOutboundService) (*InboxReplyDelivery, *model.SessionMessage, error) {
	if session == nil || req == nil || outbound == nil || req.SessionID != session.SessionID || req.Platform != session.Platform || req.AccountID != session.AccountID {
		return &InboxReplyDelivery{Status: InboxReplyFailed, Error: "回复会话身份不匹配"}, nil, nil
	}
	if tenantID := tenant.WriteTenantID(ctx); tenantID == 0 || tenantID != session.TenantID || tenant.IsSystemScope(ctx) {
		return &InboxReplyDelivery{Status: InboxReplyFailed, Error: "回复租户上下文不可用"}, nil, nil
	}
	channel, external := mapInboxPlatformToChannel(session.Platform)
	localChannel := session.Platform == model.PlatformWeb || session.Platform == model.PlatformWebEmbed
	if !external && !localChannel {
		return &InboxReplyDelivery{Status: InboxReplyNoRoute, Error: "平台无对应出站发送器"}, nil, nil
	}
	if external {
		target, err := NewInboxService().ResolveCustomerSessionReplyTarget(ctx, session)
		if err != nil {
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: err.Error()}, nil, nil
		}
		if req.ExpectedConversationID != "" && target.ConversationID != req.ExpectedConversationID {
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: "当前收件箱会话与客服会话不匹配"}, nil, nil
		}
		req.Hub = target
	}
	if !CustomerSessionCanSendMessage(session) {
		return &InboxReplyDelivery{Status: InboxReplyFailed, Error: "会话已结束，无法发送回复"}, nil, nil
	}
	if session.HandlerType != model.HandlerTypeHuman || session.AgentID == 0 || session.AgentID != req.AgentID {
		if err := s.TakeoverByAgent(ctx, &TakeoverRequest{
			SessionID:   session.ID,
			AgentID:     req.AgentID,
			Reason:      "agent_reply",
			SelfService: true,
		}); err != nil {
			return nil, nil, err
		}
	}
	req.SenderName = firstNonEmpty(req.SenderName, session.AgentName)
	return outbound.Reply(ctx, req)
}

func validateInboxReplyTarget(req *InboxReplyRequest, tenantID uint, channel WebhookChannel) error {
	if req.Hub == nil {
		return errors.New("外部渠道回复缺少收件人会话")
	}
	hub := req.Hub
	if hub.TenantID != tenantID {
		return errors.New("回复目标租户不匹配")
	}
	if strings.TrimSpace(req.AccountID) == "" || strings.TrimSpace(hub.AccountID) != strings.TrimSpace(req.AccountID) {
		return errors.New("回复目标渠道账号不匹配")
	}
	if strings.TrimSpace(hub.Platform) != string(channel) || req.Platform != model.Platform(hub.Platform) {
		return errors.New("回复目标平台不匹配")
	}
	if strings.TrimSpace(hub.ConversationID) == "" || strings.TrimSpace(hub.SenderID) == "" || hub.IsGroup {
		return errors.New("回复目标会话或收件人缺失或不明确")
	}
	if hub.Direction != "inbound" {
		return errors.New("回复目标必须由原始客户入站会话确认")
	}
	if hub.Visibility != model.VisibilityPublic || len(hub.AudienceJSON) == 0 || !containsInboxReplyAudience(hub.AudienceJSON, hub.SenderID) {
		return errors.New("原始入站消息未确认私聊收件人")
	}
	if source, _ := hub.VisibilityEvidence["source"].(string); source != "channel_ingress" {
		return errors.New("原始入站消息缺少可信私聊证据")
	}
	return nil
}

func containsInboxReplyAudience(audience model.JSONStrings, recipientID string) bool {
	for _, audienceID := range audience {
		if strings.TrimSpace(audienceID) == strings.TrimSpace(recipientID) {
			return true
		}
	}
	return false
}

func findExistingInboxReply(ctx context.Context, req *InboxReplyRequest, channel WebhookChannel, correlationID string) (*InboxReplyDelivery, *model.SessionMessage, bool, error) {
	tenantID := tenant.WriteTenantID(ctx)
	messages, err := repository.NewSessionMessageRepository().ListByCorrelationIDs(ctx, tenantID, []string{correlationID}, 1)
	if err != nil {
		return nil, nil, false, err
	}
	if len(messages) == 0 {
		return nil, nil, false, nil
	}
	message := &messages[0]
	if message.SessionID != req.SessionID || message.SenderType != "agent" || message.Content != req.Content {
		return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: "请求标识已用于另一条回复"}, nil, true, nil
	}
	if req.Platform == model.PlatformWeb || req.Platform == model.PlatformWebEmbed {
		status := InboxReplyLocal
		if message.DeliveredAt != nil {
			status = InboxReplyDelivered
		}
		return &InboxReplyDelivery{Status: status, Channel: string(req.Platform)}, message, true, nil
	}
	delayed, delayedErr := repository.NewDelayedOutboundRepositoryDefault().FindByCorrelationID(ctx, tenantID, correlationID)
	if delayedErr == nil {
		switch delayed.Status {
		case model.DelayedStatusPending:
			if delayed.Kind == model.DelayedKindQuietHours {
				return &InboxReplyDelivery{Status: InboxReplyDelayed, Channel: string(channel)}, message, true, nil
			}
			return &InboxReplyDelivery{Status: InboxReplyQueued, Channel: string(channel)}, message, true, nil
		case model.DelayedStatusSending, model.DelayedStatusUnknown:
			return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(channel), Error: delayed.LastError}, message, true, nil
		case model.DelayedStatusFailed:
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: delayed.LastError}, message, true, nil
		case model.DelayedStatusSuperseded:
			return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: "回复已被更新的会话状态取代"}, message, true, nil
		}
	} else {
		return nil, nil, false, delayedErr
	}
	hubRows, err := repository.NewMessageHubRepository().GetByMsgIDsInScopeWithConv(ctx, string(channel), req.AccountID,
		req.Hub.ConversationID, []string{outboundHubMsgID(channel, correlationID)})
	if err != nil {
		return nil, nil, false, err
	}
	if len(hubRows) == 0 {
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(channel)}, message, true, nil
	}
	hub := &hubRows[0]
	if hub.TenantID != tenantID || hub.ReceiverID != req.Hub.SenderID {
		return nil, nil, false, errors.New("原回复记录的租户或收件人不匹配")
	}
	switch hub.Status {
	case "pending":
		if isBridgeOutboundChannel(channel) {
			return &InboxReplyDelivery{Status: InboxReplyQueued, Channel: string(channel)}, message, true, nil
		}
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(channel)}, message, true, nil
	case "sent", "delivered":
		status := InboxReplyPlatformConfirmed
		if hub.PlatformMsgID != "" {
			status = InboxReplyDelivered
		}
		return &InboxReplyDelivery{Status: status, Channel: string(channel), PlatformMsgID: hub.PlatformMsgID}, message, true, nil
	case "send_failed":
		return &InboxReplyDelivery{Status: InboxReplyFailed, Channel: string(channel), Error: hub.PushError}, message, true, nil
	case "unknown":
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(channel), Error: hub.PushError}, message, true, nil
	default:
		return &InboxReplyDelivery{Status: InboxReplyUnknown, Channel: string(channel)}, message, true, nil
	}
}

// mapInboxPlatformToChannel 把客服会话平台映射到统一出站渠道。
// web/web_embed 是本地 WS 访客，无外部发送器（由调用方走本地路径）。
func mapInboxPlatformToChannel(p model.Platform) (WebhookChannel, bool) {
	switch p {
	case model.PlatformDouyin:
		return ChannelDouyin, true
	case model.PlatformKuaishou:
		return ChannelKuaishou, true
	case model.PlatformXiaohongshu:
		return ChannelXiaohongshu, true
	case model.PlatformXianyu:
		return ChannelXianyu, true
	case model.PlatformTiktok:
		return ChannelTiktok, true
	case model.PlatformWeChat:
		return ChannelWechat, true
	case model.PlatformWeb, model.PlatformWebEmbed:
		return "", false
	default:
		return "", false
	}
}
