package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"

	"gorm.io/gorm"
)

func setupOfflineReplaySvc(t *testing.T) (*BridgeOfflineReplayService, *gorm.DB) {
	t.Helper()
	db := delayedReplayTestDB(t)
	setupBridgeWhitelistForTest(t, "douyin")
	ingress := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ingress.cache = newIsolatedCacheForTest(t)
	prev := GlobalInboxIngressService()
	SetGlobalInboxIngressService(ingress)
	t.Cleanup(func() { SetGlobalInboxIngressService(prev) })
	return NewBridgeOfflineReplayService().WithDB(db), db
}

func seedOfflineAIReplay(t *testing.T, database *gorm.DB, conversationID, content string) (context.Context, *model.MessageHub, *model.DelayedOutboundReply) {
	t.Helper()
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	original, task := seedPendingAIReplay(t, database, ctx, conversationID, content, model.DelayedKindSendRetry, time.Now().Add(-time.Second))
	seedReplayAISession(t, database, ctx, task)
	ctx = localBridgeSubmitContextCustomEdition(t, ctx, task.Platform, task.AccountID, "text")
	return ctx, original, task
}

func seedDelayed(t *testing.T, db *gorm.DB, rec *model.DelayedOutboundReply) uint {
	t.Helper()
	if rec.SendAt.IsZero() {
		rec.SendAt = time.Now().Add(-time.Hour)
	}
	if rec.Status == "" {
		rec.Status = model.DelayedStatusPending
	}
	if rec.TenantID == 0 {
		rec.TenantID = tenant.DefaultTenantID
	}
	if rec.SenderID == "" {
		rec.SenderID = "sender-" + rec.ConversationID
	}
	ctx := tenant.OnlyTenant(context.Background(), rec.TenantID)
	if err := db.WithContext(ctx).Create(rec).Error; err != nil {
		t.Fatalf("造延迟出站记录失败: %v", err)
	}
	seedReplayAISession(t, db, ctx, rec)
	return rec.ID
}

func readDelayed(t *testing.T, db *gorm.DB, id uint) model.DelayedOutboundReply {
	t.Helper()
	var got model.DelayedOutboundReply
	if err := db.WithContext(tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)).Where("id = ?", id).First(&got).Error; err != nil {
		t.Fatalf("回读延迟出站失败: %v", err)
	}
	return got
}

func hubOutbound(t *testing.T, db *gorm.DB, convID string) []model.MessageHub {
	t.Helper()
	var rows []model.MessageHub
	if err := db.WithContext(tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)).
		Where("conversation_id = ? AND direction = ?", convID, "outbound").Find(&rows).Error; err != nil {
		t.Fatalf("查询 message_hub 失败: %v", err)
	}
	return rows
}

func TestOfflineReplayService_DeliversAndCloses(t *testing.T) {
	svc, db := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, db, "conv_ok", "重连后重试的 AI 回复")
	assertDelayedBridgeClaim(t, db, ctx, original, false)

	replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	if replayed != 1 || failed != 0 {
		t.Fatalf("首轮应重放 1 条, got replayed=%d failed=%d", replayed, failed)
	}
	got := readDelayed(t, db, task.ID)
	if got.Status != model.DelayedStatusSent {
		t.Errorf("投递成功后 status=%q want %q", got.Status, model.DelayedStatusSent)
	}
	if got.SentAt == nil {
		t.Error("成功行未记录 sent_at（终态时间戳是排障证据）")
	}
	hub := hubOutbound(t, db, "conv_ok")
	if len(hub) != 1 {
		t.Fatalf("出站管道应收到 1 条, got %d", len(hub))
	}
	if hub[0].MsgType != "text" {
		t.Errorf("出站 msg_type=%q want text（空 msg_type 会让前端渲染成空气泡）", hub[0].MsgType)
	}
	if hub[0].Content != "重连后重试的 AI 回复" || hub[0].ID != original.ID || hub[0].Status != OutboundStatusPending || !hub[0].IsAIReply {
		t.Errorf("重试交接应保留原 AI 出站并等待平台回执，实际 %d/%s/%q", hub[0].ID, hub[0].Status, hub[0].Content)
	}
	assertDelayedBridgeClaim(t, db, ctx, original, true)

	replayed2, failed2 := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	if replayed2 != 0 || failed2 != 0 {
		t.Errorf("重跑不应再次投递，成功 %d，失败 %d", replayed2, failed2)
	}
	assertDelayedBridgeClaim(t, db, ctx, original, false)
	if n := len(hubOutbound(t, db, "conv_ok")); n != 1 {
		t.Errorf("重跑后出站 %d 条, want 1（双发）", n)
	}
}

func TestOfflineReplayService_SkipsCardsAndClaimed(t *testing.T) {
	svc, db := setupOfflineReplaySvc(t)
	ctx, original, retry := seedOfflineAIReplay(t, db, "conv_taken", "主链路已抢占的回复")
	main := newOutboundParityService(t, db)
	claims, err := main.delayedRepo.PickDueForUpdate(ctx, time.Now(), 1)
	if err != nil || len(claims) != 1 || claims[0].ID != retry.ID || claims[0].ClaimToken == "" {
		t.Fatalf("主链路未取得有效重试租约，数量 %d，错误 %v", len(claims), err)
	}
	if replayed, failed := svc.ReplayDelayedOutbound(ctx, retry.Platform, retry.AccountID, 50); replayed != 0 || failed != 0 {
		t.Fatalf("已认领行不得再投，成功 %d，失败 %d", replayed, failed)
	}
	if got := readDelayed(t, db, retry.ID); got.Status != model.DelayedStatusSending || got.ClaimToken != claims[0].ClaimToken || got.Attempts != 0 {
		t.Fatal("回扫不得改写主链路的租约或失败次数")
	}
	assertDelayedBridgeClaim(t, db, ctx, original, false)
	due := time.Now().Add(-time.Second)
	cardRow, card := seedPendingAIReplay(t, db, ctx, "conv_card", "带卡片的回复", model.DelayedKindSendRetry, due, model.RichCard{Title: "商品 A"})
	quietRow, quiet := seedPendingAIReplay(t, db, ctx, "conv_quiet", "静默首发", model.DelayedKindQuietHours, due)
	for _, task := range []*model.DelayedOutboundReply{card, quiet} {
		seedReplayAISession(t, db, ctx, task)
		authorized := localBridgeSubmitContextCustomEdition(t, ctx, task.Platform, task.AccountID, "text")
		if replayed, failed := svc.ReplayDelayedOutbound(authorized, task.Platform, task.AccountID, 50); replayed != 0 || failed != 0 {
			t.Fatalf("%s 应留给主链路，成功 %d，失败 %d", task.ConversationID, replayed, failed)
		}
		if got := readDelayed(t, db, task.ID); got.Status != model.DelayedStatusPending || got.Attempts != 0 || got.ClaimToken != "" {
			t.Fatalf("%s 被回扫改写，状态 %q，次数 %d", task.ConversationID, got.Status, got.Attempts)
		}
		if rows := hubOutbound(t, db, task.ConversationID); len(rows) != 1 {
			t.Fatalf("%s 不得新增出站，实际 %d 条", task.ConversationID, len(rows))
		}
	}
	assertDelayedBridgeClaim(t, db, ctx, cardRow, false)
	assertDelayedBridgeClaim(t, db, ctx, quietRow, false)
	claims, err = main.delayedRepo.PickDueForUpdate(ctx, time.Now(), 2)
	if err != nil || len(claims) != 2 {
		t.Fatalf("富卡和静默任务都应可由主链路认领，数量 %d，错误 %v", len(claims), err)
	}
}

func TestOfflineReplayService_UndeliverableTargetIsTerminal(t *testing.T) {
	svc, db := setupOfflineReplaySvc(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	original := &model.MessageHub{
		TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "douyin-unknown", ConversationID: "conv-placeholder-terminal",
		MsgID: "placeholder", Direction: "outbound", Status: OutboundStatusPending, MsgType: model.MsgTypeText,
		Content: "合成占位目标不得反复重投", CreatedAt: time.Now().Add(-30 * time.Second),
	}
	outboundfixture.HumanReply(t, db.WithContext(ctx), original)
	if err := db.WithContext(ctx).Create(original).Error; err != nil {
		t.Fatal(err)
	}
	ctx = OutboundOriginToContext(ctx, OutboundOriginHuman)
	ctx = OutboundCorrelationToContext(ctx, hubCorrelationID(original.Extra))
	task := newDelayedOutboundRecord(ctx, ChannelDouyin, original.AccountID, nil, original.Content, original, nil, model.DelayedKindSendRetry)
	task.SendAt = time.Now().Add(-time.Second)
	id := seedDelayed(t, db, task)
	replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	if replayed != 0 || failed != 1 {
		t.Fatalf("确定不可达应一次失败：成功%d，失败%d", replayed, failed)
	}
	got := readDelayed(t, db, id)
	if got.Status != model.DelayedStatusFailed || got.Attempts != 0 || got.SentAt != nil {
		t.Fatal("确定失败不得改排、增加预算或伪造成功时间")
	}
	if !strings.Contains(got.LastError, "placeholder-account") {
		t.Fatalf("应明确记录占位账号不可达，实际 %q", got.LastError)
	}
	assertDelayedBridgeClaim(t, db, ctx, original, false)
	if replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50); replayed != 0 || failed != 0 {
		t.Fatal("确定失败终态不得被下一轮再次投递")
	}
}

func TestOfflineReplayService_DifferentRecipientCannotSupersedeOrReleaseOriginal(t *testing.T) {
	svc, database := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, database, "conv_recipient", "合成待核对回复")
	seedDeliveredReplayAnswer(t, database, ctx, task, "another-customer", time.Now())
	replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	stored := readDelayed(t, database, task.ID)
	if replayed != 0 || failed != 1 || stored.Status != model.DelayedStatusSending || stored.LeaseUntil == nil || stored.SentAt != nil || stored.Attempts != 0 {
		t.Fatalf("同会话新回复的收件人不符时必须保留隔离，成功 %d，失败 %d，状态 %s", replayed, failed, stored.Status)
	}
	assertDelayedBridgeClaim(t, database, ctx, original, false)
}

func TestOfflineReplayService_RechecksShopAuthorization(t *testing.T) {
	svc, database := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, database, "conv_revoked", "合成撤权回复")
	binding, evidence := localSubmitFixture(t, capregistry.SubmissionSourceBridge, task.Platform, task.AccountID, "message.text.send", capregistry.ModeBridge)
	binding.Key.TenantID, evidence.TenantID = task.TenantID, task.TenantID
	evidence.Revoked = true
	ctx = capregistry.WithCellEvidence(capregistry.WithSubmissionBinding(ctx, binding), evidence)
	replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	stored := readDelayed(t, database, task.ID)
	if replayed != 0 || failed != 1 || stored.Status != model.DelayedStatusFailed || stored.SentAt != nil || stored.Attempts != 0 || !strings.Contains(stored.LastError, "permission_revoked") {
		t.Fatalf("撤权后应明确拒绝交接，成功 %d，失败 %d，状态 %s，原因 %s", replayed, failed, stored.Status, stored.LastError)
	}
	if rows := hubOutbound(t, database, task.ConversationID); len(rows) != 1 || rows[0].ID != original.ID || rows[0].PushAttempts != 0 {
		t.Fatal("撤权后只应保留原出站且未下发")
	}
	assertDelayedBridgeClaim(t, database, ctx, original, false)
}

func TestOfflineReplayService_ConvergesAfterRetries(t *testing.T) {
	svc, db := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, db, "conv_persist_fail", "合成待重试的回复")
	id := task.ID
	var lookupAttempts int
	if err := db.Callback().Query().After("gorm:query").Register("offline_retry_test_failure", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*model.MessageHub); ok && row.ID == original.ID && tx.RowsAffected == 1 {
			lookupAttempts++
			tx.AddError(errors.New("合成出站查重故障"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Callback().Query().Remove("offline_retry_test_failure") })

	for round := 1; round <= sendRetryMaxAttempts; round++ {
		if err := db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("id = ?", id).
			Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
			t.Fatal(err)
		}
		if replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50); replayed != 0 || failed != 1 {
			t.Fatalf("第 %d 轮应有 1 条失败，成功 %d，失败 %d", round, replayed, failed)
		}
		got := readDelayed(t, db, id)
		if got.Status != model.DelayedStatusPending {
			t.Fatalf("第 %d 轮失败后应回到 pending, got %q", round, got.Status)
		}
		if got.Attempts != round {
			t.Fatalf("第 %d 轮 attempts=%d（每轮只能 +1）", round, got.Attempts)
		}
		if lookupAttempts != round {
			t.Fatalf("第 %d 轮必须真的触发查重故障，实际查询尝试 %d", round, lookupAttempts)
		}
		if !strings.Contains(got.LastError, "合成出站查重故障") || !got.SendAt.After(time.Now()) || got.ClaimToken != "" || got.LeaseUntil != nil || got.ClaimedAt != nil || got.SentAt != nil {
			t.Fatalf("第 %d 轮应记录真实原因并释放租约退避，实际 %q，改排 %v", round, got.LastError, got.SendAt)
		}
		assertDelayedBridgeClaim(t, db, ctx, original, false)
	}

	if err := db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("id = ?", id).
		Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50); replayed != 0 || failed != 0 || lookupAttempts != sendRetryMaxAttempts {
		t.Errorf("用尽后不应继续尝试，成功 %d，失败 %d，累计查询 %d", replayed, failed, lookupAttempts)
	}
	got := readDelayed(t, db, id)
	if got.Status != model.DelayedStatusFailed {
		t.Errorf("用尽后 status=%q want %q", got.Status, model.DelayedStatusFailed)
	}
	if got.Attempts != sendRetryMaxAttempts {
		t.Errorf("判弃不应再累计次数: attempts=%d", got.Attempts)
	}
	if rows := hubOutbound(t, db, "conv_persist_fail"); len(rows) != 1 || rows[0].ID != original.ID || rows[0].PushAttempts != 0 {
		t.Errorf("全程未成功，只应保留未曾下发的原消息，实际 %d 条", len(rows))
	}
	assertDelayedBridgeClaim(t, db, ctx, original, false)
}

func TestOfflineReplayService_SettlementFailureKeepsOriginalIsolated(t *testing.T) {
	svc, database := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, database, "conv_commit", "合成结算故障回复")
	var settlementAttempts int
	const callback = "test:offline_replay_settlement_failure"
	if err := database.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		updates, ok := tx.Statement.Dest.(map[string]any)
		if ok && tx.Statement.Table == task.TableName() && updates["status"] == model.DelayedStatusSent {
			settlementAttempts++
			tx.AddError(errors.New("合成任务结算写入故障"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Callback().Update().Remove(callback) })
	replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50)
	stored := readDelayed(t, database, task.ID)
	if settlementAttempts != 1 || replayed != 0 || failed != 1 || stored.Status != model.DelayedStatusUnknown || stored.SentAt != nil || stored.Attempts != 0 {
		t.Fatalf("结算失败应隔离未知结果，写入 %d 次，成功 %d，失败 %d，状态 %s", settlementAttempts, replayed, failed, stored.Status)
	}
	rows := hubOutbound(t, database, task.ConversationID)
	if len(rows) != 1 || rows[0].ID != original.ID || rows[0].Extra["receipts"] != nil || rows[0].Extra["retryable"] != nil {
		t.Fatal("任务结算失败必须回滚原消息的交接结果")
	}
	assertDelayedBridgeClaim(t, database, ctx, original, false)
	if replayed, failed := svc.ReplayDelayedOutbound(ctx, task.Platform, task.AccountID, 50); replayed != 0 || failed != 0 || settlementAttempts != 1 {
		t.Fatal("未知结果不得重新投递")
	}
}

func TestOfflineReplayService_RejectsUntrustedSourceAndUnconsumedBatch(t *testing.T) {
	for _, scenario := range []string{"历史入站", "批次未消费", "非本租户", "静默期间"} {
		t.Run(scenario, func(t *testing.T) {
			svc, database := setupOfflineReplaySvc(t)
			ctx, original, task := seedOfflineAIReplay(t, database, "conv_guard", "合成隔离回复")
			replayCtx := ctx
			switch scenario {
			case "历史入站":
				var source model.MessageHub
				if err := database.WithContext(ctx).Where("direction = ? AND msg_id = ?", "inbound", original.Extra["source_message_id"]).First(&source).Error; err != nil {
					t.Fatal(err)
				}
				source.Extra["history_only"] = true
				if err := database.WithContext(ctx).Model(&source).Update("extra", source.Extra).Error; err != nil {
					t.Fatal(err)
				}
			case "批次未消费":
				result := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).Where("batch_id = ?", original.Extra["reply_message_batch_id"]).Update("status", "running")
				if result.Error != nil || result.RowsAffected != 1 {
					t.Fatalf("未能变更回复批次，行数 %d，错误 %v", result.RowsAffected, result.Error)
				}
			case "非本租户":
				replayCtx = tenant.OnlyTenant(ctx, original.TenantID+1)
			case "静默期间":
				storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
			}
			replayed, failed := svc.ReplayDelayedOutbound(replayCtx, task.Platform, task.AccountID, 50)
			stored := readDelayed(t, database, task.ID)
			if replayed != 0 || failed != 0 || stored.Status != model.DelayedStatusPending || stored.ClaimToken != "" || stored.Attempts != 0 {
				t.Fatalf("不合格任务不得认领，成功 %d，失败 %d，状态 %s", replayed, failed, stored.Status)
			}
			assertDelayedBridgeClaim(t, database, ctx, original, false)
		})
	}
}

func seedSvcBridgeAccount(t *testing.T, db *gorm.DB, channel, accountID, status string, lastSyncAt *time.Time) {
	t.Helper()
	acc := &model.BridgeAccount{TenantID: tenant.DefaultTenantID, Channel: channel, AccountID: accountID, Status: status, LastSyncAt: lastSyncAt}
	if err := db.WithContext(tenant.OnlyTenant(context.Background(), acc.TenantID)).Create(acc).Error; err != nil {
		t.Fatalf("造渠道账号行失败: %v", err)
	}
}

func TestOfflineReplayService_RunOnce_ActuallyReplays(t *testing.T) {
	svc, db := setupOfflineReplaySvc(t)
	ctx, original, task := seedOfflineAIReplay(t, db, "conv_run", "回扫应交接的合成回复")
	useOnlineProbe(t, func(context.Context, string, string) bool { return true })

	now := time.Now()
	stale := now.Add(-time.Hour)
	seedSvcBridgeAccount(t, db, task.Platform, task.AccountID, "online", &now)
	seedSvcBridgeAccount(t, db, "douyin", "acc_backlog", "offline", &stale)

	stats := svc.RunOnce(ctx)
	if stats.ScannedChannels != 2 {
		t.Fatalf("渠道检测未取到已注册的渠道: scanned=%d（R14：SQL 引用无人建立的列 ⇒ 恒 0）", stats.ScannedChannels)
	}
	if stats.OnlineChannels != 1 || stats.OfflineChannels != 1 {
		t.Errorf("报告未区分两侧: online=%d offline=%d want 1/1", stats.OnlineChannels, stats.OfflineChannels)
	}
	if len(stats.OfflineSnapshots) != 1 || stats.OfflineSnapshots[0].AccountID != "acc_backlog" {
		t.Errorf("离线快照错: %+v", stats.OfflineSnapshots)
	}
	if stats.ReplayedMessages != 1 {
		t.Fatalf("RunOnce 应重放 1 条, got %d", stats.ReplayedMessages)
	}
	if got := readDelayed(t, db, task.ID); got.Status != model.DelayedStatusSent {
		t.Errorf("重放后 status=%q want %q", got.Status, model.DelayedStatusSent)
	}
	if n := len(hubOutbound(t, db, "conv_run")); n != 1 {
		t.Errorf("出站管道应收到 1 条, got %d", n)
	}
	assertDelayedBridgeClaim(t, db, ctx, original, true)
}

// TestOfflineReplayService_DetectPartitionsByReachability 在线/离线两侧必须互斥且各归其位：
// 两侧同源于同一份 bridge_accounts 快照，旧实现里"在线"这一侧根本不存在（只有恒报错的检测）。
//
// 判据是"此刻收得到"（grace 窗口内的最后同步时间），不是 status 列：status='online' 只在
// SSE 正常收尾时才被改回 offline，扩展被杀/断网都留着 online —— 实测 164 台里 159 台标在线
// 而真值是 0 台。回扫报告读粘住的列就等于给运维一屏假绿，而它和渠道总览、主动触达必须是
// 同一个数（三处共用 repository.bridgeOnlineSQLPredicate）。
func TestOfflineReplayService_DetectPartitionsByReachability(t *testing.T) {
	db := testutil.NewTestDB(t, &model.BridgeAccount{})
	svc := NewBridgeOfflineReplayService().WithDB(db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)

	now := time.Now()
	stale := now.Add(-time.Hour)
	seedSvcBridgeAccount(t, db, "douyin", "acc-on", "online", &now)
	seedSvcBridgeAccount(t, db, "xiaohongshu", "acc-off", "offline", &stale)
	// 粘住的在线位：同步时间早出窗口、status 却还标着 online ⇒ 必须落到离线侧。
	seedSvcBridgeAccount(t, db, "tiktok", "acc-stale-online", "online", &stale)

	on, err := svc.DetectOnlineChannels(ctx)
	if err != nil {
		t.Fatalf("DetectOnlineChannels: %v", err)
	}
	off, err := svc.DetectOfflineChannels(ctx)
	if err != nil {
		t.Fatalf("DetectOfflineChannels: %v", err)
	}
	if len(on)+len(off) != 3 {
		t.Fatalf("两侧并集应覆盖全部渠道: on=%d off=%d", len(on), len(off))
	}
	onIDs := map[string]string{}
	for _, c := range on {
		onIDs[c.AccountID] = c.Platform
	}
	if len(on) != 1 || onIDs["acc-on"] != "douyin" {
		t.Errorf("在线侧错: on=%+v，want 只剩刚同步过的 acc-on（粘住在线位的 acc-stale-online 不得算在线）", on)
	}
	if len(off) != 2 {
		t.Fatalf("离线侧=%d 行 want 2（显式离线 + 粘住在线位）: %+v", len(off), off)
	}
	offIDs := map[string]time.Time{}
	for _, c := range off {
		if _, dup := onIDs[c.AccountID]; dup {
			t.Errorf("渠道 %s 同时出现在在线与离线两侧", c.AccountID)
		}
		offIDs[c.AccountID] = c.OfflineSince
	}
	if _, ok := offIDs["acc-off"]; !ok {
		t.Errorf("显式离线渠道没落进离线侧: %+v", off)
	}
	// 掉线时刻取最后同步时间：TouchLastSync 会连 updated_at 一起刷，
	// 用它就把"一小时没回来"报成"刚刚才掉线"，运维会再等一轮而不是去查扩展。
	if since, ok := offIDs["acc-stale-online"]; !ok || since.After(now.Add(-30*time.Minute)) {
		t.Errorf("acc-stale-online 的掉线时刻=%v，应≈造出的 1 小时前而非刚写过的 updated_at", since)
	}
}
