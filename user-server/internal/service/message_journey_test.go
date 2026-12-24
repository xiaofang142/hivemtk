package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// 四链路「消息旅程」契约测试。
//
// 不连数据库：只验证「一条消息从任一链路进入收件箱之前，字段契约是否已收敛」。
// 这是四渠道统一的第一段旅程——若这里不成立，后面的幂等/落库/AI 触发都建立在
// 各链路自说自话的字段上。
//
// 四条链路的差异只在「凭证怎么传」：
//   Bridge   → X-Channel-Identify-Code 头
//   SageX    → 请求体 identify_code
//   Webhook  → query identify_code
//   WebEmbed → widget 配置里的 identifyCode
// 进入 MessageEvent 之后必须完全同构。

// fourChannelJourney 构造四条链路的典型事件，模拟各链路构造时的实际写法。
//
// 刻意保留各链路的「历史差异」：
//   - SageX 上报的 SenderType 是硬编码 "customer"，Timestamp 用 captured_at
//   - Webhook 的 channel 可能是平台别名（tg / wx）
//   - WebEmbed 的 SenderType 是 "user"，OccurredAt 由客户端冻结
//   - Bridge 的 Extra 里另存一份 sender_type
func fourChannelJourney() []struct {
	name  string
	event *model.MessageEvent
	want  string // 期望收敛后的 account_namespace
} {
	ts := time.UnixMilli(1_700_000_000_000)
	return []struct {
		name  string
		event *model.MessageEvent
		want  string
	}{
		{
			name: "Bridge",
			event: &model.MessageEvent{
				EventID:        "bridge-1",
				GroupCode:      "douyin",
				SenderID:       "uid-1",
				SenderType:     "customer",
				Content:        "抖音来的消息",
				ConversationID: "conv-1",
				Timestamp:      ts,
				Extra:          map[string]any{"sender_type": "customer", "account_id": "42"},
			},
			want: AccountNamespaceChannel,
		},
		{
			name: "SageX",
			event: &model.MessageEvent{
				EventID:        "sagex-1",
				GroupCode:      "xiaohongshu",
				SenderID:       "member-1",
				SenderType:     "customer", // 硬编码，上游没给方向依据
				Content:        "小红书来的消息",
				ConversationID: "conv-2",
				Timestamp:      ts, // captured_at 落到 Timestamp
				Extra:          map[string]any{"account_id": "43"},
			},
			want: AccountNamespaceChannel,
		},
		{
			name: "Webhook",
			event: &model.MessageEvent{
				EventID:        "webhook-1",
				GroupCode:      "telegram",
				SenderID:       "tg-uid",
				SenderType:     "", // 平台报文里没有统一词表，解析器没填
				Content:        "电报来的消息",
				ConversationID: "conv-3",
				Timestamp:      ts,
				Extra:          map[string]any{"account_id": "77"},
			},
			want: AccountNamespacePlatform,
		},
		{
			name: "WebEmbed",
			event: &model.MessageEvent{
				EventID:        "embed-1",
				GroupCode:      "web_embed",
				SenderID:       "visitor-1",
				SenderType:     "user",
				Content:        "网页来的消息",
				ConversationID: "conv-4",
				OccurredAt:     ts, // 客户端冻结时间
				Extra:          map[string]any{"account_id": "88"},
			},
			want: AccountNamespaceChannel,
		},
	}
}

// TestMessageJourney_FourChannelsConverge 四条链路经收敛层后字段契约一致。
func TestMessageJourney_FourChannelsConverge(t *testing.T) {
	for _, c := range fourChannelJourney() {
		t.Run(c.name, func(t *testing.T) {
			NormalizeInboundContract(c.event)

			// 1) account_namespace 必须确定
			got, _ := c.event.Extra["account_namespace"].(string)
			if got != c.want {
				t.Errorf("account_namespace = %q, want %q", got, c.want)
			}

			// 2) sender_type 必须落在合法取值域（不再是空串）
			if _, ok := inboundSenderTypeWhitelist[c.event.SenderType]; !ok {
				t.Errorf("SenderType %q 不在合法取值域内", c.event.SenderType)
			}

			// 3) occurred_at 必须非零（跨链路按发生时间排序的前提）
			if c.event.OccurredAt.IsZero() {
				t.Error("OccurredAt 仍为零值，occurred_at 列会写 NULL")
			}

			// 4) Extra 里的 sender_type 与主字段一致
			if v, ok := c.event.Extra["sender_type"].(string); ok && v != c.event.SenderType {
				t.Errorf("Extra[sender_type]=%q 与 SenderType=%q 不一致", v, c.event.SenderType)
			}

			// 5) 改动必须留痕
			if _, ok := c.event.Extra["normalized"]; !ok {
				t.Error("未记录 Extra[normalized]，运维无法对账")
			}
		})
	}
}

// TestMessageJourney_SameDirectionSemantics 四条链路判定方向的口径必须一致：
// 只有 self/agent 是出站，其余（含空值归一后的 unknown）一律入站。
// 这是落库 direction 列的唯一依据，口径不一致会让同一条消息在不同渠道记成不同方向。
func TestMessageJourney_SameDirectionSemantics(t *testing.T) {
	cases := []struct {
		senderType   string
		wantOutbound bool
	}{
		{"self", true},
		{"agent", true},
		{"customer", false},
		{"user", false},
		{"ai", false},
		{"system", false},
		{"", false},      // 空值 → unknown → 入站
		{"bogus", false}, // 非法值 → unknown → 入站
	}
	for _, c := range cases {
		t.Run("sender="+c.senderType, func(t *testing.T) {
			ev := &model.MessageEvent{GroupCode: "douyin", SenderType: c.senderType, Extra: map[string]any{}}
			NormalizeInboundContract(ev)

			// 复刻 persistMessage 的方向判定（inbox_ingress_persist.go）
			gotOutbound := ev.SenderType == "self" || ev.SenderType == "agent"
			if gotOutbound != c.wantOutbound {
				t.Errorf("sender_type=%q 归一后为 %q，方向判定=%v，期望=%v",
					c.senderType, ev.SenderType, gotOutbound, c.wantOutbound)
			}
		})
	}
}

// TestMessageJourney_NoChannelOmitsIdentity 四条链路都不允许「没识别出账号」还继续走：
// account_id 缺省的后果是落进 default 账号，跨渠道串号。
// 收敛层不负责兜这个底（它不查库、不猜），但必须保证不从别的字段凭空造出账号。
func TestMessageJourney_NoChannelOmitsIdentity(t *testing.T) {
	ev := &model.MessageEvent{
		EventID:   "no-account",
		GroupCode: "douyin",
		Content:   "无账号消息",
		Extra:     map[string]any{},
	}
	NormalizeInboundContract(ev)

	if v, ok := ev.Extra["account_id"]; ok && v != "" {
		t.Errorf("收敛层不得凭空生成 account_id，实际写入 %v", v)
	}
	// account_namespace 可以推导（它只表示「该往哪张表找」），不代表账号已确定
	if _, ok := ev.Extra["account_namespace"]; !ok {
		t.Error("account_namespace 应可推导，用于后续判定读哪张账号表")
	}
}
