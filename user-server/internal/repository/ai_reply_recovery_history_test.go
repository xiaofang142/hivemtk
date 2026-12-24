package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func historyReplyRepositoryFixture(t *testing.T) (*gorm.DB, context.Context, *AIReplyRecoveryRepository) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.MessageTrace{}, &model.ConversationMessageDisposition{},
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.AIReplyRecovery{},
		&model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{}, &model.ConfigParam{},
		&model.AgentWorkFailure{}, &model.AgentQualityReview{})
	ctx := tenant.OnlyTenant(context.Background(), 7)
	return database, ctx, NewAIReplyRecoveryRepository(database)
}

func historyReplySource(t *testing.T, database *gorm.DB, ctx context.Context, id uint, account, conversation string) model.MessageHub {
	t.Helper()
	tenantID, _ := tenant.FromContext(ctx)
	source := model.MessageHub{ID: id, TenantID: tenantID, GroupCode: "douyin", AccountID: account, ConversationID: conversation,
		MsgID: fmt.Sprintf("message-%d", id), SenderID: "customer", Direction: "inbound", MsgType: "text", Content: "question",
		SentAt: time.Now().Add(time.Duration(id) * time.Millisecond), Extra: model.JSONMap{"account_namespace": "channel"}}
	if err := database.WithContext(ctx).Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewReplyMessageBatchRepositoryWithDB(database).Register(ctx, ReplyMessageBatchIdentity{CanonicalAccountID: 91,
		GroupCode: source.GroupCode, Namespace: "channel", AccountID: account, ConversationID: conversation}, int64(id)); err != nil {
		t.Fatal(err)
	}
	return source
}

func historyReplyBoundary(t *testing.T, database *gorm.DB, ctx context.Context, maximum uint) {
	t.Helper()
	tenantID, _ := tenant.FromContext(ctx)
	if err := database.WithContext(ctx).Create(&model.TenantConfigParam{TenantID: tenantID, Group: ReplyRecoveryHistoryGroup,
		Key: ReplyRecoveryHistoryKey, Value: fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, maximum)}).Error; err != nil {
		t.Fatal(err)
	}
}

func requireHistoryReceiptState(t *testing.T, database *gorm.DB, tenantID, hubID uint, state string) {
	t.Helper()
	var receipt model.ReplyMessageReceipt
	if err := database.Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).Take(&receipt).Error; err != nil || receipt.State != state {
		t.Fatalf("收据 %d 应为 %s，实际 %+v，错误 %v", hubID, state, receipt, err)
	}
}

func requireNoHistoryIsolation(t *testing.T, database *gorm.DB) {
	t.Helper()
	for _, record := range []any{&model.AgentWorkFailure{}, &model.AgentQualityReview{}} {
		var count int64
		if err := database.Model(record).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("不得保留部分隔离记录 %T：数量 %d，错误 %v", record, count, err)
		}
	}
}

func TestAIReplyRecoveryHistoryScannerIsolatesActualLatestSourceOnce(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	counted := historyReplySource(t, database, ctx, 701, "account-a", "scanner-latest")
	latest := historyReplySource(t, database, ctx, 702, "account-a", "scanner-latest")
	unrelated := historyReplySource(t, database, ctx, 703, "account-b", "other-conversation")
	historyReplyBoundary(t, database, ctx, latest.ID)
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", counted.ID).
		UpdateColumn("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 10); err != nil || queued != 0 {
			t.Fatalf("未知历史不得反复入队：%d %v", queued, err)
		}
	}
	requireHistoryReceiptState(t, database, 7, counted.ID, "pending")
	requireHistoryReceiptState(t, database, 7, latest.ID, "review")
	requireHistoryReceiptState(t, database, 7, unrelated.ID, "pending")
	var failures []model.AgentWorkFailure
	if err := database.Find(&failures).Error; err != nil || len(failures) != 1 || failures[0].WorkID != fmt.Sprint(latest.ID) || failures[0].ReviewID == 0 || failures[0].Status != "isolated" {
		t.Fatalf("隔离必须绑定实际来源：%+v %v", failures, err)
	}
	var row model.AIReplyRecovery
	if err := database.Take(&row).Error; err != nil || row.Status != "review" || row.DeliveredAt != nil {
		t.Fatalf("历史任务必须保留复核状态：%+v %v", row, err)
	}
}

func TestAIReplyRecoveryHistoryReviewedSourceDoesNotStarveFutureBacklog(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	counted := historyReplySource(t, database, ctx, 701, "account-a", "held-counting")
	latest := historyReplySource(t, database, ctx, 702, counted.AccountID, counted.ConversationID)
	historyReplyBoundary(t, database, ctx, latest.ID)
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &latest, time.Now()); err != nil || !isolated {
		t.Fatalf("隔离失败：%v %v", isolated, err)
	}
	future := historyReplySource(t, database, ctx, 703, "account-b", "future-backlog")
	for _, receipt := range []struct {
		id  uint
		age time.Duration
	}{{counted.ID, time.Hour}, {future.ID, 2 * time.Hour}} {
		if err := database.Model(&model.ReplyMessageReceipt{}).Where("tenant_id = ? AND hub_id = ?", 7, receipt.id).
			UpdateColumn("created_at", time.Now().Add(-receipt.age)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 1); err != nil || queued != 1 {
		t.Fatalf("复核会话不得占满扫描限额：%d %v", queued, err)
	}
	var pending model.AIReplyRecovery
	if err := database.Where("conversation_id = ?", future.ConversationID).Take(&pending).Error; err != nil || pending.Status != "pending" {
		t.Fatalf("未来积压未入队：%+v %v", pending, err)
	}
	requireHistoryReceiptState(t, database, 7, counted.ID, "pending")
	arrival := historyReplySource(t, database, ctx, 704, counted.AccountID, counted.ConversationID)
	if queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 1); err != nil || queued != 1 {
		t.Fatalf("未来实际来源应恢复扫描资格：%d %v", queued, err)
	}
	var awakened model.AIReplyRecovery
	if err := database.Where("conversation_id = ?", counted.ConversationID).Take(&awakened).Error; err != nil || awakened.Status != "pending" || awakened.OriginKey != arrival.MsgID {
		t.Fatalf("新来源未唤醒旧会话：%+v %v", awakened, err)
	}
}

func TestAIReplyRecoveryHistoryScannerClosesLatestTerminalWithoutTouchingCountingReceipt(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	counted := historyReplySource(t, database, ctx, 701, "account-a", "latest-terminal")
	latest := historyReplySource(t, database, ctx, 702, counted.AccountID, counted.ConversationID)
	historyReplyBoundary(t, database, ctx, latest.ID)
	if err := database.Create(&model.MessageTrace{TenantID: 7, GroupCode: latest.GroupCode, AccountID: latest.AccountID,
		ConversationID: latest.ConversationID, MsgID: latest.MsgID, Node: "ai_result", Status: "skipped",
		Output: `{"outcome":"handoff","send_accepted":false,"enqueued":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", counted.ID).
		UpdateColumn("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 10); err != nil || queued != 0 {
		t.Fatalf("实际来源已有终态时不得入队：%d %v", queued, err)
	}
	requireHistoryReceiptState(t, database, 7, counted.ID, "pending")
	requireHistoryReceiptState(t, database, 7, latest.ID, "skipped")
	requireNoHistoryIsolation(t, database)
}

func TestAIReplyRecoveryHistoryIsolationRejectsChangedClaimOrSource(t *testing.T) {
	for _, change := range []string{"revision", "token", "lease", "latest", "tenant"} {
		t.Run(change, func(t *testing.T) {
			database, ctx, store := historyReplyRepositoryFixture(t)
			source := historyReplySource(t, database, ctx, 701, "account-a", "stale-claim")
			historyReplyBoundary(t, database, ctx, source.ID)
			now := time.Now()
			task := &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID, ConversationID: source.ConversationID, OriginKey: "unrelated-origin", NextAttemptAt: now}
			if err := store.Enqueue(ctx, task); err != nil {
				t.Fatal(err)
			}
			rows, err := store.ClaimDue(ctx, now, time.Minute, 1)
			if err != nil || len(rows) != 1 {
				t.Fatalf("认领失败：%+v %v", rows, err)
			}
			switch change {
			case "revision":
				if err := store.Enqueue(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "token":
				rows[0].ClaimToken = "wrong-token"
			case "lease":
				now = now.Add(2 * time.Minute)
			case "latest":
				newSource := historyReplySource(t, database, ctx, 702, source.AccountID, source.ConversationID)
				requireHistoryReceiptState(t, database, 7, newSource.ID, "pending")
			case "tenant":
				rows[0].TenantID = 8
			}
			if isolated, err := store.IsolateHistoryReplySource(ctx, &rows[0], &source, now); err == nil || isolated {
				t.Fatalf("失效来源或认领不得写入隔离：%v %v", isolated, err)
			}
			requireHistoryReceiptState(t, database, 7, source.ID, "pending")
			requireNoHistoryIsolation(t, database)
		})
	}
}

func TestAIReplyRecoveryHistoryIsolationRollsBackReviewAndClaimCASFailures(t *testing.T) {
	for _, failure := range []string{"review_write", "claim_cas"} {
		t.Run(failure, func(t *testing.T) {
			database, ctx, store := historyReplyRepositoryFixture(t)
			source := historyReplySource(t, database, ctx, 701, "account-a", "atomic-isolation")
			historyReplyBoundary(t, database, ctx, source.ID)
			now := time.Now()
			if err := store.Enqueue(ctx, &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID, ConversationID: source.ConversationID, NextAttemptAt: now}); err != nil {
				t.Fatal(err)
			}
			rows, err := store.ClaimDue(ctx, now, time.Minute, 1)
			if err != nil || len(rows) != 1 {
				t.Fatalf("认领失败：%+v %v", rows, err)
			}
			if failure == "review_write" {
				if err := database.Callback().Create().Before("gorm:create").Register("test:history_review_failure", func(tx *gorm.DB) {
					if tx.Statement.Table == "agent_quality_reviews" {
						tx.AddError(errors.New("review unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Callback().Create().Remove("test:history_review_failure") })
			} else {
				if err := database.Callback().Update().Before("gorm:update").Register("test:history_claim_cas", func(tx *gorm.DB) {
					if tx.Statement.Table == "ai_reply_recovery" {
						tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{clause.Eq{Column: "revision", Value: -1}}})
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Callback().Update().Remove("test:history_claim_cas") })
			}
			if isolated, err := store.IsolateHistoryReplySource(ctx, &rows[0], &source, now); err == nil || isolated {
				t.Fatalf("不得提交部分隔离：%v %v", isolated, err)
			}
			requireHistoryReceiptState(t, database, 7, source.ID, "pending")
			requireNoHistoryIsolation(t, database)
			var row model.AIReplyRecovery
			if err := database.Take(&row).Error; err != nil || row.Status != "running" || row.ClaimToken != rows[0].ClaimToken {
				t.Fatalf("回滚后不得改写认领：%+v %v", row, err)
			}
		})
	}
}

func TestAIReplyRecoveryHistoryDoesNotSplitActiveBatch(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "active-history-batch")
	historyReplyBoundary(t, database, ctx, source.ID)
	batch, err := NewReplyMessageBatchRepositoryWithDB(database).Claim(ctx, ReplyMessageBatchIdentity{CanonicalAccountID: 91,
		GroupCode: source.GroupCode, Namespace: "channel", AccountID: source.AccountID, ConversationID: source.ConversationID}, 1, time.Minute)
	if err != nil || batch == nil {
		t.Fatalf("批次认领失败：%+v %v", batch, err)
	}
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); !errors.Is(err, ErrReplyMessageBatchBusy) || isolated {
		t.Fatalf("不得拆改活跃批次：%v %v", isolated, err)
	}
	requireHistoryReceiptState(t, database, 7, source.ID, "frozen")
	requireNoHistoryIsolation(t, database)
}

func TestAIReplyRecoveryHistoryScannerPreservesRunningClaim(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "scanner-running")
	historyReplyBoundary(t, database, ctx, source.ID)
	now := time.Now()
	if err := store.Enqueue(ctx, &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID,
		ConversationID: source.ConversationID, NextAttemptAt: now}); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ClaimDue(ctx, now, time.Minute, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("认领失败：%+v %v", rows, err)
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", source.ID).
		UpdateColumn("created_at", now.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if queued, err := store.EnqueueStaleReplyReceipts(ctx, now, ReplyBatchPendingTimeout, 10); err != nil || queued != 0 {
		t.Fatalf("scanner 不得接管运行中的认领：%d %v", queued, err)
	}
	requireHistoryReceiptState(t, database, 7, source.ID, "pending")
	requireNoHistoryIsolation(t, database)
	var running model.AIReplyRecovery
	if err := database.Take(&running).Error; err != nil || running.Status != "running" || running.ClaimToken != rows[0].ClaimToken || running.Revision != rows[0].Revision {
		t.Fatalf("scanner 改写了活跃认领：%+v %v", running, err)
	}
	if isolated, err := store.IsolateHistoryReplySource(ctx, &rows[0], &source, now); err != nil || !isolated {
		t.Fatalf("合法认领应能完成隔离：%v %v", isolated, err)
	}
}

func TestAIReplyRecoveryHistoryMissingReceiptRequiresUniqueTrustedScope(t *testing.T) {
	for _, keepScope := range []bool{true, false} {
		t.Run(fmt.Sprint(keepScope), func(t *testing.T) {
			database, ctx, store := historyReplyRepositoryFixture(t)
			source := historyReplySource(t, database, ctx, 701, "account-a", "missing-receipt")
			historyReplyBoundary(t, database, ctx, source.ID)
			if err := database.Where("tenant_id = ? AND hub_id = ?", 7, source.ID).Delete(&model.ReplyMessageReceipt{}).Error; err != nil {
				t.Fatal(err)
			}
			if !keepScope {
				if err := database.Where("tenant_id = ?", 7).Delete(&model.ReplyMessageScope{}).Error; err != nil {
					t.Fatal(err)
				}
			}
			isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now())
			if keepScope {
				if err != nil || !isolated {
					t.Fatalf("可信 scope 下应补建精确 review 收据：%v %v", isolated, err)
				}
				requireHistoryReceiptState(t, database, 7, source.ID, "review")
			} else {
				if !errors.Is(err, ErrReplyMessageBatchIdentity) || isolated {
					t.Fatalf("缺可信 scope 必须阻断：%v %v", isolated, err)
				}
				requireNoHistoryIsolation(t, database)
			}
		})
	}
}

func TestAIReplyRecoveryHistoryReviewWakesFromActualFutureSource(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "review-wakeup")
	historyReplyBoundary(t, database, ctx, source.ID)
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); err != nil || !isolated {
		t.Fatalf("隔离失败：%v %v", isolated, err)
	}
	task := &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID, ConversationID: source.ConversationID,
		OriginKey: "new-origin-with-no-new-source", Reason: "reply_message_threshold_wait", NextAttemptAt: time.Now()}
	if err := store.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	var held model.AIReplyRecovery
	if err := database.Take(&held).Error; err != nil || held.Status != "review" || held.OriginKey != source.MsgID {
		t.Fatalf("仅 OriginKey 变化不得唤醒复核任务：%+v %v", held, err)
	}
	newSource := historyReplySource(t, database, ctx, 702, source.AccountID, source.ConversationID)
	task.OriginKey = source.MsgID
	if err := NewAIReplyRecoveryRepository(database).Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	var awake model.AIReplyRecovery
	if err := database.Take(&awake).Error; err != nil || awake.Status != "pending" || awake.OriginKey != newSource.MsgID || awake.Revision <= held.Revision {
		t.Fatalf("实际新来源必须唤醒复核任务：%+v %v", awake, err)
	}
	requireHistoryReceiptState(t, database, 7, source.ID, "review")
	requireHistoryReceiptState(t, database, 7, newSource.ID, "pending")
}

func TestAIReplyRecoveryHistoryArrivalDuringIsolationRollsBackOldHold(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "arrival-during-isolation")
	historyReplyBoundary(t, database, ctx, source.ID)
	arrival := source
	arrival.ID = 702
	arrival.MsgID = "arrived-during-review"
	arrival.SentAt = source.SentAt.Add(time.Second)
	inserted := false
	if err := database.Callback().Create().After("gorm:create").Register("test:history_new_source", func(tx *gorm.DB) {
		if tx.Statement.Table == "agent_quality_reviews" && !inserted {
			inserted = true
			if err := database.WithContext(ctx).Create(&arrival).Error; err != nil {
				tx.AddError(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Create().Remove("test:history_new_source") })
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); !errors.Is(err, ErrReplyRecoverySourceChanged) || isolated {
		t.Fatalf("并发新来源必须使旧隔离回滚：%v %v", isolated, err)
	}
	if !inserted {
		t.Fatal("未执行到新来源并发插入点")
	}
	if err := NewReplyMessageBatchRepositoryWithDB(database).Register(ctx, ReplyMessageBatchIdentity{CanonicalAccountID: 91,
		GroupCode: source.GroupCode, Namespace: "channel", AccountID: source.AccountID, ConversationID: source.ConversationID}, int64(arrival.ID)); err != nil {
		t.Fatal(err)
	}
	requireHistoryReceiptState(t, database, 7, source.ID, "pending")
	requireHistoryReceiptState(t, database, 7, arrival.ID, "pending")
	requireNoHistoryIsolation(t, database)
}

func TestAIReplyRecoveryHistoryUsesNaturalLatestInsteadOfOriginOrMaximumID(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "natural-source")
	historyReplyBoundary(t, database, ctx, source.ID)
	higherID := historyReplySource(t, database, ctx, 702, source.AccountID, source.ConversationID)
	if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, higherID.ID).
		UpdateColumn("sent_at", source.SentAt.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); err != nil || !isolated {
		t.Fatalf("必须按自然顺序隔离实际来源：%v %v", isolated, err)
	}
	if err := store.Enqueue(ctx, &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID,
		ConversationID: source.ConversationID, OriginKey: higherID.MsgID, NextAttemptAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var row model.AIReplyRecovery
	if err := database.Take(&row).Error; err != nil || row.Status != "review" {
		t.Fatalf("OriginKey 或最大 ID 不得替代自然顺序：%+v %v", row, err)
	}
	requireHistoryReceiptState(t, database, 7, higherID.ID, "pending")
}

func TestAIReplyRecoveryHistoryReviewWakeRollsBackWhenLatestChanges(t *testing.T) {
	database, ctx, store := historyReplyRepositoryFixture(t)
	source := historyReplySource(t, database, ctx, 701, "account-a", "wake-source-changed")
	historyReplyBoundary(t, database, ctx, source.ID)
	if isolated, err := store.IsolateHistoryReplySource(ctx, nil, &source, time.Now()); err != nil || !isolated {
		t.Fatalf("隔离失败：%v %v", isolated, err)
	}
	future := historyReplySource(t, database, ctx, 702, source.AccountID, source.ConversationID)
	var before model.AIReplyRecovery
	if err := database.Take(&before).Error; err != nil {
		t.Fatal(err)
	}
	changed := false
	if err := database.Callback().Update().After("gorm:update").Register("test:history_wake_source_changed", func(tx *gorm.DB) {
		if tx.Statement.Table == "ai_reply_recovery" && tx.RowsAffected == 1 && !changed {
			changed = true
			if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, future.ID).
				UpdateColumn("sent_at", source.SentAt.Add(-time.Hour)).Error; err != nil {
				tx.AddError(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Update().Remove("test:history_wake_source_changed") })
	if err := store.Enqueue(ctx, &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID,
		ConversationID: source.ConversationID, OriginKey: future.MsgID, NextAttemptAt: time.Now()}); !errors.Is(err, ErrReplyRecoverySourceChanged) {
		t.Fatalf("来源变化必须回滚唤醒：%v", err)
	}
	var after model.AIReplyRecovery
	if err := database.Take(&after).Error; err != nil || !changed || after.Status != "review" || after.Revision != before.Revision || after.OriginKey != before.OriginKey {
		t.Fatalf("来源变化后复核任务被改写：%+v %v", after, err)
	}
	requireHistoryReceiptState(t, database, 7, source.ID, "review")
	requireHistoryReceiptState(t, database, 7, future.ID, "pending")
}
