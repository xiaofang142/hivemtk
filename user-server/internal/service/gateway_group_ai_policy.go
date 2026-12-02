package service

import "strings"

func gatewayGroupAIAllowed(channel string, isGroup bool, extra map[string]any) bool {
	if !isGroup || !gatewayGroupRequiresMention(channel) || extra == nil || extra["ingress_entry"] != "gateway" {
		return true
	}
	for _, key := range []string{"ctx.mentioned", "ctx.at_me", "ctx.group_ai_enabled"} {
		switch value := extra[key].(type) {
		case bool:
			if value {
				return true
			}
		case string:
			if strings.EqualFold(strings.TrimSpace(value), "true") {
				return true
			}
		}
	}
	return false
}

func gatewayGroupRequiresMention(channel string) bool {
	switch channel {
	case "wecom", "feishu", "telegram", "whatsapp", "qq", "personal_wx", "douyin", "xiaohongshu":
		return true
	default:
		return false
	}
}
