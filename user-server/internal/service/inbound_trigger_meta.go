package service

import "time"

type TriggerInboundOption func(*TriggerInboundMeta)

type TriggerInboundMeta struct {
	SenderName            string
	IsGroup               bool
	GroupID               string
	GroupName             string
	AccountNamespace      string
	WeComMemberID         string
	processingLockClaimed bool

	SessionWebhook          string
	SessionWebhookExpiredAt int64
	ChannelMsgID            string

	BusLLMSessionID string
	ConversationID  string
	MessageID       string
	Direction       string
	PlatformMsgID   string
	CorrelationID   string
	OriginalSentAt  time.Time
	ClientSeq       int64
	ConversationKey string
	ReplyToEventID  string
	ReplyToSeq      int64

	ReplyAuthorization *ReplyAuthorizationDecision
}

func WithWeComMemberID(memberID string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.WeComMemberID = memberID }
}

func WithSenderName(name string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.SenderName = name }
}

func WithGroup(groupID, groupName string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) {
		m.IsGroup = true
		m.GroupID = groupID
		m.GroupName = groupName
	}
}

func WithReplyAuthorization(decision *ReplyAuthorizationDecision) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.ReplyAuthorization = decision }
}

func WithSessionWebhook(url string, expiredAt int64) TriggerInboundOption {
	return func(m *TriggerInboundMeta) {
		m.SessionWebhook = url
		m.SessionWebhookExpiredAt = expiredAt
	}
}

func WithChannelMsgID(msgID string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.ChannelMsgID = msgID }
}

func WithBusLLMSessionID(id string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.BusLLMSessionID = id }
}

func WithConversationID(id string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.ConversationID = id }
}

func WithMessageID(id string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.MessageID = id }
}

func WithDirection(direction string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.Direction = direction }
}

func WithPlatformMsgID(id string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.PlatformMsgID = id }
}

func WithCorrelationID(id string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.CorrelationID = id }
}

func WithOriginalSentAt(at time.Time) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.OriginalSentAt = at }
}

func WithNaturalOrder(clientSeq int64, conversationKey, replyToEventID string, replyToSeq int64) TriggerInboundOption {
	return func(m *TriggerInboundMeta) {
		m.ClientSeq = clientSeq
		m.ConversationKey = conversationKey
		m.ReplyToEventID = replyToEventID
		m.ReplyToSeq = replyToSeq
	}
}

func (m *TriggerInboundMeta) EffectiveSentAt(fallback time.Time) time.Time {
	if m != nil && !m.OriginalSentAt.IsZero() {
		return m.OriginalSentAt
	}
	return fallback
}

func WithAccountNamespace(ns string) TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.AccountNamespace = ns }
}

func withProcessingLockClaimed() TriggerInboundOption {
	return func(m *TriggerInboundMeta) { m.processingLockClaimed = true }
}
