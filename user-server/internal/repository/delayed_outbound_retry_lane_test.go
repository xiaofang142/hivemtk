package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestDelayedOutboundRetryLane(t *testing.T) {
	db := quietHoursReplayDB(t)
	repo := NewDelayedOutboundRepository(db)
	ctx := tenant.OnlyTenant(context.Background(), 18)

	rec := &model.DelayedOutboundReply{
		TenantID: 18, GroupCode: "telegram", AccountID: "5", ConversationID: "conv-retry-1", CorrelationID: "retry-lane",
		SenderID: "cust1", Content: "回复内容", SendAt: time.Now().Add(time.Minute),
		Status: model.DelayedStatusPending, Kind: model.DelayedKindSendRetry,
	}
	seedQuietHoursReplySource(t, db, rec, time.Minute)
	if err := repo.CreatePending(ctx, rec); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if rec.ID == 0 {
		t.Fatal("入队未回写主键")
	}

	pending, err := repo.HasPendingByConversation(ctx, "conv-retry-1")
	if err != nil {
		t.Fatalf("has pending: %v", err)
	}
	if !pending {
		t.Fatal("待发重试必须可查，否则 recheck 会另生成一份回复造成双投")
	}

	picked, err := repo.PickDueForUpdate(ctx, time.Now(), 10)
	if err != nil {
		t.Fatalf("pick early: %v", err)
	}
	if len(picked) != 0 {
		t.Fatalf("未到期不得被抢占，实得 %d 条", len(picked))
	}

	if err := db.Model(&model.DelayedOutboundReply{}).Where("id = ?", rec.ID).
		Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	picked, err = repo.PickDueForUpdate(ctx, time.Now(), 10)
	if err != nil || len(picked) != 1 || picked[0].ClaimToken == "" {
		t.Fatalf("到期认领失败：%v / %d", err, len(picked))
	}
	if err := repo.ScheduleRetry(ctx, rec.ID, picked[0].ClaimToken, time.Now().Add(60*time.Second), "tg send exhausted 3 retries"); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	var after model.DelayedOutboundReply
	if err := db.First(&after, rec.ID).Error; err != nil {
		t.Fatalf("read back: %v", err)
	}
	if after.Status != model.DelayedStatusPending {
		t.Fatalf("改排后应回到 pending 等待下一轮，实得 %q", after.Status)
	}
	if after.Attempts != 1 {
		t.Fatalf("attempts 应递增到 1，实得 %d", after.Attempts)
	}
	if after.LastError != "tg send exhausted 3 retries" {
		t.Fatalf("last_error 未记录: %q", after.LastError)
	}

	if err := db.Model(&model.DelayedOutboundReply{}).Where("id = ?", rec.ID).
		Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	picked, err = repo.PickDueForUpdate(ctx, time.Now(), 10)
	if err != nil || len(picked) != 1 || picked[0].ClaimToken == "" {
		t.Fatalf("改排后重新认领失败：%v / %d", err, len(picked))
	}
	if err := repo.FinishReplay(ctx, rec.ID, picked[0].ClaimToken, model.DelayedStatusSuperseded, time.Now(), "会话已被回复"); err == nil {
		t.Fatal("没有送达记录时不得将任务标为已替代")
	}
	replacement := model.MessageHub{
		TenantID: rec.TenantID, GroupCode: rec.GroupCode, AccountID: rec.AccountID, ConversationID: rec.ConversationID,
		SenderID: rec.AccountID, ReceiverID: rec.SenderID, Direction: "outbound", MsgType: "text", Content: "人工答复",
		MsgID: rec.GroupCode + "-out-replacement", Status: "delivered", SentAt: time.Now(),
		Extra: model.JSONMap{"account_namespace": rec.HubExtra["account_namespace"], "correlation_id": "replacement", "origin": "human"},
	}
	if err := db.WithContext(ctx).Create(&replacement).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishReplay(ctx, rec.ID, picked[0].ClaimToken, model.DelayedStatusSuperseded, time.Now(), "会话已被回复"); err != nil {
		t.Fatalf("finish: %v", err)
	}
	var finished model.DelayedOutboundReply
	if err := db.First(&finished, rec.ID).Error; err != nil || finished.Status != model.DelayedStatusSuperseded || finished.SentAt != nil || finished.LeaseUntil != nil {
		t.Fatalf("被替代应释放租约且没有本次发送时间，状态 %s，错误 %v", finished.Status, err)
	}
	pending, err = repo.HasPendingByConversation(ctx, "conv-retry-1")
	if err != nil {
		t.Fatalf("has pending after finish: %v", err)
	}
	if pending {
		t.Fatal("终态行仍是待发，recheck 会被永久压制")
	}

	if err := db.Model(&model.DelayedOutboundReply{}).Where("id = ?", rec.ID).
		Update("status", model.DelayedStatusSending).Error; err != nil {
		t.Fatalf("force sending: %v", err)
	}
	pending, err = repo.HasPendingByConversation(ctx, "conv-retry-1")
	if err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("sending 悬挂行不应压制 recheck（该轮已无人投递）")
	}
}
