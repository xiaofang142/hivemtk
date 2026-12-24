package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestFollowFlush_MarkDueByConversation(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repository := NewDelayedOutboundRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 18)
	now := time.Now().Truncate(time.Microsecond)
	future := now.Add(2 * time.Hour)
	for _, testCase := range []struct{ correlation, conversation, kind string }{
		{"retry", "conv-f", model.DelayedKindSendRetry},
		{"hold", "conv-f", model.DelayedKindQuietHours},
		{"other", "conv-other", model.DelayedKindSendRetry},
	} {
		reply := model.DelayedOutboundReply{
			TenantID: 18, GroupCode: "xiaohongshu", AccountID: "acc-f", ConversationID: testCase.conversation,
			Kind: testCase.kind, Status: model.DelayedStatusPending, SendAt: future,
			SenderID: "customer", CorrelationID: testCase.correlation,
			HubExtra: model.JSONMap{"quiet_hours_hold": testCase.kind == model.DelayedKindQuietHours},
		}
		seedQuietHoursReplySource(t, database, &reply, time.Minute)
		if err := database.Create(&reply).Error; err != nil {
			t.Fatal(err)
		}
	}
	count, err := repository.MarkDueByConversation(ctx, "xiaohongshu", "acc-f", "conv-f", now)
	if err != nil || count != 1 {
		t.Fatalf("只应提前当前会话的重试任务，实际 n=%d err=%v", count, err)
	}
	for correlation, want := range map[string]time.Time{"retry": now, "hold": future, "other": future} {
		var stored model.DelayedOutboundReply
		if err := database.Where("tenant_id = ? AND correlation_id = ?", 18, correlation).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if !stored.SendAt.Equal(want) {
			t.Fatalf("%s send_at=%v want=%v", correlation, stored.SendAt, want)
		}
	}
}

func TestFollowFlush_ReviveSendFailedByConversation(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	hub := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 18)
	failed := seedDeliveryBarrierPair(t, ctx, database, 18, "xiaohongshu", "acc-f", "conv-f", "flush-failed", time.Minute, nil, "send_failed", "", "")
	failed.Extra["outbound_protocol"] = 4
	if err := database.Model(&failed).Updates(map[string]any{"extra": failed.Extra, "push_attempts": 7, "push_error": "platform_limit"}).Error; err != nil {
		t.Fatal(err)
	}
	delivered := seedDeliveryBarrierPair(t, ctx, database, 18, "xiaohongshu", "acc-f", "conv-f", "flush-done", time.Minute, nil, "delivered", "", "")
	count, err := hub.ReviveSendFailedByConversation(ctx, "xiaohongshu", "acc-f", "conv-f")
	if err != nil || count != 1 {
		t.Fatalf("应恢复一条未提交的限额失败，实际 n=%d err=%v", count, err)
	}
	var stored model.MessageHub
	if err := database.First(&stored, failed.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "pending" || stored.PushAttempts != 7 || stored.PushError != "" {
		t.Fatalf("恢复须保留已用预算：status=%s attempts=%d error=%q", stored.Status, stored.PushAttempts, stored.PushError)
	}
	if count, err := hub.ReviveSendFailedByConversation(ctx, "xiaohongshu", "acc-f", "conv-f"); err != nil || count != 0 {
		t.Fatalf("重复恢复应无变更：n=%d err=%v", count, err)
	}
	if err := database.First(&delivered, delivered.ID).Error; err != nil || delivered.Status != "delivered" {
		t.Fatalf("已送达行被改写：status=%s err=%v", delivered.Status, err)
	}
}
