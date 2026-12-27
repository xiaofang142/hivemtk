package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const b20dPlatform = "custom"

func seedOutbound(t *testing.T, db *gorm.DB, msgID, convID, status string, attempts int, claimedAgo time.Duration) *model.MessageHub {
	t.Helper()
	var claimedAt *time.Time
	if claimedAgo > 0 {
		c := time.Now().Add(-claimedAgo)
		claimedAt = &c
	}
	row := &model.MessageHub{
		TenantID: 1, GroupCode: b20dPlatform, AccountID: "acc1", ConversationID: convID, MsgID: msgID,
		MsgType: "text", Content: "c-" + msgID, Direction: "outbound", Status: status, ClaimedAt: claimedAt, PushAttempts: attempts,
	}
	seedHumanReplySource(t, db, row)
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("seed %s 失败: %v", msgID, err)
	}
	return row
}

type pushRow struct {
	Status       string
	PushAttempts int
	PushError    string
}

func readPushRow(t *testing.T, db *gorm.DB, msgID string) pushRow {
	t.Helper()
	var got pushRow
	err := db.Model(&model.MessageHub{}).
		Select("status, push_attempts, push_error").
		Where("group_code = ? AND msg_id = ?", b20dPlatform, msgID).
		Take(&got).Error
	if err != nil {
		t.Fatalf("回读 %s 失败: %v", msgID, err)
	}
	return got
}

func assertFinalLeaseCanSettle(t *testing.T, ctx context.Context, repo *MessageHubRepository, claim model.OutboundClaim) {
	t.Helper()
	ids, count, err := repo.AckOutboundDeliveredBatchReturning(ctx, claim.GroupCode, claim.AccountID, []string{claim.MsgID})
	if err != nil || count != 0 || len(ids) != 0 {
		t.Fatalf("旧回执不得直接结算在途消息：n=%d err=%v", count, err)
	}
	if granted, err := repo.CommitOutboundClaim(ctx, claim, time.Now().Add(-time.Hour)); err != nil || !granted {
		t.Fatalf("最后一次有效认领应能提交：granted=%v err=%v", granted, err)
	}
	row, applied, err := repo.AckOutboundClaim(ctx, claim, "delivered", time.Hour)
	if err != nil || !applied || row == nil || row.Status != "delivered" || row.PushAttempts != MaxOutboundPushAttempts {
		t.Fatalf("最后一次有效认领未成功结算：applied=%v err=%v", applied, err)
	}
}

func seedFinalOutboundLease(t *testing.T, database *gorm.DB, messageID string) model.OutboundClaim {
	t.Helper()
	row := seedOutbound(t, database, messageID, "c1", "inflight", MaxOutboundPushAttempts, time.Second)
	return model.OutboundClaim{TenantID: 1, GroupCode: b20dPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: row.MsgID, ClaimedAt: *row.ClaimedAt, PushAttempts: MaxOutboundPushAttempts}
}

func TestClaimPendingOutboundCapsPushAttemptsAndTerminalizes(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	row := seedOutbound(t, db, "m-cap", "c1", "pending", 0, 0)

	claimTimeout := time.Second
	for round := 1; round <= MaxOutboundPushAttempts; round++ {
		if round > 1 {
			if err := db.Exec(`UPDATE message_hub SET claimed_at = now() - interval '1 hour'
				WHERE id = ?`, row.ID).Error; err != nil {
				t.Fatalf("推旧 claimed_at 失败: %v", err)
			}
		}
		rows, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, claimTimeout)
		if err != nil {
			t.Fatalf("第 %d 轮认领失败: %v", round, err)
		}
		if len(rows) != 1 {
			t.Fatalf("第 %d 轮认领到 %d 行 want 1（界内必须照常重投，否则这就是丢消息不是收口）", round, len(rows))
		}
		if got := readPushRow(t, db, row.MsgID).PushAttempts; got != round {
			t.Fatalf("第 %d 轮后 push_attempts=%d want %d：计数没留在行上，上界就没有依据", round, got, round)
		}
	}

	if err := db.Exec(`UPDATE message_hub SET claimed_at = now() - interval '1 hour'
		WHERE id = ?`, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, claimTimeout)
	if err != nil {
		t.Fatalf("到界后认领不应报错: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("到界后仍给出 %d 行（第 %d 次重推）：上界没关住", len(rows), MaxOutboundPushAttempts+1)
	}
	got := readPushRow(t, db, row.MsgID)
	if got.Status != model.BridgeAckStatusFailed {
		t.Fatalf("到界后 status=%q want %q——不是新造一个状态，也不是把它留在 owed 集合里等人手工处理",
			got.Status, model.BridgeAckStatusFailed)
	}
	if got.PushAttempts != MaxOutboundPushAttempts {
		t.Fatalf("push_attempts=%d want %d（终态后不得继续计数）", got.PushAttempts, MaxOutboundPushAttempts)
	}
	if got.PushError == "" {
		t.Fatal("push_error 为空：行落到了终态却没说为什么，读库的人仍要自己猜（per-row 可观测＝这一列）")
	}

	for i := 0; i < 3; i++ {
		if r, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, claimTimeout); err != nil || len(r) != 0 {
			t.Fatalf("终态后被复活：rows=%d err=%v", len(r), err)
		}
	}
}

func TestInflightRecycleKeepsPushAttemptBudget(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	row := seedOutbound(t, db, "m-budget", "c1", "inflight", 5, time.Hour)
	rows, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("回收后应能重新认领，got %d 行", len(rows))
	}
	if got := readPushRow(t, db, row.MsgID).PushAttempts; got != 6 {
		t.Fatalf("push_attempts=%d want 6：回收把已花掉的 %d 次预算抹了回去（等于永远到不了上界）", got, 5)
	}
}

func TestClaimOutboundForPushHonorsCap(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	eligible := seedOutbound(t, db, "m-sse", "c1", "pending", 0, 0)
	capped := seedOutbound(t, db, "m-sse-capped", "c2", "pending", MaxOutboundPushAttempts, 0)

	got, err := repo.ClaimOutboundForPush(ctx, uint64(eligible.ID), time.Second)
	if err != nil || !got {
		t.Fatalf("界内行应认领成功，got=%v err=%v", got, err)
	}
	if a := readPushRow(t, db, eligible.MsgID).PushAttempts; a != 1 {
		t.Errorf("SSE 认领未计数：push_attempts=%d want 1", a)
	}
	got, err = repo.ClaimOutboundForPush(ctx, uint64(capped.ID), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Fatalf("到界行仍被 SSE 即时推送认领：三条取行路径只给一条加界＝换条路径照样永推")
	}
}

func TestFetchOutboundUndeliveredExcludesAndEscalatesExhausted(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	owed := seedOutbound(t, db, "m-owed", "c1", "pending", 0, 0)
	exhausted := seedOutbound(t, db, "m-exhausted", "c2", "inflight", MaxOutboundPushAttempts, time.Hour)
	rows, err := repo.FetchOutboundUndelivered(ctx, b20dPlatform, "acc1", time.Second, 50)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.MsgID] = true
	}
	if seen[exhausted.MsgID] {
		t.Fatal("补拉列表仍列出到界行（SSE 每 30s 就再推它一次，永不停）")
	}
	if !seen[owed.MsgID] {
		t.Fatalf("补拉列表把界内行也丢了：rows=%v", seen)
	}
	if s := readPushRow(t, db, exhausted.MsgID); s.Status != model.BridgeAckStatusFailed {
		t.Fatalf("只走 SSE 的账号里到界行 status=%q want failed——升级动作只挂在轮询路径上，纯 SSE 部署永远等不到那一步", s.Status)
	}
}

func TestPushCapSweepTouchesOnlyOwedOutbound(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)

	in := &model.MessageHub{
		TenantID: 1, GroupCode: b20dPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "m-in",
		MsgType: "text", Content: "in", Direction: "inbound", Status: "pending", PushAttempts: MaxOutboundPushAttempts,
	}
	if err := db.Create(in).Error; err != nil {
		t.Fatal(err)
	}
	delivered := seedOutbound(t, db, "m-done", "c2", model.BridgeAckStatusDelivered, MaxOutboundPushAttempts, 0)

	if _, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, time.Second); err != nil {
		t.Fatal(err)
	}
	if s := readPushRow(t, db, "m-in"); s.Status != "pending" {
		t.Fatalf("入站行被出站收口改动：status=%q（收口的 WHERE 漏了 direction='outbound'）", s.Status)
	}
	if s := readPushRow(t, db, delivered.MsgID); s.Status != model.BridgeAckStatusDelivered {
		t.Fatalf("已交付行被改判成 %q：终态行不得被收口重写（审计事实被覆盖）", s.Status)
	}
	neverSent := seedOutbound(t, db, "m-never", "c9", "pending", MaxOutboundPushAttempts, 0)
	if _, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, time.Second); err != nil {
		t.Fatal(err)
	}
	var stamped model.MessageHub
	if err := db.Select("status, sent_at").First(&stamped, neverSent.ID).Error; err != nil {
		t.Fatalf("回读 m-never 失败: %v", err)
	}
	if stamped.Status != model.BridgeAckStatusFailed {
		t.Fatalf("到界 pending 行 status=%q want failed", stamped.Status)
	}
	if !stamped.SentAt.IsZero() {
		t.Errorf("收口给从未交付的行盖了 sent_at=%v（回显检测会把它当自己发过的内容）", stamped.SentAt)
	}
}

func TestPushCapSweepSparesUnexpiredInflightRow(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	claim := seedFinalOutboundLease(t, db, "m-live-capped")

	if _, err := repo.FetchOutboundUndelivered(ctx, b20dPlatform, "acc1", time.Hour, 50); err != nil {
		t.Fatal(err)
	}
	got := readPushRow(t, db, claim.MsgID)
	if got.Status != "inflight" {
		t.Fatalf("正被桥端持有的到界行 status=%q want inflight：push_attempts 到界只说明「没几次可推了」，"+
			"不说明「这一次没在发」——收口少了「认领已超时」那一半条件", got.Status)
	}
	if got.PushError != "" {
		t.Fatalf("未超时的在途行被写了收口原因 push_error=%q", got.PushError)
	}

	assertFinalLeaseCanSettle(t, ctx, repo, claim)
}

func TestPushCapPollSweepSparesUnexpiredInflightRow(t *testing.T) {
	db := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), 1)
	claim := seedFinalOutboundLease(t, db, "m-poll-live")
	pending := seedOutbound(t, db, "m-poll-pending", "c2", "pending", 0, 0)

	if rows, err := repo.ClaimPendingOutbound(ctx, b20dPlatform, "acc1", 10, time.Hour); err != nil {
		t.Fatal(err)
	} else if len(rows) != 1 || rows[0].MsgID != pending.MsgID {
		t.Fatalf("轮询认领取到 %v want 仅 m-poll-pending（在途行不该被本轮取走，回收窗也还没到）",
			msgIDsOf(rows))
	}
	got := readPushRow(t, db, claim.MsgID)
	if got.Status != "inflight" {
		t.Fatalf("正被桥端持有的到界行 status=%q want inflight：轮询路径的收口把「inflight 且认领已超时」"+
			"放宽成了「任何 inflight」（实参 cutoff 被换成 time.Now() 时红在这一行）", got.Status)
	}
	if got.PushError != "" {
		t.Fatalf("未超时的在途行被写了收口原因 push_error=%q", got.PushError)
	}

	assertFinalLeaseCanSettle(t, ctx, repo, claim)
}

func msgIDsOf(rows []model.MessageHub) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.MsgID)
	}
	return out
}
