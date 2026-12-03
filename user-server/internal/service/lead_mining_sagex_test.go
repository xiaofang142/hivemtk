package service

import (
	"testing"
)

func TestSageXNotificationArrays_PreserveSourceIdentityAndProvenance(t *testing.T) {
	notification := SageXNotificationUpload{
		EventID: "e1", ParseStatus: "ok",
		Messages: []SageXStyleMessage{
			{Text: "甲：我要买", Timestamp: 1000, SenderKey: "member-a", SenderName: "甲"},
			{Text: "历史消息", Timestamp: 900, SenderKey: "member-b", SenderName: "乙"},
		},
		HistoricMessages: []SageXStyleMessage{
			{Text: "历史消息", Timestamp: 900, SenderKey: "member-b", SenderName: "乙"},
		},
	}
	normalized := NormalizeSageXNotificationMessages(notification)
	if normalized.EventID != "e1" || normalized.CollectionIncomplete || normalized.ParseStatus != "ok" {
		t.Fatalf("完整通知的事件和解析状态应保留，实际 %+v", normalized)
	}
	messages := normalized.Messages
	if len(messages) != 2 {
		t.Fatalf("历史与实时重叠去重后应有2条消息，实际 %+v", messages)
	}
	if messages[0].SourceMessageID == "" || messages[1].SourceMessageID == "" || messages[0].SourceMessageID == messages[1].SourceMessageID || messages[0].SourceMessageID == normalized.EventID {
		t.Fatalf("源消息ID应非空、互不相同且不同于通知ID，实际 %+v", messages)
	}
	if messages[0].Direction != "unknown" || messages[1].Direction != "unknown" {
		t.Fatalf("通知未提供方向依据时不能推断客户或本人，实际 %+v", messages)
	}
	if messages[0].Content != "历史消息" || messages[0].At != 900 || messages[0].MemberID != "member-b" || messages[0].MemberName != "乙" || messages[0].SourceCoverage != "historic" {
		t.Fatalf("历史消息的内容、成员、时间和来源应保留，实际 %+v", messages[0])
	}
	if messages[1].Content != "甲：我要买" || messages[1].At != 1000 || messages[1].MemberID != "member-a" || messages[1].MemberName != "甲" || messages[1].SourceCoverage != "live" {
		t.Fatalf("实时消息的内容、成员、时间和来源应保留，实际 %+v", messages[1])
	}
	again := NormalizeSageXNotificationMessages(notification)
	if len(again.Messages) != 2 || again.Messages[0].SourceMessageID != messages[0].SourceMessageID || again.Messages[1].SourceMessageID != messages[1].SourceMessageID {
		t.Fatalf("同一通知重发应保持源消息ID，实际 %+v", again.Messages)
	}
}
