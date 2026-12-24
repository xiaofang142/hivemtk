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
	t.Run("单聊", func(t *testing.T) { verifyPersistedReplyThreshold(t, "", 2) })
	t.Run("群聊", func(t *testing.T) { verifyPersistedReplyThreshold(t, "group-1", 20) })
}

func verifyPersistedReplyThreshold(t *testing.T, groupID string, threshold int) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	trigger := &replyMessageBatchCapturingTrigger{}
	account := &model.ChannelAccount{
		ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(8),
		PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 2,
		GroupReplyEnabled: true, GroupReplyMessageThreshold: 20,
	}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
	service := &InboxIngressService{
		hubRepo:             repository.NewMessageHubRepositoryWithDB(database),
		replyMessageBatches: repository.NewReplyMessageBatchRepositoryWithDB(database),
		autoReplySvc:        &AutoReplyService{gate: gate},
		aiTrigger:           trigger,
	}

	conversationID := groupID
	if conversationID == "" {
		conversationID = "private-1"
	}
	started := time.Now().Add(-time.Minute)
	for index := 1; index <= threshold+1; index++ {
		eventIndex := index
		if index >= threshold {
			eventIndex--
		}
		event := &model.MessageEvent{
			EventID:        fmt.Sprintf("reply-threshold-%s-%d", conversationID, eventIndex),
			EventType:      model.EventTypeMessageReceived,
			GroupCode:      "qq",
			SenderID:       "customer-1",
			SenderType:     "customer",
			ConversationID: conversationID,
			GroupID:        groupID,
			IsGroup:        groupID != "",
			Content:        fmt.Sprintf("message %d", eventIndex),
			Timestamp:      started.Add(time.Duration(eventIndex) * time.Second),
			Extra:          map[string]any{"account_id": "41", "account_namespace": AccountNamespacePlatform},
		}
		if _, err := service.HandleIngressMessage(ctx, event); err != nil {
			t.Fatalf("HandleIngressMessage(%d) error: %v", index, err)
		}
		wantCalls := 0
		if eventIndex == threshold {
			wantCalls = 1
		}
		if trigger.called != wantCalls {
			t.Fatalf("after %d messages, trigger count = %d, want %d", index, trigger.called, wantCalls)
		}
		if index == threshold {
			var receiptCount int64
			if err := database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).Count(&receiptCount).Error; err != nil {
				t.Fatalf("count reply receipts after duplicate: %v", err)
			}
			if receiptCount != int64(threshold-1) {
				t.Fatalf("收到重复消息后的收据数为 %d，期望 %d", receiptCount, threshold-1)
			}
		}
	}
	claim := replyMessageBatchClaimFromContext(trigger.ctx)
	if claim == nil || claim.batch == nil || claim.identity.IsGroup != (groupID != "") || len(claim.batch.MessageIDs) != threshold {
		t.Fatalf("触发时应携带对应会话的 %d 条消息，实际 %+v", threshold, claim)
	}
	var receipts []model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("batch_id = ?", claim.batch.BatchID).Order("hub_id").Find(&receipts).Error; err != nil || len(receipts) != threshold {
		t.Fatalf("批次收据数为 %d，期望 %d，错误 %v", len(receipts), threshold, err)
	}
	for index, receipt := range receipts {
		if claim.batch.MessageIDs[index] != fmt.Sprint(receipt.HubID) {
			t.Fatalf("批次第 %d 条消息与持久化收据不匹配", index+1)
		}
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
		identity:   repository.ReplyMessageBatchIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: "channel", AccountID: "41", ConversationID: "conv-release"},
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

func (c *replyBatchReleaseCounter) Consume(context.Context, repository.ReplyMessageBatchIdentity, string, string) error {
	return nil
}
