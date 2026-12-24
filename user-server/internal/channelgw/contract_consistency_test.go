package channelgw

import (
	"testing"

	"hivemtk-user/internal/model"
)

type envelopeSnapshot struct {
	GroupCode        string
	AccountID        any
	AccountNamespace any
	SenderType       string
	MsgType          string
	HasOccurredAt    bool
	HasConversation  bool
}

func snapshotOf(ev *model.MessageEvent) envelopeSnapshot {
	s := envelopeSnapshot{
		GroupCode:       ev.GroupCode,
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

func TestContract_AllLinksDeclareAccountNamespace(t *testing.T) {
	bridgeEv := (&IngestMessage{
		EventID: "e1", Channel: "douyin", AccountID: "42",
		ConversationID: "c1", SenderID: "s1", MsgType: "text", Content: "hi",
	}).ToEvent("http")
	if ns := bridgeEv.Extra["account_namespace"]; ns != "channel" {
		t.Errorf("Bridge 的 account_namespace = %v, want \"channel\"（account_id 是 channel_accounts.id）", ns)
	}

	validNamespaces := map[any]bool{"channel": true, "platform": true}
	if !validNamespaces[bridgeEv.Extra["account_namespace"]] {
		t.Errorf("Bridge 产出非法命名空间: %v", bridgeEv.Extra["account_namespace"])
	}
}

func TestContract_FieldSetConsistency(t *testing.T) {
	ev := (&IngestMessage{
		EventID: "e2", Channel: "xiaohongshu", AccountID: "7",
		ConversationID: "c1", SenderID: "s1", SenderType: "customer",
		MsgType: "text", Content: "hi", OccurredAt: 1_700_000_000_000,
		ClientSeq: 3, ConversationKey: "c1", ReplyToEventID: "e0",
		ContentHash: "mh:x",
	}).ToEvent("http")

	mustHave := []string{"account_id", "account_namespace", "bridge", "sender_type", "transport", "ingress_entry"}
	for _, k := range mustHave {
		if _, ok := ev.Extra[k]; !ok {
			t.Errorf("Bridge 事件缺契约必填 Extra 键 %q", k)
		}
	}

	linkSpecific := map[string]bool{
		"bridge": true, "transport": true, "content_hash": true,
		"llm_session_id": true, "is_group": true, "group_id": true,
		"group_name": true, "history": true, "ingress_entry": true,
		"source_channel": true,
	}
	for k := range ev.Extra {
		switch k {
		case "account_id", "account_namespace", "sender_type":
			continue
		case "ctx.goods", "ctx.order_id":
			continue
		}
		if !linkSpecific[k] {
			t.Errorf("Bridge 出现未登记白名单的 Extra 键 %q —— 要么加白名单写理由，要么收敛", k)
		}
	}

	if ev.Extra["ingress_entry"] != "gateway" {
		t.Errorf("Bridge 的 ingress_entry = %v, want gateway", ev.Extra["ingress_entry"])
	}
	if ev.SenderType != "customer" {
		t.Errorf("SenderType 未透传: %q", ev.SenderType)
	}
	if ev.OccurredAt.IsZero() {
		t.Error("OccurredAt 未落位")
	}
}
