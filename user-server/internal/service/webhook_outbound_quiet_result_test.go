package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestSendRetry_OnlyConfirmedHandoffIsSent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		missingKind bool
		failure     error
		result      *OutboundResult
		calls       int
		duplicate   bool
		staleToken  bool
		want        string
		attempts    int
	}{
		{name: "已入出站队列", calls: 1, want: model.DelayedStatusSent},
		{name: "确定不可达", calls: 1, failure: preSendFailure(ChannelDouyin, CategoryBadRequest, "合成目标不可达"), want: model.DelayedStatusFailed},
		{name: "旧空类别禁止执行", missingKind: true, want: model.DelayedStatusSending},
		{name: "重复认领没有投递事实", duplicate: true, want: model.DelayedStatusUnknown},
		{name: "可重试错误只改排原任务", calls: 1, failure: retryableSendErr(), want: model.DelayedStatusPending, attempts: 1},
		{name: "未知结果不重发", calls: 1, result: &OutboundResult{Unknown: true}, want: model.DelayedStatusUnknown},
		{name: "部分发送不重发", calls: 1, result: &OutboundResult{Partial: true, Receipts: []OutboundArtifactReceipt{{ArtifactID: "text", PlatformMsgID: "first-part", Status: OutboundArtifactSent}}}, want: model.DelayedStatusUnknown},
		{name: "旧租约不能覆盖当前认领", staleToken: true, want: model.DelayedStatusSending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindSendRetry)
			ctx, database, rec := fixture.ctx, fixture.database, fixture.claim
			currentToken := rec.ClaimToken
			if tc.failure != nil {
				fixture.sender.err, fixture.sender.result = tc.failure, nil
			}
			if tc.result != nil {
				fixture.sender.result = tc.result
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
			if got.Attempts != tc.attempts {
				t.Fatalf("重试次数应为 %d，实际 %d", tc.attempts, got.Attempts)
			}
			if (tc.want == model.DelayedStatusFailed || tc.want == model.DelayedStatusUnknown) && got.LastError == "" {
				t.Fatal("非成功结果必须留下可核对原因")
			}
			if tc.want == model.DelayedStatusSending && got.ClaimToken != currentToken {
				t.Fatal("过期worker不得改写当前token或成功时间")
			}
			var retries int64
			if err := database.WithContext(ctx).Model(&DelayedOutboundReply{}).Count(&retries).Error; err != nil {
				t.Fatal(err)
			}
			if retries != 1 {
				t.Fatal("交接或拒绝只能保留同一条重试任务")
			}
			fixture.service.replayDelayedOutbound(ctx, rec)
			if fixture.sender.calls != tc.calls {
				t.Fatal("相同租约再次执行不得重复交接")
			}
		})
	}
}

func TestSendRetry_BridgeClaimsGeneratedSourceWithSeparateFIFOReceipt(t *testing.T) {
	fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindSendRetry)
	task := fixture.claim
	claim := func() []model.MessageHub {
		t.Helper()
		rows, err := fixture.service.messageHubRepo.ClaimPendingOutbound(fixture.ctx, task.GroupCode, task.AccountID, 1, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if len(claim()) != 0 {
		t.Fatal("重试任务结案前不能认领原出站")
	}
	fixture.service.replayDelayedOutbound(fixture.ctx, task)
	stored := fixture.storedTask(t)
	if stored.Status != model.DelayedStatusSent || fixture.sender.calls != 1 {
		t.Fatalf("桥接交接未完成，状态 %s，调用 %d", stored.Status, fixture.sender.calls)
	}
	rows := claim()
	if len(rows) != 1 || rows[0].ID != fixture.outbound.ID || rows[0].Extra["source_message_id"] != "reply-inbound" || rows[0].Status != "inflight" || rows[0].PushAttempts != 1 || quietHoursHeld(&rows[0]) {
		t.Fatalf("重试交接后应只认领当前来源的原出站，取得 %d 条", len(rows))
	}
	if len(claim()) != 0 {
		t.Fatal("有效租约内不能再次认领")
	}
}

func TestQuietReplay_RetiredTaskCannotBeClaimedOrDispatched(t *testing.T) {
	database := delayedReplayTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	original, task := seedRetiredQuietHoursReply(t, database, ctx, ChannelDouyin, "retired-quiet", time.Now().Add(-time.Minute))
	service := newOutboundParityService(t, database)
	sender := &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
	service.senders[ChannelDouyin] = sender
	claims, err := service.delayedRepo.PickDueForUpdate(ctx, time.Now(), 10)
	if err != nil || len(claims) != 0 {
		t.Fatalf("退役静默不得批量认领，数量 %d，错误 %v", len(claims), err)
	}
	claim, err := service.delayedRepo.ClaimForReplay(ctx, task.ID, task.GroupCode, task.AccountID)
	if err != nil || claim != nil {
		t.Fatalf("退役静默不得按行认领，实际 %+v，错误 %v", claim, err)
	}
	service.replayDelayedOutbound(ctx, task)
	stored := readDelayed(t, database, task.ID)
	if sender.calls != 0 || stored.Status != model.DelayedStatusPending || stored.ClaimToken != "" || stored.Attempts != 0 || stored.SentAt != nil || !stored.SendAt.Equal(task.SendAt) {
		t.Fatal("退役静默不得投递、改排、授予租约或伪造成功")
	}
	row := readOutboundParityRow(t, database, ChannelDouyin, task.CorrelationID)
	if row.ID != original.ID || row.Content != original.Content || row.Extra["quiet_hours_hold"] != true || row.Status != OutboundStatusPending || row.PushAttempts != 0 {
		t.Fatal("历史静默负例只能保留原出站，不得解除旧标记或增加投递预算")
	}
	assertDelayedBridgeClaim(t, database, ctx, original, false)
}
