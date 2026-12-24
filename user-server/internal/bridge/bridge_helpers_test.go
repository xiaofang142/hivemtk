package bridge

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestHistoryItemToEvent(t *testing.T) {
	frameMsg := &HTTPIngestMessage{
		Channel:        "xiaohongshu",
		AccountID:      "acc1",
		ConversationID: "group-1",
		SenderType:     "customer",
		IsGroup:        true,
		GroupID:        "group-1",
		GroupName:      "产品交流群",
	}

	cases := []struct {
		name string
		item *HistoryItem
		want func(*testing.T, *model.MessageEvent)
	}{
		{
			name: "群聊客户轮：sender/群名取 item，覆盖顶层缺省",
			item: &HistoryItem{
				EventID:    "g1",
				SenderType: "customer",
				SenderID:   "group-1",
				SenderName: "张三",
				MsgType:    "text",
				Content:    "有人在吗",
				Timestamp:  1700000000000,
				Direction:  "inbound",
				IsGroup:    true,
				GroupID:    "group-1",
				GroupName:  "产品交流群",
			},
			want: func(t *testing.T, ev *model.MessageEvent) {
				if ev.EventID != "g1" || ev.Content != "有人在吗" || ev.SenderName != "张三" {
					t.Fatalf("轮次字段映射错误: %+v", ev)
				}
				if ev.SessionID != "xiaohongshu:acc1:group-1" {
					t.Fatalf("SessionID 错误: %s", ev.SessionID)
				}
				if !ev.IsGroup || ev.GroupID != "group-1" {
					t.Fatalf("群元数据错误: %+v", ev)
				}
				if ev.Extra["is_group"] != true || ev.Extra["group_id"] != "group-1" || ev.Extra["group_name"] != "产品交流群" {
					t.Fatalf("群 Extra 错误: %+v", ev.Extra)
				}
			},
		},
		{
			name: "1:1 出站轮：receiver_id = 会话 id（聚合到对方）",
			item: &HistoryItem{
				EventID:    "o1",
				SenderType: "agent",
				SenderID:   "acc1",
				MsgType:    "text",
				Content:    "您好，请问有什么可以帮您？",
				Timestamp:  1700000001000,
				Direction:  "outbound",
			},
			want: func(t *testing.T, ev *model.MessageEvent) {
				if ev.ReceiverID != "group-1" {
					t.Fatalf("出站 receiver_id 应为会话 id，实际 %q", ev.ReceiverID)
				}
			},
		},
		{
			name: "item 缺省字段回退顶层 message（direction 空 → inbound，群字段继承）",
			item: &HistoryItem{
				EventID:   "i2",
				MsgType:   "text",
				Content:   "缺省方向",
				Timestamp: 0,
			},
			want: func(t *testing.T, ev *model.MessageEvent) {
				if ev.MsgType != "text" || ev.Content != "缺省方向" {
					t.Fatalf("字段映射错误: %+v", ev)
				}
				if ev.GroupID != "group-1" {
					t.Fatalf("群 id 应继承顶层: %q", ev.GroupID)
				}
				if ev.Extra["group_name"] != "产品交流群" {
					t.Fatalf("群名应继承顶层: %+v", ev.Extra)
				}
				if !ev.Timestamp.IsZero() || !ev.OccurredAt.IsZero() {
					t.Fatalf("缺失历史时间应保持未知，实际 timestamp=%v occurred_at=%v", ev.Timestamp, ev.OccurredAt)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := historyItemToEvent(frameMsg, tc.item)
			tc.want(t, ev)
		})
	}
}

func TestHistoryItemToEvent_ToChannelConversion(t *testing.T) {
	ev := historyItemToEvent(
		&HTTPIngestMessage{Channel: "douyin", AccountID: "a", ConversationID: "c"},
		&HistoryItem{EventID: "x", Content: "hi", Timestamp: time.Now().UnixMilli(), Direction: "inbound"},
	)
	if ev.GroupCode != "sagex" {
		t.Fatalf("渠道应归一为分组编码: %q", ev.GroupCode)
	}
}
