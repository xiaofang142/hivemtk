package repository

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestOutboundCommitting_ExpiredBecomesUnknownWithoutRedispatch(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	stale := time.Now().Add(-time.Minute)
	row := model.MessageHub{TenantID: 1, GroupCode: "douyin", AccountID: "42", MsgID: "commit-expired", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "committing", ClaimedAt: &stale, PushAttempts: 1, UpdatedAt: stale}
	seedHumanReplySource(t, database, &row)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repo.ReclaimOutboundSweep(ctx, 30*time.Second, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := database.First(&row, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "unknown" {
		t.Fatalf("提交许可失联必须转unknown，实际 %s", row.Status)
	}
	claimed, err := repo.ClaimPendingOutbound(ctx, "douyin", "42", 10, time.Second)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("未知结果不得再次下发：rows=%d err=%v", len(claimed), err)
	}
	ok, err := repo.ClaimOutboundForPush(ctx, uint64(row.ID), time.Second)
	if err != nil || ok {
		t.Fatalf("未知结果不得再次push：claimed=%v err=%v", ok, err)
	}
}

func TestOutboundCommit_OneWinnerAndFullScopeFence(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: 1, GroupCode: "douyin", AccountID: "42", MsgID: "commit-once", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "inflight", ClaimedAt: &claimed, PushAttempts: 2}
	seedHumanReplySource(t, database, &row)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	claim := model.OutboundClaim{TenantID: 1, GroupCode: row.GroupCode, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed, PushAttempts: 2}
	for _, mutate := range []func(*model.OutboundClaim){
		func(c *model.OutboundClaim) { c.TenantID = 2 },
		func(c *model.OutboundClaim) { c.GroupCode = "telegram" },
		func(c *model.OutboundClaim) { c.AccountID = "43" },
		func(c *model.OutboundClaim) { c.ConversationID = "other" },
		func(c *model.OutboundClaim) { c.PushAttempts = 1 },
		func(c *model.OutboundClaim) { c.ClaimedAt = claimed.Add(-time.Second) },
	} {
		wrong := claim
		mutate(&wrong)
		ok, err := repo.CommitOutboundClaim(ctx, wrong, time.Now().Add(-30*time.Second))
		if err == nil && ok {
			t.Fatalf("错误scope或租约不得获得许可：%+v", wrong)
		}
	}
	var winners atomic.Int32
	var group sync.WaitGroup
	for range 12 {
		group.Add(1)
		go func() {
			defer group.Done()
			ok, err := repo.CommitOutboundClaim(ctx, claim, time.Now().Add(-30*time.Second))
			if err != nil {
				t.Error(err)
			}
			if ok {
				winners.Add(1)
			}
		}()
	}
	group.Wait()
	if winners.Load() != 1 {
		t.Fatalf("并发提交必须且只能许可一次，实际 %d", winners.Load())
	}
	if err := database.First(&row, row.ID).Error; err != nil || row.Status != "committing" {
		t.Fatalf("许可必须持久化committing：status=%s err=%v", row.Status, err)
	}
}

func TestOutboundAckClaim_RejectsStaleCancelledAndUncommittedSuccess(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: 1, GroupCode: "douyin", AccountID: "42", MsgID: "ack-claim", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "inflight", ClaimedAt: &claimed, PushAttempts: 2}
	seedHumanReplySource(t, database, &row)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	claim := model.OutboundClaim{TenantID: 1, GroupCode: row.GroupCode, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed, PushAttempts: 2}
	for _, state := range []string{"inflight", "pending", "cancelled", "unknown"} {
		if err := database.Model(&row).Update("status", state).Error; err != nil {
			t.Fatal(err)
		}
		_, applied, err := repo.AckOutboundClaim(ctx, claim, "delivered", 30*time.Second)
		if err != nil || applied {
			t.Fatalf("%s不得被成功ACK覆盖：applied=%v err=%v", state, applied, err)
		}
	}
	if err := database.Model(&row).Update("status", "committing").Error; err != nil {
		t.Fatal(err)
	}
	stale := claim
	stale.PushAttempts--
	if _, applied, err := repo.AckOutboundClaim(ctx, stale, "delivered", 30*time.Second); err != nil || applied {
		t.Fatalf("旧attempt不得确认当前许可：applied=%v err=%v", applied, err)
	}
	if _, applied, err := repo.AckOutboundClaim(ctx, claim, "delivered", 30*time.Second); err != nil || !applied {
		t.Fatalf("当前提交许可应成功确认：applied=%v err=%v", applied, err)
	}
	if _, applied, err := repo.AckOutboundClaim(ctx, claim, "delivered", 30*time.Second); err != nil || applied {
		t.Fatalf("重复ACK不得再次翻转：applied=%v err=%v", applied, err)
	}
}

func TestOutboundClaim_LegacyAckCannotBypassCommit(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	row := model.MessageHub{TenantID: 1, GroupCode: "douyin", AccountID: "42", MsgID: "legacy-bypass", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "pending"}
	seedHumanReplySource(t, database, &row)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ClaimPendingOutbound(ctx, "douyin", "42", 1, time.Minute)
	if err != nil || len(rows) != 1 {
		t.Fatalf("应认领一条：rows=%v err=%v", rows, err)
	}
	if n, err := repo.AckOutboundDeliveredBatch(ctx, "douyin", "42", []string{row.MsgID}); err != nil || n != 0 {
		t.Fatalf("旧无栅栏ACK不得终结新协议租约：n=%d err=%v", n, err)
	}
	if _, n, err := repo.AckOutboundDeliveredBatchReturningWithStatusFenced(ctx, "douyin", "42", row.ConversationID, "delivered", []string{row.MsgID}, map[string]time.Time{row.MsgID: *rows[0].ClaimedAt}); err != nil || n != 0 {
		t.Fatalf("仅时间戳的旧ACK不得绕过提交许可：n=%d err=%v", n, err)
	}
}

func TestOutboundClaim_ReclaimedLeaseRejectsDelayedPermitAndAck(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	repo := NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	claimed := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: 1, GroupCode: "douyin", AccountID: "42", MsgID: "reclaimed-lease", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "inflight", ClaimedAt: &claimed, PushAttempts: 1}
	seedHumanReplySource(t, database, &row)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	old := model.OutboundClaim{TenantID: 1, GroupCode: row.GroupCode, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed, PushAttempts: 1}
	if n, _, _, err := repo.ReclaimOutboundSweep(ctx, 30*time.Second, time.Hour); err != nil || n != 1 {
		t.Fatalf("未提交的过期租约应回收一次：n=%d err=%v", n, err)
	}
	rows, err := repo.ClaimPendingOutbound(ctx, "douyin", "42", 1, 30*time.Second)
	if err != nil || len(rows) != 1 || rows[0].ClaimedAt == nil || rows[0].PushAttempts != 2 {
		t.Fatalf("回收后应轮换租约与attempt：rows=%+v err=%v", rows, err)
	}
	if granted, err := repo.CommitOutboundClaim(ctx, old, time.Now().Add(-30*time.Second)); err != nil || granted {
		t.Fatalf("被接管旧租约不得获得许可：granted=%v err=%v", granted, err)
	}
	for _, status := range []string{"delivered", "failed", "unknown"} {
		if _, applied, err := repo.AckOutboundClaim(ctx, old, status, 30*time.Second); err != nil || applied {
			t.Fatalf("被接管旧租约不得写入%s：applied=%v err=%v", status, applied, err)
		}
	}
	current := old
	current.ClaimedAt = *rows[0].ClaimedAt
	current.PushAttempts = rows[0].PushAttempts
	if granted, err := repo.CommitOutboundClaim(ctx, current, time.Now().Add(-30*time.Second)); err != nil || !granted {
		t.Fatalf("当前接管租约必须仍可获得许可：granted=%v err=%v", granted, err)
	}
	for _, mutate := range []func(*model.OutboundClaim){
		func(c *model.OutboundClaim) { c.TenantID = 2 },
		func(c *model.OutboundClaim) { c.GroupCode = "telegram" },
		func(c *model.OutboundClaim) { c.AccountID = "43" },
		func(c *model.OutboundClaim) { c.ConversationID = "other" },
		func(c *model.OutboundClaim) { c.MsgID = "other" },
		func(c *model.OutboundClaim) { c.ClaimedAt = claimed },
	} {
		wrong := current
		mutate(&wrong)
		if _, applied, err := repo.AckOutboundClaim(ctx, wrong, "delivered", 30*time.Second); err == nil && applied {
			t.Fatalf("错误scope或时间栅栏不得确认当前许可：%+v", wrong)
		}
	}
	if _, applied, err := repo.AckOutboundClaim(ctx, current, "delivered", 30*time.Second); err != nil || !applied {
		t.Fatalf("当前接管许可必须仍可确认：applied=%v err=%v", applied, err)
	}
	if err := database.Model(&row).UpdateColumn("updated_at", claimed).Error; err != nil {
		t.Fatal(err)
	}
	if settled, applied, err := repo.AckOutboundClaim(ctx, current, "delivered", 30*time.Second); err != nil || applied || settled == nil || settled.Status != "delivered" {
		t.Fatalf("终态ACK丢失响应可跨超时重试且不重复变更：row=%+v applied=%v err=%v", settled, applied, err)
	}
}
