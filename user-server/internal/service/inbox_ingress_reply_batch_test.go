package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestInboxIngress_ReplyThresholdTriggersOnlyAfterPersistedBatch(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	trigger := &replyMessageBatchCapturingTrigger{}
	account := &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(8), PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 2}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
	service := &InboxIngressService{
		hubRepo:             repository.NewMessageHubRepositoryWithDB(database),
		replyMessageBatches: repository.NewReplyMessageBatchRepositoryWithDB(database),
		autoReplySvc:        &AutoReplyService{gate: gate},
		aiTrigger:           trigger,
	}

	for index := 1; index <= 3; index++ {
		eventIndex := index
		if index == 2 {
			eventIndex = 1
		}
		event := &model.MessageEvent{
			EventID:        fmt.Sprintf("reply-threshold-%d", eventIndex),
			EventType:      model.EventTypeMessageReceived,
			Channel:        "qq",
			SenderID:       "customer-1",
			SenderType:     "customer",
			ConversationID: "private-1",
			Content:        fmt.Sprintf("message %d", eventIndex),
			Timestamp:      time.Now().Add(time.Duration(eventIndex) * time.Second),
			Extra:          map[string]any{"account_id": "41", "account_namespace": AccountNamespacePlatform},
		}
		if _, err := service.HandleIngressMessage(ctx, event); err != nil {
			t.Fatalf("HandleIngressMessage(%d) error: %v", index, err)
		}
		wantCalls := 0
		if index == 3 {
			wantCalls = 1
		}
		if trigger.called != wantCalls {
			t.Fatalf("after %d messages, trigger count = %d, want %d", index, trigger.called, wantCalls)
		}
		if index == 2 {
			var receiptCount int64
			if err := database.Model(&model.ReplyMessageReceipt{}).Count(&receiptCount).Error; err != nil {
				t.Fatalf("count reply receipts after duplicate: %v", err)
			}
			if receiptCount != 1 {
				t.Fatalf("duplicate event created %d reply receipts, want 1", receiptCount)
			}
		}
	}
	claim := replyMessageBatchClaimFromContext(trigger.ctx)
	if claim == nil || claim.batch == nil || len(claim.batch.MessageIDs) != 2 {
		t.Fatalf("AI trigger context must carry the frozen two-message batch, got %+v", claim)
	}
}

type replyMessageBatchCapturingTrigger struct {
	called int
	ctx    context.Context
}

func (t *replyMessageBatchCapturingTrigger) TriggerInboundAI(ctx context.Context, _, _, _, _, _, _ string, _ ...TriggerInboundOption) {
	t.called++
	t.ctx = ctx
}

func TestTriggerInboundAI_ReleasesReplyBatchClaimWhenGenerationDoesNotStart(t *testing.T) {
	counter := &replyBatchReleaseCounter{}
	ctx := replyBatchClaimTestContext(counter)
	service := &WebhookService{}
	service.TriggerInboundAI(ctx, "qq", "41", "conv-release", "customer", "对方关注或回复你之前，最多只能发1条", "evt-release", WithAccountNamespace(AccountNamespaceChannel))
	if counter.releases != 1 {
		t.Fatalf("AI generation not started: release calls = %d, want 1", counter.releases)
	}
}

func TestTriggerInboundAI_KeepsConsumedReplyBatchClaim(t *testing.T) {
	counter := &replyBatchReleaseCounter{}
	ctx := replyBatchClaimTestContext(counter)
	claim := replyMessageBatchClaimFromContext(ctx)
	claim.consumed.Store(true)
	service := &WebhookService{}
	service.TriggerInboundAI(ctx, "qq", "41", "conv-release", "customer", "对方关注或回复你之前，最多只能发1条", "evt-release", WithAccountNamespace(AccountNamespaceChannel))
	if counter.releases != 0 {
		t.Fatalf("consumed reply batch must not be released, got %d release calls", counter.releases)
	}
}

func replyBatchClaimTestContext(counter *replyBatchReleaseCounter) context.Context {
	ctx := tenant.WithTenantID(context.Background(), 18)
	claim := &replyMessageBatchClaim{
		repository: counter,
		identity:   repository.ReplyMessageBatchIdentity{CanonicalAccountID: 91, Platform: "qq", Namespace: "channel", AccountID: "41", ConversationID: "conv-release"},
		batch:      &model.ReplyMessageBatch{BatchID: "batch-release", LeaseToken: "lease-release"},
	}
	return context.WithValue(ctx, replyMessageBatchClaimContextKey{}, claim)
}

type replyBatchReleaseCounter struct {
	releases int
}

func (c *replyBatchReleaseCounter) Register(context.Context, repository.ReplyMessageBatchIdentity, int64) error {
	return nil
}

func (c *replyBatchReleaseCounter) Claim(context.Context, repository.ReplyMessageBatchIdentity, int, time.Duration) (*model.ReplyMessageBatch, error) {
	return nil, nil
}

func (c *replyBatchReleaseCounter) Release(context.Context, repository.ReplyMessageBatchIdentity, string, string) error {
	c.releases++
	return nil
}

func (c *replyBatchReleaseCounter) Consume(context.Context, repository.ReplyMessageBatchIdentity, string, string, int64) error {
	return nil
}
