package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestDelayedOutboundLease_CreationUsesDatabaseTime(t *testing.T) {
	for _, kind := range []string{model.DelayedKindSendRetry, model.DelayedKindQuietHours} {
		t.Run(kind, func(t *testing.T) {
			db := quietHoursReplayDB(t)
			ctx := tenant.OnlyTenant(context.Background(), 18)
			task := model.DelayedOutboundReply{
				TenantID: 18, Platform: "telegram", AccountID: "5", ConversationID: "creation-clock",
				SenderID: "customer", CorrelationID: "creation-" + kind, Content: "合成回复", Kind: kind,
				SendAt: time.Now().Add(-time.Minute), Status: model.DelayedStatusPending,
				HubExtra: model.JSONMap{"quiet_hours_hold": kind == model.DelayedKindQuietHours},
			}
			canonical := seedQuietHoursReplySource(t, db, &task, time.Minute)
			repo := NewDelayedOutboundRepository(db.Session(&gorm.Session{NowFunc: func() time.Time { return time.Now().Add(time.Hour) }}))
			var err error
			if kind == model.DelayedKindQuietHours {
				err = repo.StageQuietHoursReply(ctx, canonical.ID, &task)
			} else {
				err = repo.CreatePending(ctx, &task)
			}
			if err != nil {
				t.Fatal(err)
			}
			var eligible int64
			if err := db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("id = ? AND created_at = ? AND created_at <= clock_timestamp()", task.ID, task.CreatedAt).Count(&eligible).Error; err != nil || eligible != 1 || task.CreatedAt.IsZero() {
				t.Fatalf("新任务创建时间必须立即有效，匹配 %d 行，错误 %v", eligible, err)
			}
		})
	}
}

func TestDelayedOutboundLease_ImmediateConfirmation(t *testing.T) {
	for _, method := range []string{"ClaimForReplay", "PickDueForUpdate", "ClaimDueByIDs"} {
		t.Run(method, func(t *testing.T) {
			ctx := tenant.OnlyTenant(context.Background(), 18)
			tx := quietHoursReplayDB(t).WithContext(ctx).Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			repo := NewDelayedOutboundRepository(tx)
			task := model.DelayedOutboundReply{
				TenantID: 18, Platform: "telegram", AccountID: "5", ConversationID: "lease-clock",
				SenderID: "customer", CorrelationID: "lease-" + method, Content: "合成回复", Kind: model.DelayedKindSendRetry,
				CreatedAt: time.Now().Add(-time.Minute), SendAt: time.Now().Add(-time.Second), Status: model.DelayedStatusPending,
			}
			seedQuietHoursReplySource(t, tx, &task, time.Minute)
			if err := repo.CreatePending(ctx, &task); err != nil {
				t.Fatal(err)
			}
			if err := tx.Exec(`ALTER TABLE reach_delayed_outbound ADD CONSTRAINT lease_issued_during_claim CHECK (claimed_at IS NULL OR claimed_at BETWEEN statement_timestamp() AND clock_timestamp()) NOT VALID`).Error; err != nil {
				t.Fatal(err)
			}
			var claims []model.DelayedOutboundReply
			var err error
			switch method {
			case "ClaimForReplay":
				var claim *model.DelayedOutboundReply
				claim, err = repo.ClaimForReplay(ctx, task.ID, task.Platform, task.AccountID)
				if claim != nil {
					claims = append(claims, *claim)
				}
			case "PickDueForUpdate":
				claims, err = repo.PickDueForUpdate(ctx, time.Now(), 1)
			case "ClaimDueByIDs":
				claims, err = repo.ClaimDueByIDs(ctx, []uint{task.ID}, time.Now())
			}
			if err != nil || len(claims) != 1 {
				t.Fatalf("认领 %d 条，错误 %v", len(claims), err)
			}
			claim := &claims[0]
			current, err := repo.ConfirmReplayLease(ctx, claim, time.Now())
			if err != nil || current == nil || current.ID != task.ID || current.ClaimToken != claim.ClaimToken || current.ClaimedAt == nil || current.LeaseUntil == nil || current.ClaimedAt.Before(current.CreatedAt) || current.LeaseUntil.Sub(*current.ClaimedAt) != DelayedOutboundLease {
				t.Fatalf("新签发的完整租约应立即可确认，错误 %v", err)
			}
		})
	}
}

func TestDelayedOutboundLease_ClaimAndFence(t *testing.T) {
	db := quietHoursReplayDB(t)
	repo := NewDelayedOutboundRepository(db)
	ctx := tenant.OnlyTenant(context.Background(), 18)
	now := time.Now()

	rec := &model.DelayedOutboundReply{
		Platform: "telegram", AccountID: "5", ConversationID: "conv-lease-1",
		SenderID: "cust1", Content: "回复内容", SendAt: now.Add(-time.Minute),
		TenantID: 18, CorrelationID: "lease-fence", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending,
	}
	seedQuietHoursReplySource(t, db, rec, time.Minute)
	if err := repo.CreatePending(ctx, rec); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	picked, err := repo.PickDueForUpdate(ctx, now, 10)
	if err != nil {
		t.Fatalf("pick: %v", err)
	}
	if len(picked) != 1 {
		t.Fatalf("expect 1 picked, got %d", len(picked))
	}
	token := picked[0].ClaimToken
	if token == "" {
		t.Fatal("抢占未签发 claim_token（旧 worker 回写将无栅栏可拒）")
	}
	if picked[0].LeaseUntil == nil || !picked[0].LeaseUntil.After(now) {
		t.Fatalf("lease_until = %v, want future", picked[0].LeaseUntil)
	}

	if err := repo.MarkSent(ctx, rec.ID, "stale-token", now); err == nil {
		t.Fatal("旧 token 回写 sent 应被拒绝（EnsureAffected 0 行报错），实际成功")
	}
	var after model.DelayedOutboundReply
	if err := db.First(&after, rec.ID).Error; err != nil {
		t.Fatalf("read back: %v", err)
	}
	if after.Status != model.DelayedStatusSending {
		t.Fatalf("旧 token 回写后 status = %q, want sending（状态不得被旧 worker 改写）", after.Status)
	}

	if err := repo.MarkSent(ctx, rec.ID, token, now); err != nil {
		t.Fatalf("正确 token 回写 MarkSent: %v", err)
	}
	if err := db.First(&after, rec.ID).Error; err != nil {
		t.Fatalf("read back: %v", err)
	}
	if after.Status != model.DelayedStatusSent {
		t.Fatalf("正确 token 回写后 status = %q, want sent", after.Status)
	}
}

func TestDelayedOutboundLease_ScheduleRetryClearsLease(t *testing.T) {
	db := quietHoursReplayDB(t)
	repo := NewDelayedOutboundRepository(db)
	ctx := tenant.OnlyTenant(context.Background(), 18)
	now := time.Now()

	rec := &model.DelayedOutboundReply{
		Platform: "telegram", ConversationID: "conv-lease-2", AccountID: "5", SenderID: "cust2",
		TenantID: 18, CorrelationID: "lease-retry", Kind: model.DelayedKindSendRetry,
		Content: "r", SendAt: now.Add(-time.Minute), Status: model.DelayedStatusPending,
	}
	seedQuietHoursReplySource(t, db, rec, time.Minute)
	if err := repo.CreatePending(ctx, rec); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	picked, err := repo.PickDueForUpdate(ctx, now, 10)
	if err != nil || len(picked) != 1 {
		t.Fatalf("pick: %v (%d)", err, len(picked))
	}
	token := picked[0].ClaimToken

	if err := repo.ScheduleRetry(ctx, rec.ID, "stale", now.Add(time.Minute), "e"); err == nil {
		t.Fatal("旧 token ScheduleRetry 应被拒绝")
	}
	if err := repo.ScheduleRetry(ctx, rec.ID, token, now.Add(time.Minute), "tg timeout"); err != nil {
		t.Fatalf("ScheduleRetry: %v", err)
	}
	var after model.DelayedOutboundReply
	if err := db.First(&after, rec.ID).Error; err != nil {
		t.Fatalf("read back: %v", err)
	}
	if after.Status != model.DelayedStatusPending || after.ClaimToken != "" || after.ClaimedAt != nil || after.LeaseUntil != nil {
		t.Fatalf("改排后应回 pending 且清租约，实得 status=%q token=%q lease=%v",
			after.Status, after.ClaimToken, after.LeaseUntil)
	}
	if after.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", after.Attempts)
	}
}

func TestDelayedOutboundLease_RecoverExpiredToUnknown(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DelayedOutboundReply{})
	repo := NewDelayedOutboundRepository(db)
	ctx := context.Background()
	now := time.Now()

	crashed := &model.DelayedOutboundReply{
		Platform: "telegram", ConversationID: "conv-lease-3",
		Content: "r", SendAt: now.Add(-time.Hour), Status: model.DelayedStatusSending,
		ClaimToken: "expired-token",
	}
	lease := now.Add(-time.Minute)
	crashed.LeaseUntil = &lease
	if err := repo.CreatePending(ctx, crashed); err != nil {
		t.Fatalf("seed crashed: %v", err)
	}
	legacy := &model.DelayedOutboundReply{
		Platform: "telegram", ConversationID: "conv-lease-4",
		Content: "r", SendAt: now.Add(-2 * time.Hour), Status: model.DelayedStatusSending,
	}
	if err := repo.CreatePending(ctx, legacy); err != nil {
		t.Fatalf("seed legacy: %v", err)
	}
	active := &model.DelayedOutboundReply{
		Platform: "telegram", ConversationID: "conv-lease-5",
		Content: "r", SendAt: now.Add(-time.Minute), Status: model.DelayedStatusSending,
		ClaimToken: "live-token",
	}
	activeLease := now.Add(time.Minute)
	active.LeaseUntil = &activeLease
	if err := repo.CreatePending(ctx, active); err != nil {
		t.Fatalf("seed active: %v", err)
	}

	expired, err := repo.ListExpiredLeaseSending(ctx, now, 100)
	if err != nil {
		t.Fatalf("ListExpiredLeaseSending: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != crashed.ID {
		t.Fatalf("过期租约行应只有 crashed 一条，实得 %d", len(expired))
	}
	legacyRows, err := repo.ListLegacyStuckSending(ctx, now.Add(-time.Hour), 100)
	if err != nil {
		t.Fatalf("ListLegacyStuckSending: %v", err)
	}
	if len(legacyRows) != 1 || legacyRows[0].ID != legacy.ID {
		t.Fatalf("legacy 悬挂行应只有 legacy 一条，实得 %d", len(legacyRows))
	}

	if err := repo.MarkSendingUnknown(ctx, crashed.ID, crashed.ClaimToken, "租约过期"); err != nil {
		t.Fatalf("MarkSendingUnknown: %v", err)
	}
	if err := repo.MarkSendingUnknown(ctx, legacy.ID, "", "legacy"); err != nil {
		t.Fatalf("MarkSendingUnknown legacy: %v", err)
	}
	after := readReply(t, db, crashed.ID)
	if after.Status != model.DelayedStatusUnknown {
		t.Fatalf("租约过期行应转 unknown，实得 %q", after.Status)
	}
	after = readReply(t, db, active.ID)
	if after.Status != model.DelayedStatusSending {
		t.Fatalf("活跃租约行不得被回收，实得 %q", after.Status)
	}

	if err := repo.ResolveUnknown(ctx, crashed.ID, model.DelayedStatusPending, now, "渠道后台确认未送达"); err != nil {
		t.Fatalf("ResolveUnknown → pending: %v", err)
	}
	after = readReply(t, db, crashed.ID)
	if after.Status != model.DelayedStatusPending {
		t.Fatalf("核对后应回 pending，实得 %q", after.Status)
	}

	if err := repo.ResolveUnknown(ctx, legacy.ID, model.DelayedStatusSent, now, "渠道后台显示已送达"); err != nil {
		t.Fatalf("ResolveUnknown → sent: %v", err)
	}
	after = readReply(t, db, legacy.ID)
	if after.Status != model.DelayedStatusSent || after.SentAt == nil {
		t.Fatalf("核对后应转 sent 且补记时刻，实得 status=%q sent_at=%v", after.Status, after.SentAt)
	}

	if err := repo.ResolveUnknown(ctx, crashed.ID, "deleted", now, ""); err == nil {
		t.Fatal("不支持的核对出口应报错")
	}
}

func readReply(t *testing.T, db *gorm.DB, id uint) model.DelayedOutboundReply {
	t.Helper()
	var rec model.DelayedOutboundReply
	if err := db.First(&rec, id).Error; err != nil {
		t.Fatalf("read back reply %d: %v", id, err)
	}
	return rec
}
