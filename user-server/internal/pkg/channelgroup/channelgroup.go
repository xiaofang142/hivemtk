package channelgroup

import (
	"strings"
	"sync/atomic"
)

const (
	CodeSageX          = "sagex"
	CodeTelegram       = "telegram"
	CodeWhatsApp       = "whatsapp"
	CodeWeCom          = "wecom"
	CodeWeComCS        = "wecomcs"
	CodeFeishu         = "feishu"
	CodeDingTalk       = "dingtalk"
	CodeSlack          = "slack"
	CodeOneBot         = "onebot"
	CodeWeComBot       = "wecombot"
	CodeWechatOfficial = "wechat_official"
	CodeCustom         = "custom"
	CodeWeb            = "web"
	CodeSMS            = "sms"
	CodeEmail          = "email"
	CodeCard           = "card"
)

const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
	DirectionBoth     = "both"

	OutboundPathBridgeOutbox = "bridge_outbox"
	OutboundPathDirectAPI    = "direct_api"
	OutboundPathNone         = "none"

	MineModeBridge = "bridge"
	MineModeDirect = "direct"
	MineModeNone   = "none"

	CapabilityNotifyExternal        = "notify_external"
	CapabilityNotifyIdentity        = "notify_identity"
	CapabilityNotifySender          = "notify_sender"
	CapabilityNotifyIdentityFormat  = "notify_identity_format"
	NotifyIdentityFormatSignedInt64 = "signed_int64"
)

type Seed struct {
	Code         string
	Name         string
	Direction    string
	OutboundPath string
	MineMode     string
	Transports   []string
	Capabilities map[string]any
	Experimental bool
	Enabled      bool
	SortOrder    int
	Remark       string
}

func InitialSeeds() []Seed {
	return []Seed{
		{
			Code: CodeSageX, Name: "SageX 采集与桥接", Direction: DirectionBoth,
			OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"bridge_outbox": true, "local_collector": true,
				"ai_agent_switch": true, "publish_customer_message_only": true, "gateway_group_requires_mention": true,
			},
			Enabled: true, SortOrder: 10,
		},
		{
			Code: CodeTelegram, Name: "Telegram API", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"webhook": true, "polling": true,
				CapabilityNotifyExternal: true, CapabilityNotifyIdentity: true, CapabilityNotifySender: true,
				CapabilityNotifyIdentityFormat: NotifyIdentityFormatSignedInt64,
				"ai_account_gate":              true, "ai_agent_switch": true, "gateway_group_requires_mention": true,
			},
			Enabled: true, SortOrder: 20,
		},
		{
			Code: CodeWhatsApp, Name: "WhatsApp Cloud API", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"webhook": true, "templates": true,
				"ai_account_gate": true, "ai_agent_switch": true, "gateway_group_requires_mention": true,
			},
			Enabled: true, SortOrder: 30,
		},
		{
			Code: CodeWeCom, Name: "企业微信自建应用", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"webhook": true, "managed_identity": true,
				CapabilityNotifyExternal: true, CapabilityNotifyIdentity: true, CapabilityNotifySender: true,
				"webhook_xml_envelope": true, "ai_account_gate": true, "ai_agent_switch": true,
				"owns_inbound_ai_trigger": true, "gateway_group_requires_mention": true,
				"member_session_lock": true, "member_msg_type_authoritative": true,
				"wecom_application_reply_eligible": true, "business_turn_claim": true, "wecom_settlement": true,
			},
			Enabled: true, SortOrder: 40,
		},
		{
			Code: CodeWeComCS, Name: "企业微信客服", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"webhook": true, "managed_identity": true,
				"webhook_xml_envelope": true, "ai_account_gate": true, "ai_agent_switch": true,
				"auto_reply_text_only": true, "member_msg_type_authoritative": true,
				"business_turn_claim": true, "wecomcs_reply_reservation": true,
			},
			Enabled: true, SortOrder: 50,
		},
		{
			Code: CodeFeishu, Name: "飞书开放平台", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{
				"webhook": true, "managed_identity": true,
				CapabilityNotifyExternal: true, CapabilityNotifyIdentity: true, CapabilityNotifySender: true,
				"ai_account_gate": true, "ai_agent_switch": true, "publish_customer_message_only": true,
				"gateway_group_requires_mention": true,
			},
			Enabled: true, SortOrder: 60,
		},
		{
			Code: CodeDingTalk, Name: "钉钉机器人", Direction: DirectionOutbound,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 70,
		},
		{
			Code: CodeSlack, Name: "Slack", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 80,
		},
		{
			Code: CodeOneBot, Name: "OneBot", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 90,
		},
		{
			Code: CodeWeComBot, Name: "群机器人", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 100,
		},
		{
			Code: CodeWechatOfficial, Name: "微信公众号", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 110,
		},
		{
			Code: CodeCustom, Name: "通用回调", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"webhook": true},
			Enabled: true, SortOrder: 120,
		},
		{
			Code: CodeWeb, Name: "网页会话", Direction: DirectionBoth,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http", "websocket"}, Capabilities: map[string]any{"display": true},
			Enabled: true, SortOrder: 130,
		},
		{
			Code: CodeSMS, Name: "短信通道", Direction: DirectionOutbound,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"template": true},
			Enabled: true, SortOrder: 140,
		},
		{
			Code: CodeEmail, Name: "邮件通道", Direction: DirectionOutbound,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeDirect,
			Transports: []string{"http"}, Capabilities: map[string]any{"attachment": true},
			Enabled: true, SortOrder: 150,
		},
		{
			Code: CodeCard, Name: "卡片消息", Direction: DirectionOutbound,
			OutboundPath: OutboundPathDirectAPI, MineMode: MineModeNone,
			Transports: []string{"internal"}, Capabilities: map[string]any{"card": true},
			Enabled: true, SortOrder: 160,
		},
	}
}

var groupRegistryVersion atomic.Uint64

func BumpGroupRegistryVersion() {
	groupRegistryVersion.Add(1)
}

func GroupRegistryVersion() uint64 {
	return groupRegistryVersion.Load()
}

func Normalize(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

func KnownGroupCode(code string) bool {
	normalized := strings.ToLower(strings.TrimSpace(code))
	for _, seed := range InitialSeeds() {
		if seed.Code == normalized {
			return true
		}
	}
	return false
}

func SeedByCode(code string) (Seed, bool) {
	normalized := strings.ToLower(strings.TrimSpace(code))
	for _, seed := range InitialSeeds() {
		if seed.Code == normalized {
			return seed, true
		}
	}
	return Seed{}, false
}

func GroupName(code string) string {
	if seed, ok := SeedByCode(code); ok {
		return seed.Name
	}
	return ""
}

func SeedsWithCapability(capability string) []Seed {
	result := make([]Seed, 0)
	for _, seed := range InitialSeeds() {
		enabled, ok := seed.Capabilities[capability]
		if !ok {
			continue
		}
		switch value := enabled.(type) {
		case bool:
			if value {
				result = append(result, seed)
			}
		case string:
			if strings.EqualFold(strings.TrimSpace(value), "true") {
				result = append(result, seed)
			}
		}
	}
	return result
}

func CapabilityString(seed Seed, capability string) string {
	if seed.Capabilities == nil {
		return ""
	}
	raw, ok := seed.Capabilities[capability]
	if !ok {
		return ""
	}
	if value, ok := raw.(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}
