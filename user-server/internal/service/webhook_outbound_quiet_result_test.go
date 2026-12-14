package service

import (
	"fmt"
	"testing"
	"time"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/model"
)

func TestQuietReplay_OnlyConfirmedHandoffIsSent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		missingKind bool
		failure     error
		calls       int
		duplicate   bool
		staleToken  bool
		want        string
	}{
		{name: "已入出站队列", calls: 1, want: model.DelayedStatusSent},
		{name: "确定不可达", calls: 1, failure: preSendFailure(ChannelDouyin, CategoryBadRequest, "合成目标不可达"), want: model.DelayedStatusFailed},
		{name: "旧空类别禁止执行", missingKind: true, want: model.DelayedStatusSending},
		{name: "重复认领没有投递事实", duplicate: true, want: model.DelayedStatusUnknown},
		{name: "可重试错误也不增加首发重投", calls: 1, failure: retryableSendErr(), want: model.DelayedStatusFailed},
		{name: "旧租约不能覆盖当前认领", staleToken: true, want: model.DelayedStatusSending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindQuietHours)
			ctx, database, rec := fixture.ctx, fixture.database, fixture.claim
			currentToken := rec.ClaimToken
			if tc.failure != nil {
				fixture.sender.err, fixture.sender.result = tc.failure, nil
			}
			if tc.staleToken {
				rec.ClaimToken = "obsolete-quiet-token"
			}
			if tc.missingKind {
				if err := database.WithContext(ctx).Model(rec).Update("kind", "").Error; err != nil {
					t.Fatal(err)
				}
				rec.Kind = ""
			}
			eventID := fmt.Sprintf("delayed-%d-%s", rec.ID, rec.ClaimToken)
			if tc.duplicate && !agent_runtime.ClaimReply(eventID) {
				t.Fatal("重复认领前置必须成立")
			}
			fixture.service.replayDelayedOutbound(ctx, rec)
			got := fixture.storedTask(t)
			if fixture.sender.calls != tc.calls || (got.SentAt != nil) != (tc.want == model.DelayedStatusSent) {
				t.Fatalf("交接调用 %d，期望 %d，成功时间 %v", fixture.sender.calls, tc.calls, got.SentAt)
			}
			if got.Status != tc.want {
				t.Fatalf("没有成功事实不能标已发送：得到%s，期望%s", got.Status, tc.want)
			}
			if got.Attempts != 0 {
				t.Fatal("夜间一次首发不能增加自动重试预算")
			}
			if (tc.want == model.DelayedStatusFailed || tc.want == model.DelayedStatusUnknown) && got.LastError == "" {
				t.Fatal("非成功结果必须留下可核对原因")
			}
			if tc.want == model.DelayedStatusSending && got.ClaimToken != currentToken {
				t.Fatal("过期worker不得改写当前token或成功时间")
			}
			var retries int64
			if err := database.WithContext(ctx).Model(&DelayedOutboundReply{}).Where("kind = ?", model.DelayedKindSendRetry).Count(&retries).Error; err != nil {
				t.Fatal(err)
			}
			if retries != 0 {
				t.Fatal("免打扰首发失败或未知不能创建新的自动重投")
			}
		})
	}
}

func TestQuietReplay_BridgeClaimsGeneratedSourceWithSeparateFIFOReceipt(t *testing.T) {
	fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindQuietHours)
	task := fixture.claim
	claim := func() []model.MessageHub {
		t.Helper()
		rows, err := fixture.service.messageHubRepo.ClaimPendingOutbound(fixture.ctx, task.Platform, task.AccountID, 1, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if len(claim()) != 0 {
		t.Fatal("静默任务结案前不能认领原出站")
	}
	fixture.service.replayDelayedOutbound(fixture.ctx, task)
	stored := fixture.storedTask(t)
	if stored.Status != model.DelayedStatusSent || fixture.sender.calls != 1 {
		t.Fatalf("桥接交接未完成，状态 %s，调用 %d", stored.Status, fixture.sender.calls)
	}
	rows := claim()
	if len(rows) != 1 || rows[0].ID != fixture.outbound.ID || rows[0].Extra["source_message_id"] != "reply-inbound" || rows[0].Status != "inflight" || rows[0].PushAttempts != 1 || quietHoursHeld(&rows[0]) {
		t.Fatalf("解除静默后应只认领当前来源的原出站，取得 %d 条", len(rows))
	}
	if len(claim()) != 0 {
		t.Fatal("有效租约内不能再次认领")
	}
}
