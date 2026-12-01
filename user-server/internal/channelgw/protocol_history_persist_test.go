package channelgw

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestHistoryToEvent_PersistedOccurrenceMatchesSource(t *testing.T) {
	cases := []struct {
		name      string
		timestamp int64
	}{
		{name: "missing"},
		{name: "supplied", timestamp: time.Date(2026, 12, 1, 10, 20, 30, 456000000, time.UTC).UnixMilli()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
			svc := service.NewInboxIngressService()
			event := HistoryToEvent(&IngestMessage{
				Channel: model.ChannelXHS, AccountID: "13", ConversationID: "converted-history-" + tc.name,
				Timestamp: time.Now().UnixMilli(), OccurredAt: time.Now().Add(-time.Hour).UnixMilli(),
			}, &HistoryItem{
				EventID: "converted-history-" + tc.name, SenderID: "history-customer", SenderType: "customer",
				Content: "经网关转换的历史消息", MsgType: "text", Timestamp: tc.timestamp,
			})
			before := time.Now().Add(-time.Second)
			if err := svc.PersistBridgeHistory(context.Background(), event, "inbound"); err != nil {
				t.Fatalf("历史持久化失败：%v", err)
			}
			var row model.MessageHub
			if err := db.Where("msg_id = ?", event.EventID).First(&row).Error; err != nil {
				t.Fatalf("读取历史记录失败：%v", err)
			}
			if tc.timestamp == 0 {
				if row.OccurredAt != nil {
					t.Fatalf("未知发生时间不得伪造：期望 NULL，实际 %v", row.OccurredAt)
				}
				if row.SentAt.Before(before) || row.SentAt.After(time.Now().Add(time.Second)) {
					t.Fatalf("未知发生时间仍需保留接收时间：实际 %v", row.SentAt)
				}
			} else if row.OccurredAt == nil || row.OccurredAt.UnixMilli() != tc.timestamp {
				t.Fatalf("明确发生时间应原样持久化：期望 %d，实际 %v", tc.timestamp, row.OccurredAt)
			}
			if row.Direction != "inbound" || row.Status != "received" {
				t.Fatalf("历史消息的投递语义不应改变：方向 %q，状态 %q", row.Direction, row.Status)
			}
		})
	}
}
