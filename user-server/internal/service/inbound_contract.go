package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

// 入站契约归一化（四链路统一的收敛层）。
//
// 定位：四条入站链路（Bridge / SageX / Webhook / WebEmbed）的**传输协议不合并**——
// 平台验签、Android 通知监听、浏览器 DOM 采集在物理上无法归一。但它们在进入
// 收件箱之前必须收敛成**同一套字段契约**，否则落库方向、AI 触发分支、时间可信度
// 全靠各写各的碰巧对上。
//
// 为什么收敛点必须在这里：`NormalizeEvent` 是 HandleIngressMessage 与
// HandleIngressBatch 的**第一行**，也是全仓唯一「所有链路都必经、且在任何业务
// 判定之前」的位置。再往后（路由/幂等/落库）已经在读这些字段，晚了就来不及。
//
// 设计约束：
//   - 只补缺省、归一取值域、搬移语义等价字段；**不猜测**
//   - 不查库：纯函数，可单测、可并发
//   - 幂等：已规范的值不变，重复调用结果一致
const (
	// AccountNamespaceChannel 表示 account_id 指向渠道账号
	// （channel_accounts.id，通过 group_code 关联 channel_groups.code）。
	AccountNamespaceChannel = "channel"
	// AccountNamespacePlatform 表示 account_id 指向平台侧适配器账号
	// （adapter_accounts.id，按 group_code 区分协议分组）。
	AccountNamespacePlatform = "platform"
)

// inboundSenderTypeWhitelist 是 SenderType 的合法取值域。
//
// 依据是下游真实判定点，不是"看起来合理"：
//   - "self"/"agent" → 方向判 outbound（inbox_ingress_persist.go:66）
//   - "system"       → 系统公告，特殊输入卫生（inbox_ingress.go:636）
//   - "user"         → 客户侧（sales_persona.go:89 与 "customer" 等价；访客链路用这个）
//   - "customer"     → 客户侧（SageX / 部分解析器用这个）
//   - "ai"           → AI 产出
//   - "staff"        → 人工坐席
//
// 刻意不合并 "user"↔"customer"：二者在 sales_persona 里已被显式并列为同义，
// 强行合并会改写存量方向统计。归一化只解决「空值」和「非法值」。
// "unknown" 也是合法值：它是归一化的**输出**（空值/非法值的落点）。
// 白色名单必须包含它，否则「归一 → 再校验」会把自己刚写的值判成非法。
var inboundSenderTypeWhitelist = map[string]struct{}{
	"self": {}, "agent": {}, "system": {}, "user": {},
	"customer": {}, "ai": {}, "staff": {}, "unknown": {},
}

// platformAccountChannels 是 account_id 指向**平台表主键**的渠道集合。
//
// 其余渠道（桥接族 + SageX + web_embed）的 account_id 一律是 channel_accounts.id。
//
// qq 之所以在这里：Webhook 的 QQ 回调从 qq_accounts 取密钥、按该表主键定位账号。
// 注意 SageX 也能上报 QQ（Android 通知监听），那条路的 account_id 是
// channel_accounts.id —— 所以本函数只在「未显式声明 namespace」时按渠道猜默认值，
// 显式声明永远优先，不做覆盖。
var platformAccountChannels = map[string]struct{}{
	"wecom": {}, "wechat": {}, "wechat_official": {}, "feishu": {}, "telegram": {}, "whatsapp": {},
	"dingtalk": {}, "qq": {}, "wecomcs": {}, "onebot": {},
	"slack": {}, "wecombot": {}, "custom": {},
}

// IsPlatformAccountChannel 判断该渠道的 account_id 是否指向平台侧账号表主键。
//
// 与 defaultAccountNamespace 同源：只为「取凭据该去哪张表」这一件事暴露判断，
// 避免调用方各自复制一份渠道清单（复制过就会漂移）。
func IsPlatformAccountChannel(channel string) bool {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	_, ok := platformAccountChannels[normalized]
	return ok
}

// NormalizeInboundContract 是四链路契约收敛点。
//
// 解决三类「各写各的」导致的漂移：
//
//  1. account_namespace 缺失 → 按渠道推导默认值。
//     不补会落到 shouldTriggerAIForUnifiedIngress 的 legacy 混合回落分支，
//     行为取决于「account_id 能否 ParseUint」这种偶然条件。
//
//  2. SenderType 空值/非法值 → 归一为 "unknown"（明确标记未知，不猜）。
//     空串在方向判定里等价于 inbound，但语义上是「不知道」；写成 "unknown"
//     能让「这条消息方向不明」在数据里可查，而不是伪装成客户发言。
//
//  3. OccurredAt 缺失但 Timestamp 有值 → 搬进 OccurredAt。
//     依据：四条链路的 Timestamp 都是「平台/客户端给出的消息发生时间」
//     （TG 的 date、WA 的 timestamp、QQ 的 timestamp、SageX 的 captured_at），
//     语义与 OccurredAt 等价，只是放错字段。搬移后 message_hub.occurred_at
//     不再为 NULL，跨链路按发生时间排序/对账才成立。
//     **不伪造**：两者都空时保持零值，落库仍标 time_untrusted。
func NormalizeInboundContract(event *model.MessageEvent) {
	if event == nil {
		return
	}
	if event.Extra == nil {
		event.Extra = map[string]any{}
	}
	var changes map[string]string

	// ── 1. account_namespace ──────────────────────────────────────────
	rawNS, _ := event.Extra["account_namespace"].(string)
	ns := strings.ToLower(strings.TrimSpace(rawNS))
	switch {
	case ns == AccountNamespaceChannel || ns == AccountNamespacePlatform:
		// 合法但可能带空白/大写：必须写回归一值，否则下游 `== "channel"` 会失配
		if rawNS != ns {
			event.Extra["account_namespace"] = ns
			markChange(&changes, "account_namespace", "normalized_case")
		}
	default:
		derived := defaultAccountNamespace(event.GroupCode)
		if derived != "" {
			event.Extra["account_namespace"] = derived
			if ns == "" {
				markChange(&changes, "account_namespace", "filled:"+derived)
			} else {
				markChange(&changes, "account_namespace", "invalid_to_"+derived)
			}
		}
	}

	// ── 2. sender_type ────────────────────────────────────────────────
	st := strings.ToLower(strings.TrimSpace(event.SenderType))
	switch {
	case st == "":
		event.SenderType = "unknown"
		markChange(&changes, "sender_type", "empty_to_unknown")
	case func() bool { _, ok := inboundSenderTypeWhitelist[st]; return !ok }():
		event.SenderType = "unknown"
		markChange(&changes, "sender_type", "invalid_to_unknown:"+st)
	case st != event.SenderType:
		event.SenderType = st
		markChange(&changes, "sender_type", "normalized_case")
	}
	// Extra 里可能另存了一份 sender_type（桥接 ToEvent 会写），同步避免两份不一致
	if v, ok := event.Extra["sender_type"].(string); ok && v != event.SenderType {
		event.Extra["sender_type"] = event.SenderType
		markChange(&changes, "extra.sender_type", "synced")
	}

	// ── 3. occurred_at ← timestamp ────────────────────────────────────
	if event.OccurredAt.IsZero() && !event.Timestamp.IsZero() {
		event.OccurredAt = event.Timestamp
		markChange(&changes, "occurred_at", "from_timestamp")
	}

	if len(changes) > 0 {
		event.Extra["normalized"] = changes
	}
}

// defaultAccountNamespace 按渠道推导 account_id 的默认命名空间。
// 返回空串表示「不知道」，调用方保持原值不动（不猜）。
func defaultAccountNamespace(channel string) string {
	c := strings.ToLower(strings.TrimSpace(channel))
	if c == "" {
		return ""
	}
	if _, ok := platformAccountChannels[c]; ok {
		return AccountNamespacePlatform
	}
	// 桥接族 + SageX(qq/personal_wx) + web_embed 一律是渠道账号目录
	return AccountNamespaceChannel
}

// markChange 惰性初始化 changes 并记录一处改动。
func markChange(changes *map[string]string, field, action string) {
	if *changes == nil {
		*changes = map[string]string{}
	}
	(*changes)[field] = action
}
