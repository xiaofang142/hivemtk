package channelgw

import (
	"testing"
	"time"
)

func TestHistoryToEvent_PreservesMissingOccurrenceTime(t *testing.T) {
	parent := &IngestMessage{
		Channel: "xiaohongshu", AccountID: "13", ConversationID: "history-no-time",
		SenderID: "customer", Timestamp: time.Now().UnixMilli(),
		OccurredAt: time.Now().Add(-time.Hour).UnixMilli(),
	}
	event := HistoryToEvent(parent, &HistoryItem{
		EventID: "history-no-time", SenderID: "customer", SenderType: "customer",
		MsgType: "text", Content: "没有发生时间的历史消息",
	})
	if event == nil {
		t.Fatal("历史转换结果为空")
	}
	if !event.Timestamp.IsZero() || !event.OccurredAt.IsZero() {
		t.Fatalf("缺失的历史发生时间应保持零值：实际时间戳 %v，发生时间 %v", event.Timestamp, event.OccurredAt)
	}
}

func TestHistoryToEvent_PreservesSuppliedOccurrenceTime(t *testing.T) {
	want := time.Date(2026, 12, 1, 10, 20, 30, 456000000, time.UTC)
	event := HistoryToEvent(&IngestMessage{
		Channel: "xiaohongshu", AccountID: "13", ConversationID: "history-with-time",
		Timestamp: want.Add(time.Hour).UnixMilli(),
	}, &HistoryItem{
		EventID: "history-with-time", SenderID: "customer", SenderType: "customer",
		Timestamp: want.UnixMilli(), MsgType: "text", Content: "有明确发生时间的历史消息",
	})
	if event == nil || !event.Timestamp.Equal(want) {
		t.Fatalf("历史发生时间应取自本条消息：期望 %v，实际 %+v", want, event)
	}
}
