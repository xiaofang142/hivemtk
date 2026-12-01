package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestPersistBridgeHistory_PreservesNaturalOrderEnvelope(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	occurredAt := time.Now().Add(-2 * time.Hour).Truncate(time.Millisecond)
	ev := &model.MessageEvent{
		Channel: model.ChannelXHS, SenderID: "history-envelope-peer", SenderType: "customer",
		Content: "历史消息应保留原始排序和回复关联", EventID: "hist-envelope-explicit",
		ConversationID: "conv-hist-envelope", ConversationKey: "stable-hist-envelope",
		MsgType: "text", Timestamp: occurredAt.Add(time.Hour), OccurredAt: occurredAt,
		ClientSeq: 42, ReplyToEventID: "hist-envelope-parent", ReplyToSeq: 41,
		Extra: map[string]any{"account_id": "13", "bridge": true},
	}
	if err := svc.PersistBridgeHistory(context.Background(), ev, "inbound"); err != nil {
		t.Fatal(err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OccurredAt == nil || !row.OccurredAt.Equal(occurredAt) {
		t.Errorf("occurred_at = %v, want %v", row.OccurredAt, occurredAt)
	}
	if row.ClientSeq == nil || *row.ClientSeq != ev.ClientSeq {
		t.Errorf("client_seq = %v, want %d", row.ClientSeq, ev.ClientSeq)
	}
	if row.ConversationKey != ev.ConversationKey || row.ReplyToEventID != ev.ReplyToEventID {
		t.Errorf("conversation_key/reply_to_event_id = %q/%q, want %q/%q", row.ConversationKey, row.ReplyToEventID, ev.ConversationKey, ev.ReplyToEventID)
	}
	if row.ReplyToSeq == nil || *row.ReplyToSeq != ev.ReplyToSeq {
		t.Errorf("reply_to_seq = %v, want %d", row.ReplyToSeq, ev.ReplyToSeq)
	}
	if !row.SentAt.Equal(ev.Timestamp) || row.Status != "received" || row.Direction != "inbound" {
		t.Errorf("history delivery semantics changed: sent_at=%v status=%q direction=%q", row.SentAt, row.Status, row.Direction)
	}
}

func TestPersistBridgeHistory_PreservesNormalizedOccurrenceTime(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	timestamp := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	ev := &model.MessageEvent{
		Channel: model.ChannelXHS, SenderID: "history-time-peer", SenderType: "customer",
		Content: "仅提供时间戳的历史消息", EventID: "hist-envelope-timestamp",
		ConversationID: "conv-hist-envelope-timestamp", MsgType: "text", Timestamp: timestamp,
		Extra: map[string]any{"account_id": "13", "bridge": true},
	}
	if err := svc.PersistBridgeHistory(context.Background(), ev, "inbound"); err != nil {
		t.Fatal(err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OccurredAt == nil || !row.OccurredAt.Equal(timestamp) {
		t.Errorf("occurred_at = %v, want normalized timestamp %v", row.OccurredAt, timestamp)
	}
	if row.ClientSeq != nil || row.ReplyToSeq != nil || row.ConversationKey != "" || row.ReplyToEventID != "" {
		t.Errorf("absent optional order/reply metadata must stay absent: %+v", row)
	}
}

func TestPersistBridgeHistory_DoesNotInventOccurrenceTime(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ev := &model.MessageEvent{
		Channel: model.ChannelXHS, SenderID: "history-no-time-peer", SenderType: "customer",
		Content: "未提供发生时间的历史消息", EventID: "hist-envelope-no-time",
		ConversationID: "conv-hist-envelope-no-time", MsgType: "text",
		Extra: map[string]any{"account_id": "13", "bridge": true},
	}
	if err := svc.PersistBridgeHistory(context.Background(), ev, "inbound"); err != nil {
		t.Fatal(err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OccurredAt != nil {
		t.Errorf("occurred_at = %v, want nil when both client timestamps are absent", row.OccurredAt)
	}
}
