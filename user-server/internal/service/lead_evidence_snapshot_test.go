package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestLeadEvidenceSnapshot_ReferenceValidation(t *testing.T) {
	snap := NewLeadEvidenceSnapshot([]model.MessageHub{
		{ID: 1, MsgID: "real-1", SenderID: "甲", SenderName: "甲", Direction: "inbound", Content: "我有货", AccountID: "acc", GroupCode: "telegram", SentAt: timeZero()},
		{ID: 2, MsgID: "real-2", SenderID: "乙", Direction: "outbound", Content: " reply", AccountID: "acc", GroupCode: "telegram", SentAt: timeZero()},
	})
	if len(snap.Messages) != 2 {
		t.Fatalf("快照应保留全部真实消息，实际 %d", len(snap.Messages))
	}
	if !snap.ReferencesValid([]string{"real-1", "real-2"}) {
		t.Fatal("快照内引用应通过")
	}
	if snap.ReferencesValid([]string{"real-1", "fabricated"}) || snap.ReferencesValid([]string{"history_99"}) {
		t.Fatal("伪造/合成 ID 必须被拒绝")
	}
}

func TestLeadEvidenceSnapshot_DedupAndEmpty(t *testing.T) {
	snap := NewLeadEvidenceSnapshot([]model.MessageHub{
		{MsgID: "m1", Content: "甲", SenderID: "甲", Direction: "inbound"},
		{MsgID: "m1", Content: "甲", SenderID: "甲", Direction: "inbound"},
	})
	if len(snap.Messages) != 1 {
		t.Fatalf("重复消息去重后应为 1 条，实际 %d", len(snap.Messages))
	}
	if snap.ReferencesValid(nil) || snap.ReferencesValid([]string{""}) {
		t.Fatal("空引用不得充当精确证据")
	}
}

func timeZero() time.Time { return time.Unix(100, 0) }
