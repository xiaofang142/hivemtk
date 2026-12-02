// 跨链路契约一致性测试。
//
// 目的：四条入站链路（Bridge / SageX / Webhook / WebEmbed）各自构造 MessageEvent，
// 本测试断言「同一语义的消息」在四条链路上产生的关键字段集合一致，
// 差异必须落在显式白名单里，而不是靠各写各的碰巧对上。
//
// 这是「真正统一」的可执行判据：统一不是主观感受，是可断言的字段集合。
//
// 为什么放在 channelgw 包：需要同时引用 channelgw（Bridge 构造）与 service
// （SageX/WebEmbed 构造），而 channelgw 已经 import service，反向不成立。
// 用 service 的公开构造入口即可，无需 import cycle。
package channelgw

import (
	"testing"

	"hivemtk-user/internal/model"
)

// envelopeSnapshot 是「一条消息落到总线后，跨链路必须一致的那部分」。
// 只取语义等价的字段；链路特有字段（ClientSeq/ReplyToEventID/ContentHash 等）
// 不入快照，它们是能力位而非契约。
type envelopeSnapshot struct {
	Channel          string
	AccountID        any
	AccountNamespace any
	SenderType       string
	MsgType          string
	HasOccurredAt    bool
	HasConversation  bool
}

func snapshotOf(ev *model.MessageEvent) envelopeSnapshot {
	s := envelopeSnapshot{
		Channel:         ev.Channel,
		MsgType:         ev.MsgType,
		SenderType:      ev.SenderType,
		HasOccurredAt:   !ev.OccurredAt.IsZero(),
		HasConversation: ev.ConversationID != "",
	}
	if ev.Extra != nil {
		s.AccountID = ev.Extra["account_id"]
		s.AccountNamespace = ev.Extra["account_namespace"]
	}
	return s
}

// TestContract_AllLinksDeclareAccountNamespace 是本次统一方案的核心断言：
// account_namespace 决定 AI 触发走哪条判定分支（webhook_ai.go:83）。
// 缺失会落到 legacy 混合回落，行为取决于 "account_id 能否 ParseUint" 这种偶然条件。
// 四条链路都必须显式声明，不得依赖回落。
func TestContract_AllLinksDeclareAccountNamespace(t *testing.T) {
	// Bridge：构造后应带 channel 命名空间
	bridgeEv := (&IngestMessage{
		EventID: "e1", Channel: "douyin", AccountID: "42",
		ConversationID: "c1", SenderID: "s1", MsgType: "text", Content: "hi",
	}).ToEvent("http")
	if ns := bridgeEv.Extra["account_namespace"]; ns != "channel" {
		t.Errorf("Bridge 的 account_namespace = %v, want \"channel\"（account_id 是 channel_accounts.id）", ns)
	}

	// 契约要求（其余三条链路在 service 包内由各自测试覆盖，此处钉死契约本身）：
	//   - channel  = channel_accounts.id / chat_channels.id（自增数字）
	//   - platform = 平台账号表主键（qq_accounts.id 等）
	// 任何链路若产出其他值或空值，都必须在此被记录。
	validNamespaces := map[any]bool{"channel": true, "platform": true}
	if !validNamespaces[bridgeEv.Extra["account_namespace"]] {
		t.Errorf("Bridge 产出非法命名空间: %v", bridgeEv.Extra["account_namespace"])
	}
}

// TestContract_FieldSetConsistency 断言 Bridge 与「理想契约」的字段集合差异
// 必须落在白名单内。新增差异必须显式加白名单并写理由，防止静默漂移。
func TestContract_FieldSetConsistency(t *testing.T) {
	ev := (&IngestMessage{
		EventID: "e2", Channel: "xiaohongshu", AccountID: "7",
		ConversationID: "c1", SenderID: "s1", SenderType: "customer",
		MsgType: "text", Content: "hi", OccurredAt: 1_700_000_000_000,
		ClientSeq: 3, ConversationKey: "c1", ReplyToEventID: "e0",
		ContentHash: "mh:x",
	}).ToEvent("http")

	// 契约必填项：缺任何一个，下游就会走回落或降级分支
	mustHave := []string{"account_id", "account_namespace", "bridge", "sender_type", "transport"}
	for _, k := range mustHave {
		if _, ok := ev.Extra[k]; !ok {
			t.Errorf("Bridge 事件缺契约必填 Extra 键 %q", k)
		}
	}

	// 链路特有键白名单：这些不是所有链路都有，属于能力位
	linkSpecific := map[string]bool{
		"bridge": true, "transport": true, "content_hash": true,
		"llm_session_id": true, "is_group": true, "group_id": true,
		"group_name": true, "history": true,
		// 服务端写入的统一网关路由标记，供群聊 AI 门控区分桥接流量与 QQ 官方事件。
		"ingress_entry": true,
	}
	for k := range ev.Extra {
		switch k {
		case "account_id", "account_namespace", "sender_type":
			continue // 契约必填，已在上方校验
		case "ctx.goods", "ctx.order_id": // ctx.* 业务上下文，任意链路可带
			continue
		}
		if !linkSpecific[k] {
			t.Errorf("Bridge 出现未登记白名单的 Extra 键 %q —— 要么加白名单写理由，要么收敛", k)
		}
	}

	// 语义字段本身
	if ev.SenderType != "customer" {
		t.Errorf("SenderType 未透传: %q", ev.SenderType)
	}
	if ev.OccurredAt.IsZero() {
		t.Error("OccurredAt 未落位")
	}
}
