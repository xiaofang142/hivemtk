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

func aiReplyRecoveryTestTask(conversationID string, next time.Time) *model.AIReplyRecovery {
	return &model.AIReplyRecovery{
		GroupCode:      "douyin",
		AccountID:      "acc-1",
		ConversationID: conversationID,
		OriginKey:      "origin-" + conversationID,
		Reason:         "reply_semaphore_timeout",
		NextAttemptAt:  next,
	}
}

func TestAIReplyRecovery_EnqueueCoalescesByConversation(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now().Truncate(time.Microsecond)

	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-1", now.Add(time.Minute))); err != nil {
		t.Fatalf("首次入队失败：%v", err)
	}
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-1", now.Add(30*time.Second))); err != nil {
		t.Fatalf("重复入队失败：%v", err)
	}
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-1", now.Add(2*time.Minute))); err != nil {
		t.Fatalf("延后入队失败：%v", err)
	}

	var rows []model.AIReplyRecovery
	if err := database.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("同一会话只能有一行，实际 %d", len(rows))
	}
	if !rows[0].NextAttemptAt.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("下一次尝试必须取最早到期时间，实际 %s", rows[0].NextAttemptAt)
	}
}

func TestAIReplyRecovery_ClaimLeaseAndReclaim(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-lease", now)); err != nil {
		t.Fatal(err)
	}

	first, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("首次认领失败：%v %v", first, err)
	}
	if first[0].Status != model.AIReplyRecoveryRunning || first[0].Attempts != 1 || first[0].ClaimToken == "" || first[0].LeaseUntil == nil {
		t.Fatalf("认领必须签发租约并计数：%+v", first[0])
	}
	if again, err := repo.ClaimDue(ctx, now, time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("活租约不得重复认领：%v %v", again, err)
	}
	if reclaimed, exhausted, err := repo.ReclaimExpired(ctx, now.Add(2*time.Minute)); err != nil || reclaimed != 1 || exhausted != 0 {
		t.Fatalf("过期租约必须回收为 retry：reclaimed=%d exhausted=%d err=%v", reclaimed, exhausted, err)
	}
	second, err := repo.ClaimDue(ctx, now.Add(2*time.Minute), time.Minute, 10)
	if err != nil || len(second) != 1 || second[0].Attempts != 2 {
		t.Fatalf("回收后必须可再次认领：%v %v", second, err)
	}
}

func TestAIReplyRecovery_ReclaimExhaustsAtMaxAttempts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	task := aiReplyRecoveryTestTask("conv-reclaim-exhaust", now)
	task.MaxAttempts = 1
	if err := repo.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败：%v %v", claimed, err)
	}
	reclaimed, exhausted, err := repo.ReclaimExpired(ctx, now.Add(2*time.Minute))
	if err != nil || reclaimed != 0 || exhausted != 1 {
		t.Fatalf("达上限的过期认领必须转 exhausted：reclaimed=%d exhausted=%d err=%v", reclaimed, exhausted, err)
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("id = ?", claimed[0].ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.AIReplyRecoveryExhausted {
		t.Fatalf("过期认领达上限必须为 exhausted，实际 %s", row.Status)
	}
	if again, err := repo.ClaimDue(ctx, now.Add(time.Hour), time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("exhausted 行不得再被认领：%v %v", again, err)
	}
}

func TestAIReplyRecovery_EnqueueResetsAttemptsOnRetryAtMax(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-retry-max", now)); err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Where("conversation_id = ?", "conv-retry-max").
		Updates(map[string]any{"status": model.AIReplyRecoveryRetry, "attempts": gorm.Expr("max_attempts")}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-retry-max", now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("conversation_id = ?", "conv-retry-max").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Attempts != 0 {
		t.Fatalf("新事件入队必须重置耗尽的 attempts，实际 %d", row.Attempts)
	}
}

func TestAIReplyRecovery_ScheduleRetryExhaustsAtMaxAttempts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	task := aiReplyRecoveryTestTask("conv-exhaust", now)
	task.MaxAttempts = 1
	if err := repo.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败：%v %v", claimed, err)
	}
	if err := repo.ScheduleRetry(ctx, &claimed[0], now.Add(time.Minute), "仍然失败"); err != nil {
		t.Fatal(err)
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("id = ?", claimed[0].ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.AIReplyRecoveryExhausted {
		t.Fatalf("达到最大次数必须转 exhausted，实际 %s", row.Status)
	}
	if again, err := repo.ClaimDue(ctx, now.Add(time.Hour), time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("exhausted 行不得再被认领：%v %v", again, err)
	}
}

func TestAIReplyRecovery_EnqueueRevivesExhaustedConversation(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	task := aiReplyRecoveryTestTask("conv-revive", now)
	task.MaxAttempts = 1
	if err := repo.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败：%v %v", claimed, err)
	}
	if err := repo.ScheduleRetry(ctx, &claimed[0], now.Add(time.Minute), "仍然失败"); err != nil {
		t.Fatal(err)
	}

	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-revive", now.Add(5*time.Minute))); err != nil {
		t.Fatalf("新事件必须复活终态行：%v", err)
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("conversation_id = ?", "conv-revive").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.AIReplyRecoveryPending || row.Attempts != 0 || row.ClaimToken != "" {
		t.Fatalf("复活后必须回到 pending 且清零计数：%+v", row)
	}
}

func TestAIReplyRecovery_EnqueueInvalidatesInflightClaim(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-race", now)); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败：%v %v", claimed, err)
	}
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-race", now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkDelivered(ctx, &claimed[0], now); err == nil {
		t.Fatal("并发入队后，旧认领的终态写入必须因版本变化而失败")
	}
}

func TestAIReplyRecovery_MarkDeliveredRequiresClaimToken(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-deliver", now)); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败：%v %v", claimed, err)
	}
	if err := repo.MarkDelivered(ctx, &claimed[0], now); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkDelivered(ctx, &claimed[0], now); err == nil {
		t.Fatal("重复交付必须因租约失效而失败")
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("id = ?", claimed[0].ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.AIReplyRecoveryDelivered || row.DeliveredAt == nil {
		t.Fatalf("交付后必须为 delivered：%+v", row)
	}
}

func TestAIReplyRecovery_EnqueueStaleReplyReceipts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.MessageTrace{}, &model.ConversationMessageDisposition{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.AIReplyRecovery{}, &model.TenantConfigParam{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := ReplyMessageBatchIdentity{CanonicalAccountID: 91, GroupCode: "wecom", Namespace: "platform", AccountID: "4", ConversationID: "wecom-4-member", IsGroup: false}
	hubRepo := NewMessageHubRepositoryWithDB(database)
	hub := &model.MessageHub{
		ID: 601, TenantID: 7, GroupCode: identity.GroupCode, AccountID: identity.AccountID,
		MsgID: "stale-receipt", Direction: "inbound", MsgType: "text", Content: "报价",
		ConversationID: identity.ConversationID, Extra: model.JSONMap{"account_namespace": identity.Namespace},
	}
	if err := hubRepo.Create(ctx, hub); err != nil {
		t.Fatal(err)
	}
	batches := NewReplyMessageBatchRepositoryWithDB(database)
	if err := batches.Register(ctx, identity, 601); err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", 601).
		UpdateColumn("created_at", time.Now().Add(-4*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAIReplyRecoveryRepository(database)
	queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 10)
	if err != nil || queued != 1 {
		t.Fatalf("应登记 1 条超时收据补偿，实际 %d err=%v", queued, err)
	}
	var rows []model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("tenant_id = ?", 7).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ConversationID != identity.ConversationID || rows[0].Reason != "reply_message_threshold_wait" || rows[0].Status != model.AIReplyRecoveryPending {
		t.Fatalf("补偿任务内容异常: %+v", rows)
	}
}

func TestReplyMessageBatch_SkipClosesFrozenReceiptsAndBatch(t *testing.T) {
	database, ctx, identity, repository := replyBatchFixture(t)
	hubRepository := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, hubRepository, 501, identity)
	if err := repository.Register(ctx, identity, 501); err != nil {
		t.Fatal(err)
	}
	batch, err := repository.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil {
		t.Fatalf("认领回复批次失败：%v %v", batch, err)
	}
	skipper, ok := repository.(interface {
		Skip(context.Context, ReplyMessageBatchIdentity, string, string) error
	})
	if !ok {
		t.Fatal("回复批次仓储必须支持跳过终态批次")
	}
	if err := skipper.Skip(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
		t.Fatalf("跳过终态回复批次失败：%v", err)
	}
	var receipt model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("hub_id = ?", 501).Take(&receipt).Error; err != nil || receipt.State != "skipped" {
		t.Fatalf("冻结收据应转 skipped，实际 %+v err=%v", receipt, err)
	}
	var stored model.ReplyMessageBatch
	if err := database.WithContext(ctx).Where("batch_id = ?", batch.BatchID).Take(&stored).Error; err != nil || stored.Status != "expired" || stored.LeaseToken != "" {
		t.Fatalf("批次应终止为 expired，实际 %+v err=%v", stored, err)
	}
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	var storedScope model.ReplyMessageScope
	if err := database.WithContext(ctx).Where("scope_id = ?", scope.ScopeID).Take(&storedScope).Error; err != nil || storedScope.ActiveBatchID != "" {
		t.Fatalf("终止后必须释放活动批次，实际 %+v err=%v", storedScope, err)
	}
}

func TestAIReplyRecovery_MarkOriginDeliveredMatchesOrigin(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewAIReplyRecoveryRepository(database)
	now := time.Now()
	if err := repo.Enqueue(ctx, aiReplyRecoveryTestTask("conv-origin", now)); err != nil {
		t.Fatal(err)
	}
	if closed, err := repo.MarkOriginDelivered(ctx, "douyin", "acc-1", "conv-origin", "different-origin", now); err != nil || closed != 0 {
		t.Fatalf("不同来源不得误收口：closed=%d err=%v", closed, err)
	}
	if closed, err := repo.MarkOriginDelivered(ctx, "douyin", "acc-1", "conv-origin", "origin-conv-origin", now); err != nil || closed != 1 {
		t.Fatalf("匹配来源必须收口：closed=%d err=%v", closed, err)
	}
	var row model.AIReplyRecovery
	if err := database.WithContext(ctx).Where("conversation_id = ?", "conv-origin").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.AIReplyRecoveryDelivered || row.DeliveredAt == nil || row.ClaimToken != "" || row.LeaseUntil != nil {
		t.Fatalf("收口后状态与租约未清理：%+v", row)
	}
}

func TestAIReplyRecovery_HasTerminalInboundDisposition(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIReplyRecovery{}, &model.ConversationMessageDisposition{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	store := NewAIReplyRecoveryRepository(database)
	disposition := model.ConversationMessageDisposition{
		TenantID: tenant.DefaultTenantID, GroupCode: "qq", ChannelAccountID: 11,
		ConversationID: "conv-disposition", MessageID: "msg-disposition", MessageCursor: "msg-disposition",
		BusLLMSessionIDBlind: "0000000000000000000000000000000000000000000000000000000000000000",
		Status:               model.ConversationDispositionSkipped, Reason: "no_reply",
	}
	if err := database.WithContext(ctx).Create(&disposition).Error; err != nil {
		t.Fatal(err)
	}
	terminal, err := store.HasTerminalInboundDisposition(ctx, "qq", "conv-disposition", "", "sender-1", "msg-disposition")
	if err != nil || !terminal {
		t.Fatalf("skipped 处置应识别为终态：terminal=%v err=%v", terminal, err)
	}
	if terminal, err := store.HasTerminalInboundDisposition(ctx, "qq", "conv-disposition", "", "sender-1", "other-msg"); err != nil || terminal {
		t.Fatalf("不同消息不得识别为终态：terminal=%v err=%v", terminal, err)
	}
	if err := database.WithContext(ctx).Model(&model.ConversationMessageDisposition{}).
		Where("tenant_id = ? AND message_id = ?", tenant.DefaultTenantID, "msg-disposition").
		Update("status", model.ConversationDispositionProcessing).Error; err != nil {
		t.Fatal(err)
	}
	if terminal, err := store.HasTerminalInboundDisposition(ctx, "qq", "conv-disposition", "", "sender-1", "msg-disposition"); err != nil || terminal {
		t.Fatalf("处理中处置不是终态：terminal=%v err=%v", terminal, err)
	}
}

func TestAIReplyRecovery_SkipPendingReplyReceiptsForScopeIgnoresLastDirection(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	hubRepo := NewMessageHubRepositoryWithDB(database)
	hub := &model.MessageHub{TenantID: 7, GroupCode: "wecom", AccountID: "4", MsgID: "pending-private", Direction: "inbound", MsgType: "text", Content: "hello", ConversationID: "wecom-4-member", Extra: model.JSONMap{"account_namespace": "platform"}}
	if err := hubRepo.Create(ctx, hub); err != nil {
		t.Fatal(err)
	}
	batches := NewReplyMessageBatchRepositoryWithDB(database)
	identity := ReplyMessageBatchIdentity{CanonicalAccountID: 91, GroupCode: "wecom", Namespace: "platform", AccountID: "4", ConversationID: "wecom-4-member"}
	if err := batches.Register(ctx, identity, int64(hub.ID)); err != nil {
		t.Fatal(err)
	}
	store := NewAIReplyRecoveryRepository(database)
	closed, err := store.SkipPendingReplyReceiptsForScope(ctx, "wecom", "4", "wecom-4-member", false, "")
	if err != nil || closed != 1 {
		t.Fatalf("应关闭 1 条 pending 收据，实际 closed=%d err=%v", closed, err)
	}
	var receipt model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("hub_id = ?", hub.ID).Take(&receipt).Error; err != nil || receipt.State != "skipped" {
		t.Fatalf("pending 收据应转 skipped: %+v err=%v", receipt, err)
	}
}
