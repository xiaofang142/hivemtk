package service

import (
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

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
				if err := f.database.WithContext(tenant.OnlyTenant(context.Background(), tenantID)).Where("tenant_id = ?", tenantID).Delete(record).Error; err != nil {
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
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: 1, Platform: source.Platform, Namespace: "channel", AccountID: source.AccountID, ConversationID: conversation}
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
			if err := f.database.Create(&model.MessageHub{TenantID: source.TenantID, Platform: source.Platform, AccountID: source.AccountID, ConversationID: source.ConversationID, MsgID: "follow-only", Direction: "outbound", MsgType: "follow_user", SentAt: time.Now()}).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.store.Enqueue(f.ctx, &model.AIReplyRecovery{Platform: source.Platform, AccountID: source.AccountID, ConversationID: source.ConversationID, OriginKey: "different-origin", Reason: reason, NextAttemptAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := f.worker.RunTenant(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			if f.trigger.called != 0 {
				t.Fatal("unknown history generated a reply")
			}
			row := f.loadRow(t, source.ConversationID)
			if row.Status != "review" || row.DeliveredAt != nil || row.ClaimToken != "" {
				t.Fatalf("unknown history must remain review: %+v", row)
			}
			var receipt model.ReplyMessageReceipt
			if err := f.database.Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil || receipt.State != "review" {
				t.Fatalf("unknown receipt must remain review: %+v %v", receipt, err)
			}
			var failure model.AgentWorkFailure
			if err := f.database.Take(&failure).Error; err != nil || failure.Status != "isolated" || failure.WorkID != fmt.Sprint(source.ID) || failure.NextAttemptAt != nil {
				t.Fatalf("source must be durably isolated: %+v %v", failure, err)
			}
			var reviews int64
			if err := f.database.Model(&model.AgentQualityReview{}).Where("status = ?", "pending").Count(&reviews).Error; err != nil || reviews != 1 {
				t.Fatalf("expected one pending review: %d %v", reviews, err)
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
				t.Fatal("invalid or held boundary must fail the pass")
			}
			if f.trigger.called != 0 || f.loadRow(t, source.ConversationID).Status != "pending" {
				t.Fatal("blocked pass must preserve pending work without generation")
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
		t.Fatalf("future threshold backlog must still flush: %d", f.trigger.called)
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
		t.Fatal("another tenant boundary changed normal recovery")
	}
}
