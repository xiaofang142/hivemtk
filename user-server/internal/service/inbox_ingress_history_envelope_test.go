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
		t.Fatalf("保存历史消息失败：%v", err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatalf("读取历史消息失败：%v", err)
	}
	if row.OccurredAt == nil || !row.OccurredAt.Equal(occurredAt) {
		t.Fatalf("历史发生时间不符：期望 %v，实际 %v", occurredAt, row.OccurredAt)
	}
	if row.ClientSeq == nil || *row.ClientSeq != ev.ClientSeq {
		t.Fatalf("历史客户端序号不符：期望 %d，实际 %v", ev.ClientSeq, row.ClientSeq)
	}
	if row.ConversationKey != ev.ConversationKey || row.ReplyToEventID != ev.ReplyToEventID {
		t.Fatalf("历史会话键与回复关联不符：期望 %q/%q，实际 %q/%q", ev.ConversationKey, ev.ReplyToEventID, row.ConversationKey, row.ReplyToEventID)
	}
	if row.ReplyToSeq == nil || *row.ReplyToSeq != ev.ReplyToSeq {
		t.Fatalf("历史回复序号不符：期望 %d，实际 %v", ev.ReplyToSeq, row.ReplyToSeq)
	}
	if !row.SentAt.Equal(ev.Timestamp) || row.Status != "received" || row.Direction != "inbound" {
		t.Fatalf("历史投递语义改变：期望时间 %v、状态 received、方向 inbound，实际 %v/%q/%q", ev.Timestamp, row.SentAt, row.Status, row.Direction)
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
		t.Fatalf("保存历史消息失败：%v", err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatalf("读取历史消息失败：%v", err)
	}
	if row.OccurredAt == nil || !row.OccurredAt.Equal(timestamp) {
		t.Fatalf("规范化发生时间不符：期望 %v，实际 %v", timestamp, row.OccurredAt)
	}
	if row.ClientSeq != nil || row.ReplyToSeq != nil || row.ConversationKey != "" || row.ReplyToEventID != "" {
		t.Fatalf("缺失的排序或回复字段不得补造：实际记录 %+v", row)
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
		t.Fatalf("保存历史消息失败：%v", err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatalf("读取历史消息失败：%v", err)
	}
	if row.OccurredAt != nil {
		t.Fatalf("未提供时间戳时发生时间应为 NULL：实际 %v", row.OccurredAt)
	}
}
