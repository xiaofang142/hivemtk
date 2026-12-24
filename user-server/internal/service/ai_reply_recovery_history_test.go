package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type historyBoundaryReadFailureStore struct {
	*repository.AIReplyRecoveryRepository
}

func (s *historyBoundaryReadFailureStore) CheckReplyRecoveryHistoryBoundary(context.Context) error {
	return errors.New("tenant boundary query unavailable")
}

func historyRecoveryFixture(t *testing.T, conversation string, age time.Duration) (*aiReplyRecoveryFixture, model.MessageHub) {
	t.Helper()
	ingress := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "douyin", "acc-1",
		&model.AIReplyRecovery{}, &model.CustomerSession{}, &model.ConversationMessageDisposition{}, &model.MessageTrace{},
		&model.TenantConfigParam{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{})
	store := repository.NewAIReplyRecoveryRepository(ingress.database)
	f := &aiReplyRecoveryFixture{replyIngressFixture: ingress, worker: NewAIReplyRecoveryWorker(store, ingress.svc), store: store}
	t.Cleanup(func() {
		for _, tenantID := range []uint{1, 2} {
			for _, record := range []any{&model.TenantConfigParam{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{}} {
				if err := f.database.WithContext(tenant.OnlyTenant(f.ctx, tenantID)).Where("tenant_id = ?", tenantID).Delete(record).Error; err != nil {
					t.Errorf("清理历史专项合成租户 %d 的 %T 失败：%v", tenantID, record, err)
				}
			}
		}
	})
	f.seedInbound(t, conversation, time.Now().Add(-age), nil)
	var source model.MessageHub
	if err := f.database.Where("conversation_id = ? AND direction = ?", conversation, "inbound").Take(&source).Error; err != nil {
		t.Fatal(err)
	}
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: 1, GroupCode: source.GroupCode, Namespace: "channel", AccountID: source.AccountID, ConversationID: conversation}
	if err := repository.NewReplyMessageBatchRepositoryWithDB(f.database).Register(f.ctx, identity, int64(source.ID)); err != nil {
		t.Fatal(err)
	}
	return f, source
}

func seedHistoryBoundary(t *testing.T, f *aiReplyRecoveryFixture, tenantID uint, value string) {
	t.Helper()
	if err := f.database.Create(&model.TenantConfigParam{TenantID: tenantID, Group: "smart_cs", Key: "reply_recovery_history_boundary", Value: value}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAIReplyRecovery_HistoryUnknownIsReviewBeforeWindowOrSkip(t *testing.T) {
	for _, reason := range []string{"reply_message_threshold_wait", "reply_semaphore_timeout"} {
		t.Run(reason, func(t *testing.T) {
			f, source := historyRecoveryFixture(t, "history-unknown", time.Hour)
			seedHistoryBoundary(t, f, source.TenantID, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, source.ID))
			if err := f.database.Create(&model.MessageHub{TenantID: source.TenantID, GroupCode: source.GroupCode, AccountID: source.AccountID, ConversationID: source.ConversationID, MsgID: "follow-only", Direction: "outbound", MsgType: "follow_user", SentAt: time.Now()}).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.store.Enqueue(f.ctx, &model.AIReplyRecovery{GroupCode: source.GroupCode, AccountID: source.AccountID, ConversationID: source.ConversationID, OriginKey: "different-origin", Reason: reason, NextAttemptAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := f.worker.RunTenant(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			if f.trigger.called != 0 {
				t.Fatal("未知历史不得生成回复")
			}
			row := f.loadRow(t, source.ConversationID)
			if row.Status != "review" || row.DeliveredAt != nil || row.ClaimToken != "" {
				t.Fatalf("未知历史必须保留复核状态：%+v", row)
			}
			var receipt model.ReplyMessageReceipt
			if err := f.database.Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil || receipt.State != "review" {
				t.Fatalf("未知来源收据必须保留复核状态：%+v %v", receipt, err)
			}
			var failure model.AgentWorkFailure
			if err := f.database.Take(&failure).Error; err != nil || failure.Status != "isolated" || failure.WorkID != fmt.Sprint(source.ID) || failure.NextAttemptAt != nil {
				t.Fatalf("实际来源必须持久隔离：%+v %v", failure, err)
			}
			var reviews int64
			if err := f.database.Model(&model.AgentQualityReview{}).Where("status = ?", "pending").Count(&reviews).Error; err != nil || reviews != 1 {
				t.Fatalf("应仅有一条待复核记录：%d %v", reviews, err)
			}
		})
	}
}

func TestAIReplyRecovery_HistoryBoundaryHoldAndInvalidBlockPass(t *testing.T) {
	for _, value := range []string{`{"version":1,"phase":"hold","max_hub_id":"0"}`, `{}`, `{"version":2,"phase":"frozen","max_hub_id":"9"}`, `{"version":1,"phase":"frozen","max_hub_id":9}`} {
		t.Run(value, func(t *testing.T) {
			f, source := historyRecoveryFixture(t, "boundary-blocked", 0)
			seedHistoryBoundary(t, f, source.TenantID, value)
			f.seedTask(t, source.ConversationID)
			if _, err := f.worker.RunTenant(f.ctx); err == nil {
				t.Fatal("无效边界或 hold 必须阻断本轮")
			}
			if f.trigger.called != 0 || f.loadRow(t, source.ConversationID).Status != "pending" {
				t.Fatal("被阻断的轮次必须保留 pending 且不得生成")
			}
		})
	}
}

func TestAIReplyRecovery_HistoryBoundaryAllowsFutureBacklog(t *testing.T) {
	f, source := historyRecoveryFixture(t, "future-backlog", time.Hour)
	seedHistoryBoundary(t, f, source.TenantID, `{"version":1,"phase":"frozen","max_hub_id":"0"}`)
	if err := f.database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", source.ID).UpdateColumn("created_at", time.Now().Add(-3*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 1 {
		t.Fatalf("未来阈值积压仍须冲刷，实际生成次数 %d", f.trigger.called)
	}
}

func TestAIReplyRecovery_HistoryBoundaryDoesNotApplyAnotherTenant(t *testing.T) {
	f, source := historyRecoveryFixture(t, "unconfigured-tenant", 0)
	seedHistoryBoundary(t, f, source.TenantID+1, `{"version":1,"phase":"hold","max_hub_id":"0"}`)
	f.seedTask(t, source.ConversationID)
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 1 {
		t.Fatal("其他租户的边界不得影响正常补偿")
	}
}

func TestAIReplyRecovery_HistoryBoundaryReadFailurePreservesPass(t *testing.T) {
	f, source := historyRecoveryFixture(t, "boundary-read-error", 0)
	f.seedTask(t, source.ConversationID)
	f.worker.store = &historyBoundaryReadFailureStore{AIReplyRecoveryRepository: f.store}
	if _, err := f.worker.RunTenant(f.ctx); err == nil {
		t.Fatal("边界读取失败必须停止本轮")
	}
	if f.trigger.called != 0 || f.loadRow(t, source.ConversationID).Status != "pending" {
		t.Fatal("边界失败不得改写 pending 任务")
	}
}

func TestAIReplyRecovery_HistoryFutureSourceKeepsFIFOCountingSeparate(t *testing.T) {
	f, counted := historyRecoveryFixture(t, "future-source-old-count", time.Hour)
	seedHistoryBoundary(t, f, counted.TenantID, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, counted.ID))
	newEvent := f.inbound("actual-future-source", counted.ConversationID, "new source content", time.Now())
	f.registerInbound(t, newEvent)
	if err := f.database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", counted.ID).
		UpdateColumn("created_at", time.Now().Add(-3*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 1 || f.trigger.lastContent != newEvent.Content || f.claim == nil || f.claim.batch == nil ||
		len(f.claim.batch.MessageIDs) != 1 || f.claim.batch.MessageIDs[0] != fmt.Sprint(counted.ID) {
		t.Fatalf("FIFO 计数不得替代实际生成来源：trigger=%+v claim=%+v", f.trigger, f.claim)
	}
	f.requirePendingReceipt(t, newEvent)
	var failures int64
	if err := f.database.Model(&model.AgentWorkFailure{}).Count(&failures).Error; err != nil || failures != 0 {
		t.Fatalf("FIFO 成员与实际来源不同不得判为失败：%d %v", failures, err)
	}
}

func TestAIReplyRecovery_HistoryTerminalPrecedesIsolation(t *testing.T) {
	for _, outcome := range []string{"handoff", "no_reply", "no_answer"} {
		t.Run(outcome, func(t *testing.T) {
			f, source := historyRecoveryFixture(t, "history-terminal-"+outcome, time.Hour)
			seedHistoryBoundary(t, f, source.TenantID, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, source.ID))
			if err := f.database.Create(&model.MessageTrace{TenantID: source.TenantID, GroupCode: source.GroupCode, AccountID: source.AccountID,
				ConversationID: source.ConversationID, MsgID: source.MsgID, Node: "ai_result", Status: "skipped",
				Output: fmt.Sprintf(`{"outcome":%q,"send_accepted":false,"enqueued":false}`, outcome)}).Error; err != nil {
				t.Fatal(err)
			}
			f.seedTask(t, source.ConversationID)
			if _, err := f.worker.RunTenant(f.ctx); err != nil {
				t.Fatal(err)
			}
			var receipt model.ReplyMessageReceipt
			if err := f.database.Where("hub_id = ?", source.ID).Take(&receipt).Error; err != nil || receipt.State != "skipped" {
				t.Fatalf("可信终态对应收据必须关闭：%+v %v", receipt, err)
			}
			if f.trigger.called != 0 || f.loadRow(t, source.ConversationID).Status != "delivered" {
				t.Fatal("可信终态不得生成或保留未知状态")
			}
			var reviews int64
			if err := f.database.Model(&model.AgentQualityReview{}).Count(&reviews).Error; err != nil || reviews != 0 {
				t.Fatalf("可信终态不得进入未知历史复核：%d %v", reviews, err)
			}
		})
	}
}

func TestAIReplyRecovery_HistoryLatestUnknownSupersedesHandoff(t *testing.T) {
	for _, output := range []string{`{"outcome":"unknown","send_accepted":false,"enqueued":false}`, `{"outcome":"handoff"}`, `{`} {
		t.Run(output, func(t *testing.T) {
			f, source := historyRecoveryFixture(t, "history-latest-unknown", time.Hour)
			seedHistoryBoundary(t, f, source.TenantID, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, source.ID))
			for _, result := range []string{`{"outcome":"handoff","send_accepted":false,"enqueued":false}`, output} {
				if err := f.database.Create(&model.MessageTrace{TenantID: source.TenantID, GroupCode: source.GroupCode, AccountID: source.AccountID,
					ConversationID: source.ConversationID, MsgID: source.MsgID, Node: "ai_result", Status: "skipped", Output: result}).Error; err != nil {
					t.Fatal(err)
				}
			}
			f.seedTask(t, source.ConversationID)
			if _, err := f.worker.RunTenant(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.trigger.called != 0 || f.loadRow(t, source.ConversationID).Status != "review" {
				t.Fatal("最新未知结果必须进入复核")
			}
		})
	}
}
