package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

// InboundDirectionEvidence 是服务端判定自他所依据的全部客观事实。
//
// 为什么要在服务端重判：前端 parseMessageItem 曾用 sender_id 反推方向
// （sender_type 为 self 时填账号ID，否则填会话ID），而方向本身又由
// DOM 布局（类名 / isMyMessage）推导。真机实测（2026-12-07，账号 Hivemtk）
// 抖音的 isMyMessage 对客户消息同样返回 true，方向判错后 sender_id 必错，
// 同一平台用户的 18 条消息被判成 inbound 9 + outbound 9。
// 前端因此只能提供事实，不得提供结论。
//
// 字段语义：
//   - SenderName / SenderAvatar：本条消息气泡上的发送者展示名与头像。
//   - PeerName / PeerAvatar：本会话对方（单聊）或群名（群聊）的展示名与头像。
//   - SelfName / SelfAvatar：本账号在平台上的展示名与头像（服务端配置）。
//   - IsGroup：会话形态，群聊下 peer 语义不成立，只能靠 name/avatar 与账号自身比对。
type InboundDirectionEvidence struct {
	SenderName   string
	SenderAvatar string
	PeerName     string
	PeerAvatar   string
	SelfName     string
	SelfAvatar   string
	IsGroup      bool
}

// InboundDirection 是判定结论。Direction 取值 self / customer / unknown。
type InboundDirection struct {
	Direction string
	Evidence  string
}

// avatarIdentity 从头像 URL 中抽出跨消息稳定的身份段。
//
// 两个平台的同一头像存在多种形态，必须归一化成同一个身份段，否则比对必然失效：
//
//	douyin  …/aweme-avatar/tos-cn-i-0813c001_o03DS89H2...…jpeg           （个人页，带扩展名）
//	        …/aweme-avatar/tos-cn-i-0813c001_o03DS89H2...~c5_168x168.webp （气泡，带尺寸后缀）
//	        → 同一个人 → tos-cn-i-0813c001_o03DS89H2...
//	xiaohongshu …/avatar/1040g2jo3240i263cnu6g5qe64shcnc7uh9pchv8
//	        → 1040g2jo3240i263cnu6g5qe64shcnc7uh9pchv8
//
// 归一化规则：去查询串 → 取标记后的路径段 → 去 `~` 起的尺寸变体后缀 →
// 去图片扩展名 → 去非字母数字字符。抽不到时返回空串，调用方据此放弃头像判据。
func avatarIdentity(rawURL string) string {
	url := strings.TrimSpace(rawURL)
	if url == "" {
		return ""
	}
	if idx := strings.Index(url, "?"); idx >= 0 {
		url = url[:idx]
	}
	markers := []string{"/aweme-avatar/", "/avatar/"}
	for _, marker := range markers {
		idx := strings.Index(url, marker)
		if idx < 0 {
			continue
		}
		tail := url[idx+len(marker):]
		if cut := strings.Index(tail, "~"); cut >= 0 {
			tail = tail[:cut]
		}
		if slash := strings.LastIndex(tail, "/"); slash >= 0 {
			tail = tail[slash+1:]
		}
		for _, ext := range []string{".jpeg", ".jpg", ".png", ".webp", ".gif"} {
			if len(tail) > len(ext) && strings.HasSuffix(strings.ToLower(tail), ext) {
				tail = tail[:len(tail)-len(ext)]
				break
			}
		}
		var identity strings.Builder
		for _, r := range tail {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				identity.WriteRune(r)
			}
		}
		normalized := identity.String()
		if len(normalized) >= 8 {
			return normalized
		}
	}
	return ""
}

// ResolveInboundDirection 在服务端判定本条消息是否本账号自己发出。
//
// 判定顺序按证据强度递减，任一强证据成立即定论，冲突则 unknown：
//
//	L1 头像指纹：发送者头像 == 对方头像 → customer；== 账号自身头像 → self。
//	   avatars are the strongest available evidence: 真机实测抖音/小红书同一侧
//	   消息头像完全一致，且头像不随 CSS 类名改版而变化。
//	L2 名称比对：发送者名 == 账号自身名 → self；== 对方名（单聊）→ customer。
//	   仅在头像缺证据时使用，且要求名称在会话内唯一（群聊里同名成员多，不判）。
//
// 全部证据缺失、或互相矛盾时返回 unknown —— 调用方据此只入库、不触发 AI，
// 绝不把客户消息当自己发出去，也绝不把自己消息当客户消息回灌。
func ResolveInboundDirection(ev InboundDirectionEvidence) InboundDirection {
	senderAvatar := avatarIdentity(ev.SenderAvatar)
	peerAvatar := avatarIdentity(ev.PeerAvatar)
	selfAvatar := avatarIdentity(ev.SelfAvatar)

	// ── L1 头像指纹 ────────────────────────────────────────────────
	//
	// 判定顺序的内在理由：先排除「是不是自己」，再确认「是不是对方」。
	// 自己头像与对方头像同时命中同一发送者（账号自己跟自己聊、或采集串行）
	// 时无法归属，必须 unknown，不能任选一侧——历史上把 unknown 默认成
	// customer 的做法正是客户消息被自己发出的根源。
	if senderAvatar != "" {
		matchesSelf := selfAvatar != "" && senderAvatar == selfAvatar
		matchesPeer := !ev.IsGroup && peerAvatar != "" && senderAvatar == peerAvatar
		switch {
		case matchesSelf && matchesPeer:
			return InboundDirection{Direction: "unknown", Evidence: "avatar_ambiguous"}
		case matchesSelf:
			return InboundDirection{Direction: "self", Evidence: "avatar_self"}
		case matchesPeer:
			return InboundDirection{Direction: "customer", Evidence: "avatar_peer"}
		case peerAvatar != "" && !matchesSelf && !matchesPeer:
			// 双方头像都知道，且发送者既不是自己也不是对方：会话内不该出现的第三方，
			// 无法归属，不猜。
			return InboundDirection{Direction: "unknown", Evidence: "avatar_unmatched"}
		}
	}

	// ── L2 名称比对 ────────────────────────────────────────────────
	senderName := strings.TrimSpace(ev.SenderName)
	selfName := strings.TrimSpace(ev.SelfName)
	peerName := strings.TrimSpace(ev.PeerName)
	if senderName != "" {
		matchesSelf := selfName != "" && strings.EqualFold(senderName, selfName)
		matchesPeer := !ev.IsGroup && peerName != "" && strings.EqualFold(senderName, peerName)
		switch {
		case matchesSelf && matchesPeer:
			return InboundDirection{Direction: "unknown", Evidence: "name_ambiguous"}
		case matchesSelf:
			return InboundDirection{Direction: "self", Evidence: "name_self"}
		case matchesPeer:
			return InboundDirection{Direction: "customer", Evidence: "name_peer"}
		}
	}

	return InboundDirection{Direction: "unknown", Evidence: "no_evidence"}
}

// ApplyInboundDirection 把服务端判定结果写回事件。
//
// 覆盖策略按证据有无与误判后果的不对称性设计：
//
//	服务端有证据（self / customer）→ 直接覆盖前端结论，这是权威裁决。
//	服务端无证据（unknown）：
//	  - 前端说 self：降级为 unknown。false-self 是最危险的误判——客户消息被当成
//	    自己发的，入库为 outbound 后永不回复（本次故障即此）。
//	  - 前端说 customer：保留。false-customer 的代价是可能对自己的消息回一句，
//	    有回环中间件兜底；而把它降级为 unknown 会让所有拿不到头像的消息全部
//	    停止回复，属于更大的伤害。
//
// 空值同样按无证据处理，避免前端漏报导致整条链路静默。
func ApplyInboundDirection(event *model.MessageEvent, direction InboundDirection) bool {
	if event == nil || direction.Direction == "" {
		return false
	}
	previous := strings.ToLower(strings.TrimSpace(event.SenderType))
	if event.Extra == nil {
		event.Extra = map[string]any{}
	}
	event.Extra["direction_source"] = direction.Evidence
	event.Extra["direction_decided_by"] = "server"

	if direction.Direction != "unknown" {
		if previous == direction.Direction {
			return false
		}
		event.SenderType = direction.Direction
		event.Extra["direction_previous"] = previous
		event.Extra["sender_type"] = direction.Direction
		return true
	}

	// 服务端无证据：只处理「前端声称 self」这一危险方向。
	if previous == "self" || previous == "agent" {
		event.SenderType = "unknown"
		event.Extra["direction_previous"] = previous
		event.Extra["sender_type"] = "unknown"
		event.Extra["direction_evidence"] = direction.Evidence
		return true
	}
	return false
}

func toPlainString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}
