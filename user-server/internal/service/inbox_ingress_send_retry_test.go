package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestRecheck_PendingSendRetrySuppressesRegeneration(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{})
	now := time.Now()
	if err := db.Create(&model.MessageHub{
		MsgID: "in-retry", Platform: "telegram", AccountID: "5",
		Direction: "inbound", MsgType: "text", SenderID: "cust1",
		Content: "帮我查下订单", ConversationID: "conv-retry-lane", SentAt: now.Add(-2 * time.Minute),
	}).Error; err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
	rec := &model.DelayedOutboundReply{
		Platform: "telegram", AccountID: "5", ConversationID: "conv-retry-lane",
		SenderID: "cust1", Content: "已生成但没投出去的回复",
		SendAt: now.Add(60 * time.Second), Status: model.DelayedStatusPending,
		Kind: model.DelayedKindSendRetry,
	}
	if err := db.Create(rec).Error; err != nil {
		t.Fatalf("seed retry row: %v", err)
	}

	mc := cache.NewMemoryCache()
	defer mc.Close()
	svc := NewInboxIngressService()
	svc.cache = mc
	tr := &fakeAITrigger{}
	svc.SetAITrigger(tr)

	svc.RecheckUnrepliedAndTrigger(context.Background(), "conv-retry-lane", "")
	if tr.called != 0 {
		t.Fatalf("重试队列里已有这条回复，recheck 不得再触发一次 AI，实际调用 %d 次", tr.called)
	}

	if err := db.Model(rec).Update("status", model.DelayedStatusSuperseded).Error; err != nil {
		t.Fatalf("force superseded: %v", err)
	}
	svc.RecheckUnrepliedAndTrigger(context.Background(), "conv-retry-lane", "")
	if tr.called != 1 {
		t.Fatalf("重试队列已终结时应恢复补触发，实际调用 %d 次", tr.called)
	}
}
