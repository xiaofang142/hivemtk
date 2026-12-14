package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func retryableSendErr() error {
	return errors.New("send tg msg: Post https://api.telegram.org/bot:x/sendMessage: dial tcp: connection refused")
}

func nonRetryableSendErr() error {
	return errors.New("send tg msg: Bad Request: status 403 Forbidden: bot is not a member")
}

func TestEnqueueSendRetry_OnlyRetryableEnqueues(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &DelayedOutboundReply{})
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	p := &ParsedPayload{EventID: "evt-retry-1", Sender: "sender-retry"}
	hub := &model.MessageHub{ConversationID: "8608488936"}

	svc.enqueueSendRetry(context.Background(), ChannelTelegram, "5", p, "被断网挡住的回复", hub, nil, retryableSendErr())

	var rec DelayedOutboundReply
	if err := db.Order("id ASC").First(&rec).Error; err != nil {
		t.Fatalf("可重试失败应落一条待重投记录: %v", err)
	}
	if rec.Kind != model.DelayedKindSendRetry {
		t.Errorf("kind = %q, want %q", rec.Kind, model.DelayedKindSendRetry)
	}
	if rec.Status != model.DelayedStatusPending {
		t.Errorf("status = %q, want pending", rec.Status)
	}
	if rec.Attempts != 0 {
		t.Errorf("首次入队 attempts = %d, want 0", rec.Attempts)
	}
	if !strings.Contains(rec.LastError, "connection refused") {
		t.Errorf("last_error 应留下失败原因，got %q", rec.LastError)
	}
	if rec.ConversationID != "8608488936" || rec.Content != "被断网挡住的回复" || rec.AccountID != "5" {
		t.Errorf("字段不符: %+v", rec)
	}
	if d := time.Until(rec.SendAt); d < 50*time.Second || d > 70*time.Second {
		t.Errorf("首次重投应退避约 60s，实际间隔 %s", d)
	}

	var cnt int64
	if err := db.Model(&DelayedOutboundReply{}).Count(&cnt).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if cnt != 1 {
		t.Fatalf("可重试失败应只入队 1 条，got %d", cnt)
	}

	svc.enqueueSendRetry(context.Background(), ChannelTelegram, "5", p, "不该重投的回复", hub, nil, nonRetryableSendErr())
	if err := db.Model(&DelayedOutboundReply{}).Count(&cnt).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if cnt != 1 {
		t.Fatalf("不可重试失败不应入队，实际队列 %d 条", cnt)
	}
}

func TestNextSendRetryAt_BackoffAndQuietHours(t *testing.T) {
	now := time.Date(2026, 9, 19, 15, 0, 0, 0, cstZone)
	cases := []struct {
		attempts int
		want     time.Duration
	}{
		{0, 60 * time.Second},
		{1, 2 * time.Minute},
		{2, 4 * time.Minute},
		{7, 4 * time.Minute},
	}
	for _, c := range cases {
		if got := nextSendRetryAt(now, c.attempts, nil).Sub(now); got != c.want {
			t.Errorf("attempts=%d 退避 = %s, want %s", c.attempts, got, c.want)
		}
	}

	orig := loadAIReplyQuietHoursFn()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	defer func() { storeAIReplyQuietHoursFn(orig) }()

	at := nextSendRetryAt(now, 0, nil)
	if at.In(cstZone).Hour() != aiReplyQuietEndHour || at.In(cstZone).Minute() != 0 {
		t.Errorf("退避点落在免打扰时段时应顺延到 %02d:00，got %s", aiReplyQuietEndHour, at)
	}
}

func TestSendOutbound_RetryableFailureEntersRetryLane(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &DelayedOutboundReply{}, &model.Channel{}, &model.ChannelAccount{})
	svc := NewWebhookService()
	defer svc.Stop(context.Background())
	releaseReplyClaimForTest(t, "evt-retry-live")

	const conv = "8608488941"
	hub := &model.MessageHub{
		MsgID: "mh:in-retry-live", Platform: "telegram", AccountID: "5",
		Direction: "inbound", MsgType: "text", SenderID: "8608488941",
		Content: "在吗", ConversationID: conv, SentAt: time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
	p := &ParsedPayload{EventID: "evt-retry-live", Sender: "8608488941", Content: "在吗", ChatID: conv}

	sent, sendErr := svc.sendOutbound(outboundTestContext(), ChannelTelegram, "5", p, "AI 回复（投递失败）", hub, nil)
	if sent {
		t.Fatal("账号不存在的投递不该判成功")
	}
	if sendErr == nil {
		t.Fatal("sendOutbound 必须把渠道真实错误回传，否则重试通道无从判断")
	}

	var rec DelayedOutboundReply
	if err := db.Where("kind = ?", model.DelayedKindSendRetry).First(&rec).Error; err != nil {
		t.Fatalf("实时失败应转入持久化重试队列: %v", err)
	}
	if rec.ConversationID != conv || rec.Content != "AI 回复（投递失败）" {
		t.Errorf("重投记录内容/会话不符: %+v", rec)
	}

	releaseReplyClaimForTest(t, "evt-retry-ok")
	account := seedCanonicalOutboundAccount(t, db, 1, "douyin", "acct-retry-ok")
	hub2 := &model.MessageHub{
		MsgID: "mh:in-retry-ok", Platform: "douyin", AccountID: account,
		Direction: "inbound", MsgType: "text", SenderID: "cust-retry-ok",
		Content: "在吗", ConversationID: "conv-retry-ok", SentAt: time.Now(),
	}
	if err := db.Create(hub2).Error; err != nil {
		t.Fatalf("seed inbound 2: %v", err)
	}
	p2 := &ParsedPayload{EventID: "evt-retry-ok", Sender: "cust-retry-ok", Content: "在吗", ChatID: "conv-retry-ok"}
	useLegacyBridgeFixture(t)
	bridgeCtx := localBridgeSubmitContext(t, context.Background(), "douyin", account, "text")
	sent2, sendErr2 := svc.sendOutbound(bridgeCtx, ChannelDouyin, account, p2, "AI 回复（成功）", hub2, nil)
	if !sent2 || sendErr2 != nil {
		t.Fatalf("桥接渠道应判成功且无错误，got sent=%v err=%v", sent2, sendErr2)
	}
	var retryCnt int64
	if err := db.Model(&DelayedOutboundReply{}).Where("kind = ?", model.DelayedKindSendRetry).Count(&retryCnt).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if retryCnt != 1 {
		t.Fatalf("成功路径不得入重试队列，实际队列 %d 条", retryCnt)
	}
}

func TestReplayDelayedOutbound_Outcomes(t *testing.T) {
	t.Run("重投仍失败则原地退避改排", func(t *testing.T) {
		fixture := claimDelayedReplyForTest(t, ChannelCustom, model.DelayedKindSendRetry)
		fixture.sender.err, fixture.sender.result = retryableSendErr(), nil
		fixture.service.replayDelayedOutbound(fixture.ctx, fixture.claim)
		got := fixture.storedTask(t)
		if fixture.sender.calls != 1 || got.ClaimToken != "" || got.ClaimedAt != nil || got.LeaseUntil != nil || got.SentAt != nil {
			t.Fatal("重投失败必须只调用一次并释放原租约")
		}
		if got.Status != model.DelayedStatusPending {
			t.Fatalf("可重试失败应回到 pending 等待下一次，got %q", got.Status)
		}
		if got.Attempts != 1 {
			t.Errorf("attempts 应累加为 1，got %d", got.Attempts)
		}
		if !time.Now().Before(got.SendAt) {
			t.Errorf("下一次 send_at 应在未来，got %s", got.SendAt)
		}
		if got.LastError == "" {
			t.Error("last_error 应留下本次失败原因")
		}
		var rows int64
		if err := fixture.database.WithContext(fixture.ctx).Model(&DelayedOutboundReply{}).Where("conversation_id = ?", fixture.claim.ConversationID).Count(&rows).Error; err != nil {
			t.Fatalf("count: %v", err)
		}
		if rows != 1 {
			t.Errorf("重投必须原地改排、不新建行，实际 %d 行", rows)
		}
	})

	t.Run("次数用尽落 failed", func(t *testing.T) {
		fixture := claimDelayedReplyForTest(t, ChannelCustom, model.DelayedKindSendRetry)
		fixture.service.ingressSvc = nil
		db := fixture.database.WithContext(fixture.ctx)
		rec := fixture.claim
		if err := db.Model(rec).Update("attempts", sendRetryMaxAttempts).Error; err != nil {
			t.Fatal(err)
		}
		fixture.service.replayDelayedOutbound(fixture.ctx, rec)
		got := fixture.storedTask(t)
		if got.Status != model.DelayedStatusFailed || got.Attempts != sendRetryMaxAttempts || got.SentAt != nil {
			t.Fatalf("attempts=%d 时应判 failed，got %q", rec.Attempts, got.Status)
		}
		if !strings.Contains(got.LastError, "重投次数用尽") {
			t.Errorf("last_error 应说明放弃原因，got %q", got.LastError)
		}
		var outbound int64
		if err := db.Model(&model.MessageHub{}).Where("conversation_id = ? AND direction = ?", rec.ConversationID, "outbound").
			Count(&outbound).Error; err != nil {
			t.Fatalf("count: %v", err)
		}
		if outbound != 1 || fixture.sender.calls != 0 || readOutboundParityRow(t, db, ChannelCustom, rec.CorrelationID).ID != fixture.outbound.ID {
			t.Errorf("次数用尽后只能保留原出站，实际出站 %d 行，交接 %d 次", outbound, fixture.sender.calls)
		}
	})

	t.Run("会话已被回复则旧出站作废", func(t *testing.T) {
		fixture := claimDelayedReplyForTest(t, ChannelCustom, model.DelayedKindSendRetry)
		db := fixture.database.WithContext(fixture.ctx)
		rec := fixture.claim
		if err := db.Create(&model.MessageHub{
			TenantID: rec.TenantID, MsgID: "mh:human-sup", Platform: rec.Platform, AccountID: rec.AccountID, Direction: "outbound",
			Status: "delivered", MsgType: "text", SenderID: rec.AccountID, ReceiverID: rec.SenderID, Content: "坐席已回复",
			ConversationID: rec.ConversationID, IsGroup: rec.IsGroup, GroupID: rec.GroupID, SentAt: time.Now(),
			Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
		}).Error; err != nil {
			t.Fatalf("seed outbound: %v", err)
		}
		fixture.service.replayDelayedOutbound(fixture.ctx, rec)
		got := fixture.storedTask(t)
		if got.Status != model.DelayedStatusSuperseded || got.SentAt != nil {
			t.Fatalf("会话已被回复时应判 superseded，got %q", got.Status)
		}
		var after int64
		if err := db.Model(&model.MessageHub{}).Where("conversation_id = ? AND content = ?", rec.ConversationID, rec.Content).
			Count(&after).Error; err != nil {
			t.Fatalf("count: %v", err)
		}
		if after != 1 || fixture.sender.calls != 0 || readOutboundParityRow(t, db, ChannelCustom, rec.CorrelationID).ID != fixture.outbound.ID {
			t.Error("已被替代的回复不得新增出站或交接")
		}
	})

	t.Run("免打扰首发保持一次性投递", func(t *testing.T) {
		fixture := claimDelayedReplyForTest(t, ChannelCustom, model.DelayedKindQuietHours)
		fixture.sender.err, fixture.sender.result = retryableSendErr(), nil
		fixture.service.replayDelayedOutbound(fixture.ctx, fixture.claim)
		fixture.service.replayDelayedOutbound(fixture.ctx, fixture.claim)
		got := fixture.storedTask(t)
		if got.Status != model.DelayedStatusFailed || fixture.sender.calls != 1 || got.SentAt != nil {
			t.Fatalf("quiet hours 首发失败应如实收口(failed)，got %q", got.Status)
		}
		if got.LastError == "" {
			t.Error("首发失败必须保留失败原因")
		}
		if got.Attempts != 0 {
			t.Errorf("quiet hours 首发不该占用重试次数，got attempts=%d", got.Attempts)
		}
	})
}
