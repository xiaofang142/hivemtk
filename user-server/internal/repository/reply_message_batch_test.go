package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func replyBatchFixture(t *testing.T) (*gorm.DB, context.Context, ReplyMessageBatchIdentity, ReplyMessageBatchRepository) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := ReplyMessageBatchIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: "platform", AccountID: "41", ConversationID: "group", IsGroup: true}
	return database, ctx, identity, NewReplyMessageBatchRepositoryWithDB(database)
}

func createReplyBatchMessage(t *testing.T, ctx context.Context, hubRepository *MessageHubRepository, id int64, identity ReplyMessageBatchIdentity) {
	t.Helper()
	hub := &model.MessageHub{
		ID: uint(id), TenantID: tenant.WriteTenantID(ctx), GroupCode: identity.GroupCode, AccountID: identity.AccountID,
		MsgID: fmt.Sprintf("reply-batch-%d", id), Direction: "inbound", MsgType: "text", Content: "customer message",
		ConversationID: identity.ConversationID, IsGroup: identity.IsGroup, GroupID: identity.ConversationID,
		Extra: model.JSONMap{"account_namespace": identity.Namespace},
	}
	if err := hubRepository.Create(ctx, hub); err != nil {
		t.Fatal(err)
	}
}

func TestReplyMessageBatch_FreezesThresholdAndRetriesSameMessages(t *testing.T) {
	database, ctx, identity, repository := replyBatchFixture(t)
	hubRepository := NewMessageHubRepositoryWithDB(database)
	for _, id := range []int64{101, 102, 103} {
		createReplyBatchMessage(t, ctx, hubRepository, id, identity)
		if err := repository.Register(ctx, identity, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.Register(ctx, identity, 101); err != nil {
		t.Fatal(err)
	}
	first, err := repository.Claim(ctx, identity, 2, time.Minute)
	if err != nil || first == nil || len(first.MessageIDs) != 2 {
		t.Fatalf("claim threshold batch: batch=%+v err=%v", first, err)
	}
	if next, err := repository.Claim(ctx, identity, 2, time.Minute); err != ErrReplyMessageBatchBusy || next != nil {
		t.Fatalf("claimed an active batch twice: batch=%+v err=%v", next, err)
	}
	createReplyBatchMessage(t, ctx, hubRepository, 104, identity)
	if err := repository.Register(ctx, identity, 104); err != nil {
		t.Fatal(err)
	}
	if err := repository.Release(ctx, identity, first.BatchID, first.LeaseToken); err != nil {
		t.Fatal(err)
	}
	retry, err := repository.Claim(ctx, identity, 100, time.Minute)
	if err != nil || retry == nil || retry.BatchID != first.BatchID || retry.LeaseToken == first.LeaseToken || len(retry.MessageIDs) != 2 {
		t.Fatalf("retry changed frozen batch: batch=%+v err=%v", retry, err)
	}
	if err := repository.Consume(ctx, identity, retry.BatchID, retry.LeaseToken); err != nil {
		t.Fatal(err)
	}
	var receipts []model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Order("hub_id").Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 4 || receipts[0].State != "consumed" || receipts[1].State != "consumed" || receipts[2].State != "pending" || receipts[3].State != "pending" {
		t.Fatalf("consume crossed frozen boundary: %+v", receipts)
	}
	next, err := repository.Claim(ctx, identity, 2, time.Minute)
	if err != nil || next == nil || next.BatchID == retry.BatchID || len(next.MessageIDs) != 2 || next.MessageIDs[0] != "103" || next.MessageIDs[1] != "104" {
		t.Fatalf("next batch missed in-flight arrivals: batch=%+v err=%v", next, err)
	}
}

func TestReplyMessageBatch_RejectsIdentityMismatch(t *testing.T) {
	database, ctx, identity, repository := replyBatchFixture(t)
	hubRepository := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, hubRepository, 201, identity)
	wrongIdentity := identity
	wrongIdentity.ConversationID = "other-group"
	if err := repository.Register(ctx, wrongIdentity, 201); err == nil {
		t.Fatal("registered an inbound message under another conversation")
	}
}

func TestReplyMessageBatch_DeliveryEvidenceUsesOneClock(t *testing.T) {
	for _, skew := range []time.Duration{-time.Second, time.Second} {
		t.Run(skew.String(), func(t *testing.T) {
			database, ctx, identity, _ := replyBatchFixture(t)
			application := database.Session(&gorm.Session{NowFunc: func() time.Time { return time.Now().Add(skew) }})
			messages := NewMessageHubRepositoryWithDB(application)
			batches := NewReplyMessageBatchRepositoryWithDB(application)
			createReplyBatchMessage(t, ctx, messages, 401, identity)
			if err := batches.Register(ctx, identity, 401); err != nil {
				t.Fatal(err)
			}
			batch, err := batches.Claim(ctx, identity, 1, time.Minute)
			if err != nil || batch == nil {
				t.Fatalf("claim: %v", err)
			}
			outbound, err := messages.PrepareOutbound(ctx, &model.MessageHub{
				GroupCode: identity.GroupCode, AccountID: identity.AccountID, ConversationID: identity.ConversationID,
				Direction: "outbound", MsgID: "qq-out-clock", MsgType: "text", IsAIReply: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := batches.Consume(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
				t.Fatal(err)
			}
			var completed model.ReplyMessageBatch
			var receipt model.ReplyMessageReceipt
			if err := database.WithContext(ctx).Where("batch_id = ?", batch.BatchID).Take(&completed).Error; err != nil {
				t.Fatal(err)
			}
			if err := database.WithContext(ctx).Where("hub_id = ?", 401).Take(&receipt).Error; err != nil {
				t.Fatal(err)
			}
			source, err := messages.GetByID(ctx, 401)
			if err != nil {
				t.Fatal(err)
			}
			if source.CreatedAt.After(receipt.CreatedAt) || receipt.CreatedAt.After(batch.CreatedAt) || batch.CreatedAt.After(outbound.CreatedAt) ||
				outbound.CreatedAt.UnixMilli() > completed.ConsumedAt || completed.ConsumedAt != completed.LeaseUntil.UnixMilli() {
				t.Fatalf("inbound=%v receipt=%v batch=%v outbound=%v consumed=%d lease end=%v", source.CreatedAt, receipt.CreatedAt, batch.CreatedAt, outbound.CreatedAt, completed.ConsumedAt, completed.LeaseUntil)
			}
		})
	}
}

func TestReplyMessageBatch_ExpiredHistoricLeasePreservesReceiptsAndAdvances(t *testing.T) {
	database, ctx, identity, batches := replyBatchFixture(t)
	messages := NewMessageHubRepositoryWithDB(database)
	for _, id := range []int64{301, 302} {
		createReplyBatchMessage(t, ctx, messages, id, identity)
		if err := batches.Register(ctx, identity, id); err != nil {
			t.Fatal(err)
		}
	}
	first, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := database.WithContext(ctx).Model(first).Updates(map[string]any{
		"created_at": time.Now().Add(-time.Hour), "lease_until": time.Now().Add(-time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	next, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || next == nil || next.BatchID == first.BatchID || len(next.MessageIDs) != 1 || next.MessageIDs[0] != "302" {
		t.Fatalf("expected fresh batch for 302, got %+v err=%v", next, err)
	}
	if err := batches.Consume(ctx, identity, first.BatchID, first.LeaseToken); err != ErrReplyMessageBatchLeaseLost {
		t.Fatalf("retired lease: %v", err)
	}
	var retired model.ReplyMessageBatch
	if err := database.WithContext(ctx).Where("batch_id = ?", first.BatchID).Take(&retired).Error; err != nil || retired.Status != "expired" || retired.LeaseToken != "" || retired.ConsumedAt != 0 {
		t.Fatalf("unexpected historic batch: %+v err=%v", retired, err)
	}
	var receipt model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("hub_id = ?", 301).Take(&receipt).Error; err != nil || receipt.State != "review" || receipt.BatchID != first.BatchID {
		t.Fatalf("historic evidence: %+v err=%v", receipt, err)
	}
	if err := batches.Consume(ctx, identity, next.BatchID, next.LeaseToken); err != nil {
		t.Fatal(err)
	}
}

func TestReplyMessageBatch_ConsumesWhenLeaseExpiredButTokenStillOwnsBatch(t *testing.T) {
	database, ctx, identity, batches := replyBatchFixture(t)
	messages := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, messages, 501, identity)
	if err := batches.Register(ctx, identity, 501); err != nil {
		t.Fatal(err)
	}
	batch, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil {
		t.Fatalf("claim: batch=%+v err=%v", batch, err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenant.WriteTenantID(ctx), batch.ScopeID, batch.BatchID).
		Update("lease_until", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := batches.Consume(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
		t.Fatalf("slow generation consume failed after lease expiry: %v", err)
	}
	var completed model.ReplyMessageBatch
	if err := database.WithContext(ctx).Where("batch_id = ?", batch.BatchID).Take(&completed).Error; err != nil {
		t.Fatal(err)
	}
	if completed.Status != "completed" || completed.LeaseToken != "" || completed.ConsumedAt == 0 {
		t.Fatalf("unexpected completed batch: %+v", completed)
	}
	var receipt model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("hub_id = ?", 501).Take(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.State != "consumed" || receipt.BatchID != batch.BatchID {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
}

func TestReplyMessageBatch_ReleasesExpiredLeaseWithMatchingToken(t *testing.T) {
	database, ctx, identity, batches := replyBatchFixture(t)
	messages := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, messages, 601, identity)
	if err := batches.Register(ctx, identity, 601); err != nil {
		t.Fatal(err)
	}
	batch, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil {
		t.Fatalf("claim: batch=%+v err=%v", batch, err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenant.WriteTenantID(ctx), batch.ScopeID, batch.BatchID).
		Update("lease_until", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := batches.Release(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
		t.Fatalf("release after lease expiry: %v", err)
	}
	next, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || next == nil || next.BatchID != batch.BatchID || next.LeaseToken == batch.LeaseToken {
		t.Fatalf("reclaim after expiry: batch=%+v err=%v", next, err)
	}
}

func TestReplyMessageBatch_PrivateClaimsStalePendingReceiptBelowThreshold(t *testing.T) {
	database, ctx, identity, repo := replyBatchFixture(t)
	identity.IsGroup = false
	identity.ConversationID = "private-chat"
	hubRepo := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, hubRepo, 501, identity)
	if err := repo.Register(ctx, identity, 501); err != nil {
		t.Fatal(err)
	}
	if batch, err := repo.Claim(ctx, identity, 2, time.Minute); err != nil || batch != nil {
		t.Fatalf("未超时单条私聊收据不应成批，batch=%+v err=%v", batch, err)
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", 501).
		UpdateColumn("created_at", time.Now().Add(-3*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	batch, err := repo.Claim(ctx, identity, 2, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 1 || batch.MessageIDs[0] != "501" {
		t.Fatalf("超时单条私聊收据应自动成批，batch=%+v err=%v", batch, err)
	}
}

func TestReplyMessageBatch_GroupStrictDoesNotFlushBelowThreshold(t *testing.T) {
	database, ctx, identity, repo := replyBatchFixture(t)
	hubRepo := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, hubRepo, 502, identity)
	if err := repo.Register(ctx, identity, 502); err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", 502).
		UpdateColumn("created_at", time.Now().Add(-3*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	batch, err := repo.Claim(ctx, identity, 2, time.Minute)
	if err != nil || batch != nil {
		t.Fatalf("群聊严格阈值下超时单条收据不得隐式成批，batch=%+v err=%v", batch, err)
	}
	createReplyBatchMessage(t, ctx, hubRepo, 503, identity)
	if err := repo.Register(ctx, identity, 503); err != nil {
		t.Fatal(err)
	}
	batch, err = repo.Claim(ctx, identity, 2, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 2 || batch.MessageIDs[0] != "502" || batch.MessageIDs[1] != "503" {
		t.Fatalf("达到群聊阈值后应一次认领两条，batch=%+v err=%v", batch, err)
	}
}

func TestReplyMessageBatch_ClearsNonRunningActiveBatch(t *testing.T) {
	database, ctx, identity, repo := replyBatchFixture(t)
	hubRepo := NewMessageHubRepositoryWithDB(database)
	createReplyBatchMessage(t, ctx, hubRepo, 701, identity)
	if err := repo.Register(ctx, identity, 701); err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.ReplyMessageScope{}).Where("tenant_id = ? AND canonical_account_id = ? AND group_code = ? AND account_id = ? AND conversation_id = ?", 7, identity.CanonicalAccountID, identity.GroupCode, identity.AccountID, identity.ConversationID).
		Update("active_batch_id", "missing-batch").Error; err != nil {
		t.Fatal(err)
	}
	batch, err := repo.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 1 || batch.MessageIDs[0] != "701" {
		t.Fatalf("非 running active batch 应清理后重新认领，batch=%+v err=%v", batch, err)
	}
}
