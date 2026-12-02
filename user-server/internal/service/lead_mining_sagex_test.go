package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestP1SageXNormalizedArrayEvents(t *testing.T) {
	inst := &model.SageXInstallation{ID: 3, TenantID: 1, AccountID: "acc"}
	primary := &model.MessageEvent{
		EventID: "sagex:inst:e1", SessionID: "s1", Channel: "qq", Content: "通知正文",
		ConversationID: "conv", SenderID: "group", Timestamp: time.UnixMilli(1000), Extra: map[string]any{},
	}
	ev := &SageXEventItem{
		EventID:     "e1",
		ParseStatus: "ok",
		RawNotification: SageXRawNotification{
			Messages: []SageXStyleMessage{
				{Text: "甲：我要买", Timestamp: 1000, SenderKey: "member-a", SenderName: "甲"},
				{Text: "通知正文", Timestamp: 1000, SenderKey: "member-a"},
			},
			HistoricMessages: []SageXStyleMessage{
				{Text: "历史消息", Timestamp: 900, SenderKey: "member-b", SenderName: "乙"},
			},
		},
	}
	svc := &SageXUploadService{}
	events := svc.buildNormalizedMessageEvents(inst, "inst", "batch", "qq", ev, primary)
	if len(events) != 2 {
		t.Fatalf("应生成 2 条规范消息，实际 %d", len(events))
	}
	if events[0].EventID == events[1].EventID || events[0].EventID == primary.EventID {
		t.Fatal("源消息级 EventID 必须稳定且互不相同")
	}
	if events[0].SenderType != "unknown" || events[1].SenderType != "unknown" {
		t.Fatal("方向未知不得标记为 customer")
	}
	sx0 := events[0].Extra["sagex"].(map[string]any)
	sx1 := events[1].Extra["sagex"].(map[string]any)
	if sx0["source_coverage"] != "historic" || sx1["source_coverage"] != "live" {
		t.Fatalf("覆盖标记错误: %v / %v", sx0["source_coverage"], sx1["source_coverage"])
	}
	again := svc.buildNormalizedMessageEvents(inst, "inst", "batch", "qq", ev, primary)
	if again[0].EventID != events[0].EventID || again[1].EventID != events[1].EventID {
		t.Fatal("重发必须产生同一源消息级 EventID")
	}
}
