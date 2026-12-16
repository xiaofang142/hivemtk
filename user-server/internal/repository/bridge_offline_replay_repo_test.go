package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"

	"gorm.io/gorm"
)

func setupOfflineReplayTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, database)
	return database
}

func seedOfflineSendRetry(t *testing.T, database *gorm.DB, accountID, conversationID string, attempts int) uint {
	t.Helper()
	database = database.WithContext(tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID))
	original := &model.MessageHub{
		TenantID: tenant.DefaultTenantID, Platform: "tg", AccountID: accountID, ConversationID: conversationID,
		Direction: "outbound", Status: "pending", MsgType: "text", MsgID: "retry-" + conversationID,
		ReceiverID: "sender-" + conversationID, Content: "合成待重试回复", CreatedAt: time.Now().Add(-30 * time.Second),
	}
	outboundfixture.HumanReply(t, database, original)
	if err := database.Create(original).Error; err != nil {
		t.Fatal(err)
	}
	retry := &model.DelayedOutboundReply{
		TenantID: original.TenantID, Platform: original.Platform, AccountID: accountID, ConversationID: conversationID,
		SenderID: original.ReceiverID, Origin: "human", CorrelationID: original.Extra["correlation_id"].(string),
		HubExtra: original.Extra, Content: original.Content, Kind: model.DelayedKindSendRetry,
		CreatedAt: original.CreatedAt, SendAt: time.Now().Add(-time.Second), Status: model.DelayedStatusPending, Attempts: attempts,
	}
	if err := database.Create(retry).Error; err != nil {
		t.Fatal(err)
	}
	return retry.ID
}

func seedPendingDelayedAt(t *testing.T, database *gorm.DB, accountID, convID string, sendAt time.Time, attempts int) uint {
	t.Helper()
	rec := &model.DelayedOutboundReply{
		Platform:       "tg",
		AccountID:      accountID,
		ConversationID: convID,
		SenderID:       "sender-" + convID,
		Content:        "离线期间积压的 AI 回复",
		SendAt:         sendAt,
		Status:         model.DelayedStatusPending,
		Attempts:       attempts,
	}
	if err := database.WithContext(context.Background()).Create(rec).Error; err != nil {
		t.Fatalf("造延迟出站记录失败: %v", err)
	}
	return rec.ID
}

func seedPendingDelayed(t *testing.T, database *gorm.DB, accountID, convID string) uint {
	t.Helper()
	return seedPendingDelayedAt(t, database, accountID, convID, time.Now().Add(-time.Hour), 0)
}

func readDelayedStatus(t *testing.T, database *gorm.DB, id uint) (string, int) {
	t.Helper()
	var got struct {
		Status   string
		Attempts int
	}
	if err := database.WithContext(context.Background()).Model(&model.DelayedOutboundReply{}).
		Where("id = ?", id).Select("status, attempts").Scan(&got).Error; err != nil {
		t.Fatalf("回读状态失败: %v", err)
	}
	return got.Status, got.Attempts
}

func seedBridgeAccount(t *testing.T, database *gorm.DB, channel, accountID, status string, lastSyncAt *time.Time) {
	t.Helper()
	acc := &model.BridgeAccount{
		Channel:    channel,
		AccountID:  accountID,
		Status:     status,
		LastSyncAt: lastSyncAt,
	}
	if err := database.WithContext(context.Background()).Create(acc).Error; err != nil {
		t.Fatalf("造渠道账号行失败 channel=%s account=%s: %v", channel, accountID, err)
	}
}

func TestListBridgeAccounts_ReadsRealColumns(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeAccount{})
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	now := time.Now()
	stale := now.Add(-time.Hour)
	seedBridgeAccount(t, database, "douyin", "acc-online", "online", &now)
	seedBridgeAccount(t, database, "xiaohongshu", "acc-off", "offline", &stale)
	seedBridgeAccount(t, database, "kuaishou", "acc-sticky", "online", &stale)
	seedBridgeAccount(t, database, "xianyu", "acc-neversync", "online", nil)

	rows, err := repo.ListBridgeAccounts(ctx, 30)
	if err != nil {
		t.Fatalf("读渠道快照失败（R14 复现：SQL 引用的列无人建立）: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("渠道快照=%d 行，want 4：%+v", len(rows), rows)
	}
	byAcc := make(map[string]BridgeChannelRow, len(rows))
	for _, r := range rows {
		byAcc[r.AccountID] = r
	}
	if got := byAcc["acc-sticky"].Reachable; got {
		t.Error("粘住的在线位被判为可达：status='online' 且 last_sync_at 落在窗口外时必须算不可达")
	}
	if got := byAcc["acc-neversync"].Reachable; got {
		t.Error("last_sync_at 为空的账号被判为可达：IS NOT NULL 那一子句失效（窗口判定对无时间戳的行无从起算）")
	}
	online := byAcc["acc-online"]
	if online.Channel != "douyin" || online.Status != "online" {
		t.Errorf("acc-online 快照错：channel=%q status=%q", online.Channel, online.Status)
	}
	if !online.Reachable {
		t.Error("acc-online（刚同步过）被判为不可达 ⇒ 补投门会把可达渠道整轮跳过")
	}
	if got := byAcc["acc-off"].Reachable; got {
		t.Error("acc-off（status=offline）被判为可达 ⇒ grace 窗口开过了显式离线的账号")
	}
	off := byAcc["acc-off"]
	if off.Channel != "xiaohongshu" {
		t.Errorf("acc-off channel=%q want xiaohongshu", off.Channel)
	}
	if off.LastSyncAt == nil {
		t.Fatal("acc-off last_sync_at 为空 ⇒ 报告里的离线时刻无从计算")
	}
	if !off.LastSyncAt.Equal(stale.Truncate(time.Microsecond)) {
		t.Errorf("acc-off last_sync_at=%v，want 造出的离线时刻 %v", off.LastSyncAt, stale)
	}
}

func TestListBridgeAccounts_GraceSecondsIsTheKnob(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeAccount{})
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	ago2min := time.Now().Add(-2 * time.Minute)
	seedBridgeAccount(t, database, "douyin", "acc-2min", "online", &ago2min)

	reachable := func(t *testing.T, grace int) bool {
		t.Helper()
		rows, err := repo.ListBridgeAccounts(ctx, grace)
		if err != nil {
			t.Fatalf("grace=%d 读快照失败: %v", grace, err)
		}
		if len(rows) != 1 {
			t.Fatalf("grace=%d 快照=%d 行，want 1：%+v", grace, len(rows), rows)
		}
		return rows[0].Reachable
	}
	if reachable(t, 30) {
		t.Error("grace=30s 时 2 分钟前的同步仍判可达 ⇒ 传进来的秒数没进 SQL")
	}
	if !reachable(t, 300) {
		t.Error("grace=300s 时 2 分钟前的同步判不可达 ⇒ 放长窗口对读数没有影响")
	}
}

func TestListBridgeAccounts_NoDBGuardReturnsNil(t *testing.T) {
	rows, err := NewBridgeOfflineReplayRepositoryWithDB(nil).ListBridgeAccounts(context.Background(), 30)
	if err != nil || rows != nil {
		t.Errorf("无库守卫失效: rows=%v err=%v", rows, err)
	}
}

func TestOfflineReplayListReadsRealColumns(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	id := seedPendingDelayed(t, database, "acc-list", "conv-list")
	other := seedPendingDelayed(t, database, "acc-other", "conv-other")
	defer func() { _ = other }()

	rows, err := repo.ListPendingDelayedOutbound(ctx, "tg", "acc-list", 10)
	if err != nil {
		t.Fatalf("ListPendingDelayedOutbound: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("只应取到本渠道的 pending 行, got %d", len(rows))
	}
	m := rows[0]
	if m.ID != id || m.ConversationID != "conv-list" || m.Content == "" {
		t.Errorf("行内容异常: %+v", m)
	}
	if m.Attempts != 0 || m.Kind != model.DelayedKindQuietHours {
		t.Errorf("未把真实列读进行里: attempts=%d kind=%q", m.Attempts, m.Kind)
	}
}

func TestOfflineReplayOnlyPicksDueRows(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	dueID := seedPendingDelayedAt(t, database, "acc-due", "conv-due", time.Now().Add(-time.Minute), 0)
	futureID := seedPendingDelayedAt(t, database, "acc-due", "conv-future", time.Now().Add(6*time.Hour), 0)

	rows, err := repo.ListPendingDelayedOutbound(ctx, "tg", "acc-due", 10)
	if err != nil {
		t.Fatalf("ListPendingDelayedOutbound: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != dueID {
		t.Fatalf("只应取到已到期行, got %+v", rows)
	}
	if rows[0].ID == futureID {
		t.Error("未到期的 quiet_hours 行被提前投递")
	}
}

func TestOfflineReplayStatusWritesLandOnTable(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)

	okID := seedOfflineSendRetry(t, database, "acc-ok", "conv-ok", 0)
	okClaim, err := repo.ClaimDelayedOutboundForReplay(ctx, okID, "tg", "acc-ok")
	if err != nil || okClaim == nil {
		t.Fatalf("成功回写前必须取得当前租约: %v", err)
	}
	if err := repo.MarkDelayedOutboundReplayed(ctx, okID, okClaim.ClaimToken); err != nil {
		t.Fatalf("MarkDelayedOutboundReplayed: %v", err)
	}
	if st, _ := readDelayedStatus(t, database, okID); st != model.DelayedStatusSent {
		t.Errorf("重放成功后 status=%q want %q", st, model.DelayedStatusSent)
	}

	badID := seedOfflineSendRetry(t, database, "acc-bad", "conv-bad", 0)
	badClaim, err := repo.ClaimDelayedOutboundForReplay(ctx, badID, "tg", "acc-bad")
	if err != nil || badClaim == nil {
		t.Fatalf("失败改排前必须取得当前租约: %v", err)
	}
	if err := repo.MarkDelayedOutboundReplayFailed(ctx, badID, badClaim.ClaimToken, time.Now().Add(-time.Second), "渠道未就绪"); err != nil {
		t.Fatalf("MarkDelayedOutboundReplayFailed: %v", err)
	}
	st, attempts := readDelayedStatus(t, database, badID)
	if st != model.DelayedStatusPending || attempts != 1 {
		t.Errorf("失败回写后 status=%q attempts=%d want pending/1", st, attempts)
	}
	var lastErr string
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("id = ?", badID).Pluck("last_error", &lastErr).Error; err != nil || lastErr != "渠道未就绪" {
		t.Errorf("失败原因未落库: %q err=%v", lastErr, err)
	}

	rows, err := repo.ListPendingDelayedOutbound(ctx, "tg", "acc-bad", 10)
	if err != nil || len(rows) != 1 {
		t.Errorf("失败行应仍在待发队列, got %d 条 err=%v", len(rows), err)
	}
	if sent, err := repo.ListPendingDelayedOutbound(ctx, "tg", "acc-ok", 10); err != nil || len(sent) != 0 {
		t.Errorf("已成功消息仍可重试: rows=%d err=%v", len(sent), err)
	}
}

func TestOfflineReplayRejectsAlreadyDeliveredOriginal(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	id := seedOfflineSendRetry(t, database, "acc-sent", "conv-sent", 1)
	updated := database.WithContext(ctx).Model(&model.MessageHub{}).Where("account_id = ? AND direction = 'outbound'", "acc-sent").Update("status", "delivered")
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("更新原出站行失败：rows=%d err=%v", updated.RowsAffected, updated.Error)
	}
	claim, err := NewBridgeOfflineReplayRepositoryWithDB(database).ClaimDelayedOutboundForReplay(ctx, id, "tg", "acc-sent")
	if err != nil || claim != nil {
		t.Fatalf("已送达原消息不得再次认领：claim=%v err=%v", claim, err)
	}
	if status, attempts := readDelayedStatus(t, database, id); status != model.DelayedStatusPending || attempts != 1 {
		t.Fatalf("拒绝认领后任务被修改：%s/%d", status, attempts)
	}
}

func TestOfflineReplayClaimPreventsDoubleSend(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)

	id := seedOfflineSendRetry(t, database, "acc-claim", "conv-claim", 0)
	first, err := repo.ClaimDelayedOutboundForReplay(ctx, id, "tg", "acc-claim")
	if err != nil || first == nil {
		t.Fatalf("首次抢占应成功: won=%v err=%v", first, err)
	}
	second, err := repo.ClaimDelayedOutboundForReplay(ctx, id, "tg", "acc-claim")
	if err != nil {
		t.Fatalf("二次抢占查询失败: %v", err)
	}
	if second != nil {
		t.Error("同一行不得被抢占两次（双发入口）")
	}
	if st, _ := readDelayedStatus(t, database, id); st != model.DelayedStatusSending {
		t.Errorf("抢占后 status=%q want %q", st, model.DelayedStatusSending)
	}
}

func TestOfflineReplayAbandonConverges(t *testing.T) {
	database := setupOfflineReplayTestDB(t)
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)

	id := seedOfflineSendRetry(t, database, "acc-ex", "conv-ex", 3)
	claim, err := repo.ClaimDelayedOutboundForReplay(ctx, id, "tg", "acc-ex")
	if err != nil || claim == nil {
		t.Fatalf("终态收口前必须取得当前租约: %v", err)
	}
	if err := repo.MarkDelayedOutboundAbandoned(ctx, id, claim.ClaimToken, "重投次数用尽"); err != nil {
		t.Fatalf("MarkDelayedOutboundAbandoned: %v", err)
	}
	st, attempts := readDelayedStatus(t, database, id)
	if st != model.DelayedStatusFailed {
		t.Errorf("放弃后 status=%q want %q", st, model.DelayedStatusFailed)
	}
	if attempts != 3 {
		t.Errorf("放弃不应改动已投次数: attempts=%d", attempts)
	}
	rows, err := repo.ListPendingDelayedOutbound(ctx, "tg", "acc-ex", 10)
	if err != nil || len(rows) != 0 {
		t.Errorf("终态行不得再被回扫取到, got %d 条 err=%v", len(rows), err)
	}
	var lastErr string
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("id = ?", id).Pluck("last_error", &lastErr).Error; err != nil || lastErr != "重投次数用尽" {
		t.Errorf("放弃原因未落库: %q err=%v", lastErr, err)
	}
}
