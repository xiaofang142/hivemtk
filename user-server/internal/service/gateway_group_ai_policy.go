package service

import "strings"

// gatewayGroupAIAllowed 群聊消息是否允许触发 AI。
//
// 两道判据是「或」的关系，任一足以放行：
//  1. 显式提及：消息里 @ 到本账号（前端上报 ctx.mentioned / ctx.at_me）。
//  2. 账号级 opt-in：渠道账号开了「群聊自动回复」（channel_accounts.group_reply_enabled）。
//     调用方已先经 autoReplySvc.Enabled 判定该开关，结果作为 accountGroupOptIn 传入。
//     运维在账号配置里显式打开群聊回复，就是「允许机器人在群里说话」的明确授权。
//
// 为什么必须有第 2 条（2026-12-07 真机核对所得）：
//
//	小红书网页版群聊**没有 @ 成员功能**——聊天输入区只有「表情」按钮，无任何提及入口；
//	抖音有（敲 @ 会弹出 MentionMentionItemcontainer 成员面板）。
//	若只认 @，小红书群聊永远拿不到 ctx.mentioned，等于永久失联：运维明明开了群聊
//	回复开关，机器人在群里一句话都发不出。
//
// 只对 gateway 入站生效：官方 webhook 渠道（wecom/feishu/qq 等）的群消息由平台侧
// 保证只推送与机器人相关的消息，不需要 @ 兜底。
func gatewayGroupAIAllowed(channel string, isGroup bool, extra map[string]any, accountGroupOptIn bool) bool {
	if !isGroup || !gatewayGroupRequiresMention(channel) {
		return true
	}
	if extra == nil || extra["ingress_entry"] != "gateway" {
		return true
	}
	if accountGroupOptIn {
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
