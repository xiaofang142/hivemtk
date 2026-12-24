package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestRecoverStuckDelayedOutbound(t *testing.T) {
	db := delayedReplayTestDB(t)
	svc := newOutboundParityService(t, db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now()
	seedLease := func(conversationID string, until time.Time) *DelayedOutboundReply {
		t.Helper()
		claimedAt := now.Add(-2 * time.Minute)
		task := &DelayedOutboundReply{
			TenantID: tenant.DefaultTenantID, GroupCode: "telegram", AccountID: "lease-account",
			ConversationID: conversationID, CorrelationID: "reply-" + conversationID,
			SenderID: "customer-" + conversationID, Content: "合成待核对回复",
			CreatedAt: now.Add(-4 * time.Minute), SendAt: now.Add(-3 * time.Minute),
			Status: model.DelayedStatusSending, Kind: model.DelayedKindQuietHours,
			ClaimToken: "claim-" + conversationID, ClaimedAt: &claimedAt, LeaseUntil: &until,
			HubExtra: model.JSONMap{"account_namespace": AccountNamespaceChannel, "quiet_hours_hold": true},
		}
		if err := db.WithContext(ctx).Create(task).Error; err != nil {
			t.Fatal(err)
		}
		return task
	}
	expiredReplied := seedLease("conv-recover-replied", now.Add(-time.Minute))
	expiredUnreplied := seedLease("conv-recover-open", now.Add(-time.Minute))
	active := seedLease("conv-recover-active", now.Add(time.Minute))
	seedDeliveredReplayAnswer(t, db, ctx, expiredReplied, expiredReplied.SenderID, now.Add(-30*time.Second))

	legacy := &DelayedOutboundReply{
		TenantID: tenant.DefaultTenantID, GroupCode: "telegram", ConversationID: "conv-recover-legacy",
		SenderID: "cust-legacy", Content: "历史遗留",
		SendAt: now.Add(-2 * time.Hour), Status: model.DelayedStatusSending,
		Kind: model.DelayedKindQuietHours,
	}
	if err := db.WithContext(ctx).Create(legacy).Error; err != nil {
		t.Fatalf("seed legacy: %v", err)
	}

	svc.recoverStuckDelayedOutbound(tenant.WithSystemScope(ctx), now)

	assertStatus := func(task *DelayedOutboundReply, want string) {
		t.Helper()
		got := readDelayed(t, db, task.ID)
		if got.Status != want || got.SentAt != nil || got.Attempts != 0 || got.Content != task.Content {
			t.Fatalf("%s 回收状态 %q，期望 %q，成功时间 %v，次数 %d", task.ConversationID, got.Status, want, got.SentAt, got.Attempts)
		}
		if want == model.DelayedStatusSending {
			if got.LeaseUntil == nil || !got.LeaseUntil.After(now) || got.ClaimToken != task.ClaimToken {
				t.Fatal("活跃租约不得被回收")
			}
		} else if got.LastError == "" || got.LeaseUntil != nil {
			t.Fatalf("%s 回收后应释放租约并记录原因", task.ConversationID)
		}
	}
	assertStatus(expiredReplied, model.DelayedStatusSuperseded)
	assertStatus(expiredUnreplied, model.DelayedStatusUnknown)
	assertStatus(legacy, model.DelayedStatusUnknown)
	assertStatus(active, model.DelayedStatusSending)
}
