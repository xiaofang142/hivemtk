package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// TestContract_FillsAccountNamespace 是四链路统一的契约断言：
// account_namespace 决定 AI 触发走哪条判定分支（webhook_ai.go shouldTriggerAIForUnifiedIngress）。
// 缺失会落到 legacy 混合回落，行为取决于「account_id 能否 ParseUint」这种偶然条件。
func TestContract_FillsAccountNamespace(t *testing.T) {
	cases := []struct {
		name    string
		channel string
		ns      string
		want    string
	}{
		{"桥接渠道缺省补 channel", "douyin", "", AccountNamespaceChannel},
		{"小红书补 channel", "xiaohongshu", "", AccountNamespaceChannel},
		{"web_embed 补 channel", "web_embed", "", AccountNamespaceChannel},
		{"telegram 补 platform", "telegram", "", AccountNamespacePlatform},
		{"qq webhook 补 platform", "qq", "", AccountNamespacePlatform},
		{"显式 channel 不被覆盖", "telegram", "channel", AccountNamespaceChannel},
		{"显式 platform 不被覆盖", "douyin", "platform", AccountNamespacePlatform},
		{"大写与空白归一", "douyin", "  CHANNEL  ", AccountNamespaceChannel},
		{"非法值按渠道重推", "douyin", "bogus", AccountNamespaceChannel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev := &model.MessageEvent{GroupCode: c.channel, Extra: map[string]any{}}
			if c.ns != "" {
				ev.Extra["account_namespace"] = c.ns
			}
			NormalizeInboundContract(ev)
			if got := ev.Extra["account_namespace"]; got != c.want {
				t.Errorf("account_namespace = %v, want %v", got, c.want)
			}
		})
	}
}

// TestContract_UnknownChannelDoesNotGuess 未知渠道不猜命名空间，保持原状。
func TestContract_UnknownChannelDoesNotGuess(t *testing.T) {
	ev := &model.MessageEvent{GroupCode: "", Extra: map[string]any{}}
	NormalizeInboundContract(ev)
	if v, ok := ev.Extra["account_namespace"]; ok {
		t.Errorf("空渠道不该推导命名空间，实际写了 %v", v)
	}
}

// TestContract_SenderTypeValueDomain SenderType 空值/非法值归一为 unknown；
// 合法值原样保留（含 user/customer 两种客户侧写法，不强行合并）。
func TestContract_SenderTypeValueDomain(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "unknown"},
		{"bogus", "unknown"},
		{"customer", "customer"},
		{"user", "user"},
		{"self", "self"},
		{"agent", "agent"},
		{"system", "system"},
		{"ai", "ai"},
		{"CUSTOMER", "customer"},
	}
	for _, c := range cases {
		t.Run("in="+c.in, func(t *testing.T) {
			ev := &model.MessageEvent{GroupCode: "douyin", SenderType: c.in, Extra: map[string]any{}}
			NormalizeInboundContract(ev)
			if ev.SenderType != c.want {
				t.Errorf("SenderType(%q) = %q, want %q", c.in, ev.SenderType, c.want)
			}
		})
	}
}

// TestContract_SyncsExtraSenderType 桥接 ToEvent 会另写 Extra["sender_type"]，
// 两份不一致时下游读哪个都不确定，必须同步。
func TestContract_SyncsExtraSenderType(t *testing.T) {
	ev := &model.MessageEvent{
		GroupCode:  "douyin",
		SenderType: "customer",
		Extra:      map[string]any{"sender_type": "self"},
	}
	NormalizeInboundContract(ev)
	if got := ev.Extra["sender_type"]; got != "customer" {
		t.Errorf("Extra[sender_type] 未同步：%v（应与 event.SenderType 一致）", got)
	}
}

// TestContract_MovesTimestampToOccurredAt 四条链路的 Timestamp 都是「消息发生时间」，
// 搬进 OccurredAt 后 message_hub.occurred_at 才不为 NULL，跨链路按时间对账才成立。
func TestContract_MovesTimestampToOccurredAt(t *testing.T) {
	ts := time.UnixMilli(1_700_000_000_000)
	ev := &model.MessageEvent{GroupCode: "telegram", Timestamp: ts, Extra: map[string]any{}}
	NormalizeInboundContract(ev)
	if ev.OccurredAt.IsZero() {
		t.Fatal("OccurredAt 未从 Timestamp 搬移")
	}
	if !ev.OccurredAt.Equal(ts) {
		t.Errorf("OccurredAt = %v, want %v", ev.OccurredAt, ts)
	}
}

// TestContract_DoesNotFabricateTime 两者都空时保持零值——落库仍标 time_untrusted，
// 把「不知道何时发生」伪装成「现在发生」会让对账彻底失效。
func TestContract_DoesNotFabricateTime(t *testing.T) {
	ev := &model.MessageEvent{GroupCode: "douyin", Extra: map[string]any{}}
	NormalizeInboundContract(ev)
	if !ev.OccurredAt.IsZero() {
		t.Errorf("缺失时间被伪造成 %v", ev.OccurredAt)
	}
	if !ev.Timestamp.IsZero() {
		t.Errorf("Timestamp 被改写为 %v", ev.Timestamp)
	}
}

// TestContract_KeepsExplicitOccurredAt 已有 OccurredAt（客户端冻结时间）不得被 Timestamp 覆盖。
// 两者语义不同：OccurredAt 是「发生当下冻结」，Timestamp 是兜底到达时间。
func TestContract_KeepsExplicitOccurredAt(t *testing.T) {
	occurred := time.UnixMilli(1_700_000_000_000)
	ts := time.UnixMilli(1_700_000_009_000)
	ev := &model.MessageEvent{
		GroupCode:  "xiaohongshu",
		OccurredAt: occurred,
		Timestamp:  ts,
		Extra:      map[string]any{},
	}
	NormalizeInboundContract(ev)
	if !ev.OccurredAt.Equal(occurred) {
		t.Errorf("OccurredAt 被 Timestamp 覆盖：%v, want %v", ev.OccurredAt, occurred)
	}
}

// TestContract_RecordsChangesForAudit 所有改动都写进 Extra["normalized"]，运维可对账。
func TestContract_RecordsChangesForAudit(t *testing.T) {
	ev := &model.MessageEvent{
		GroupCode: "telegram",
		Timestamp: time.UnixMilli(1_700_000_000_000),
		Extra:     map[string]any{},
	}
	NormalizeInboundContract(ev)
	changes, ok := ev.Extra["normalized"].(map[string]string)
	if !ok {
		t.Fatal("未记录 Extra[normalized]")
	}
	for _, f := range []string{"account_namespace", "sender_type", "occurred_at"} {
		if _, ok := changes[f]; !ok {
			t.Errorf("normalized 未记录字段 %q", f)
		}
	}
}

// TestContract_Idempotent 重复调用结果一致——NormalizeEvent 可能在单条与批量路径各走一次。
func TestContract_Idempotent(t *testing.T) {
	ev := &model.MessageEvent{
		GroupCode: "telegram",
		Timestamp: time.UnixMilli(1_700_000_000_000),
		Extra:     map[string]any{},
	}
	NormalizeInboundContract(ev)
	ns1 := ev.Extra["account_namespace"]
	sender1 := ev.SenderType
	occurred1 := ev.OccurredAt

	NormalizeInboundContract(ev)
	if ev.Extra["account_namespace"] != ns1 || ev.SenderType != sender1 || !ev.OccurredAt.Equal(occurred1) {
		t.Error("二次归一改动了已有值，非幂等")
	}
}
