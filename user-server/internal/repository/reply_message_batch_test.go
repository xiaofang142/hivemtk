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
	identity := ReplyMessageBatchIdentity{CanonicalAccountID: 91, Platform: "qq", Namespace: "platform", AccountID: "41", ConversationID: "group", IsGroup: true}
	return database, ctx, identity, NewReplyMessageBatchRepositoryWithDB(database)
}

func createReplyBatchMessage(t *testing.T, ctx context.Context, hubRepository *MessageHubRepository, id int64, identity ReplyMessageBatchIdentity) {
	t.Helper()
	hub := &model.MessageHub{
		ID: uint(id), TenantID: tenant.WriteTenantID(ctx), Platform: identity.Platform, AccountID: identity.AccountID,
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
	if next, err := repository.Claim(ctx, identity, 2, time.Minute); err != nil || next != nil {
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
	if err := repository.Consume(ctx, identity, retry.BatchID, retry.LeaseToken, 700); err != nil {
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
