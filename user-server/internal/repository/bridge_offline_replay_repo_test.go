// bridge_offline_replay_repo_test.go 离线回扫对 reach_delayed_outbound 的读写口径。
//
// 建表统一走 model.AutoMigrate（与 v3.26.0 迁移建的列一致），
// 这样"SQL 引用了无人建立的列"会在真库上直接暴露，而不是靠肉眼比对 DDL。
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
	return testutil.NewTestDB(t, &model.DelayedOutboundReply{}, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageBatch{}, &model.ReplyMessageReceipt{})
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

// seedPendingDelayedAt 造一条指定到期时间的 pending 延迟出站，返回其 ID。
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

// seedPendingDelayed 造一条到期的 pending 延迟出站，返回其 ID。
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

// seedBridgeAccount 造一条桥接渠道账号行（R14：检测的数据源就是这张表）。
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

// TestListBridgeAccounts_ReadsRealColumns 渠道快照必须取自 bridge_accounts 的实有列。
//
// 旧实现的两条渠道查询分别引用 bridge_metrics（指标时间序列，没有 platform /
// account_id / updated_at）与 bridge_accounts.platform（该表的渠道列叫 channel），
// 在真库上必然 42703 ⇒ DetectOfflineChannels 恒报错返回 ⇒ 离线回扫从未投过一条。
//
// reachable 是查询里算出来的表达式，不是表列：它必须与渠道总览的在线计数同一条口径，
// 否则同一份数据会在回扫日志和总览面板上量出两个"在线数"。
func TestListBridgeAccounts_ReadsRealColumns(t *testing.T) {
	database := testutil.NewTestDB(t, &model.BridgeAccount{})
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	now := time.Now()
	stale := now.Add(-time.Hour)
	seedBridgeAccount(t, database, "douyin", "acc-online", "online", &now)
	seedBridgeAccount(t, database, "xiaohongshu", "acc-off", "offline", &stale)
	// 粘住的在线位：status 仍是 online，但早就没同步过了（扩展被杀时就是这一格）。
	seedBridgeAccount(t, database, "kuaishou", "acc-sticky", "online", &stale)
	// 从未同步过（注册了账号但扩展一次也没来过）：没有可比的时间戳，必须算不可达，
	// 否则 now() - NULL 在 SQL 里是 NULL、整条件判为" unknown"，行会被静默漏掉而不是归到离线侧。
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

// TestListBridgeAccounts_GraceSecondsIsTheKnob 窗口参数必须真的参与判定：
// 同一个账号（2 分钟前同步过）在 30s 窗口下不可达、在 300s 窗口下达。
// 传进去不参与 SQL 的话，配置项 bridge/online_grace_window 改了没人受影响。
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

// TestListBridgeAccounts_NoDBGuardReturnsNil 无库时必须返回空快照而非 panic：
// 回扫由 cron 调用，DB 未装配的进程里它应当静默无事可做。
func TestListBridgeAccounts_NoDBGuardReturnsNil(t *testing.T) {
	rows, err := NewBridgeOfflineReplayRepositoryWithDB(nil).ListBridgeAccounts(context.Background(), 30)
	if err != nil || rows != nil {
		t.Errorf("无库守卫失效: rows=%v err=%v", rows, err)
	}
}

// TestOfflineReplayListReadsRealColumns 列表查询必须落在真实列上：
// 引用不存在的列时 gorm 的 SELECT * 不会报错，只会把那几个字段永远留成零值，
// 于是重放带着空 msg_type / 空 event_id 出站，且没有任何报警。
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

// TestOfflineReplayOnlyPicksDueRows 未到期的行不得被离线回扫提前投递。
//
// quiet_hours 行的 send_at 就是"次日窗口开放"的时刻；回扫不看 send_at 等于
// 在客户免打扰时段把这条回复推出去，把窗口语义整个抹掉。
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

// TestOfflineReplayStatusWritesLandOnTable 重放收口必须真的改到行上。
//
// 旧实现的两条 UPDATE 写的是 retry_count / replayed_at —— 表和模型里都没有这两列，
// 在 Postgres 上直接 42703，而调用方用 `_ =` 吞掉错误：行永远停在 pending，
// 这条链路每 5 分钟把同一条消息重投一次。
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
	// 显式模拟退避到期，只测试下一轮可读取，不缩短生产退避。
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

	// 3) 只有成功路径该被摘出 pending：失败行仍会被下一轮取到（且只多算一次 attempts）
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

// TestOfflineReplayClaimPreventsDoubleSend 抢占必须是原子的：
// 离线回扫与 H-3 主链路 drain 同一张表的 pending 行，若两边都直接投递，
// 同一份内容会在一次周期里发给客户两次。只有把 pending→sending 的更新当入场券才安全。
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

// TestOfflineReplayAbandonConverges 重投次数用尽的行必须收口到终态 failed，
// 否则一条永远投不出的行会以 5 分钟一次的节奏永久占用回扫。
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
