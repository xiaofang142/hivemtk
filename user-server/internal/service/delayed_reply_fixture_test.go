package service

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type claimedReplyFixture struct {
	database *gorm.DB
	service  *WebhookService
	ctx      context.Context
	sender   *lifecycleSenderStub
	outbound *model.MessageHub
	claim    *model.DelayedOutboundReply
}

func persistReplyBatchSource(t *testing.T, database *gorm.DB, service *WebhookService, ctx context.Context, channel WebhookChannel, accountID string) (*model.MessageHub, *replyMessageBatchClaim) {
	t.Helper()
	account, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	isGroup := channel != ChannelWhatsapp
	conversationID, groupID, senderID := "reply-conversation", "reply-group", "reply-customer"
	if !isGroup {
		conversationID, groupID, senderID = "15550001001", "", "15550001001"
	}
	batchConversation := conversationID
	if isGroup {
		batchConversation = groupID
	}
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: uint(account), GroupCode: string(channel), Namespace: AccountNamespaceChannel, AccountID: accountID, IsGroup: isGroup, ConversationID: batchConversation}
	batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
	ingress := &InboxIngressService{hubRepo: service.messageHubRepo, cache: service.ingressSvc.cache}
	persist := func(eventID, content string) *model.MessageHub {
		t.Helper()
		event := &model.MessageEvent{
			GroupCode: identity.GroupCode, EventID: eventID, ConversationID: conversationID, GroupID: groupID, IsGroup: isGroup,
			SenderID: senderID, SenderType: "customer", MsgType: "text", Content: content, Timestamp: time.Now(),
			Extra: model.JSONMap{"account_id": accountID, "account_namespace": identity.Namespace, "custom_extra": "preserve"},
		}
		if err := ingress.persistMessage(ctx, event); err != nil {
			t.Fatal(err)
		}
		var source model.MessageHub
		if err := database.WithContext(ctx).Where("account_id = ? AND msg_id = ? AND direction = 'inbound'", accountID, eventID).First(&source).Error; err != nil {
			t.Fatal(err)
		}
		turn := tracing.BusinessTurnID(source.TenantID, source.GroupCode, accountID, event.ConversationID, eventID)
		if source.Extra["turn_id"] != turn || source.Extra["account_namespace"] != identity.Namespace || source.Status != "received" {
			t.Fatal("入站未形成可信的业务轮次和账号范围")
		}
		if err := batches.Register(ctx, identity, int64(source.ID)); err != nil {
			t.Fatal(err)
		}
		return &source
	}
	first := persist("counted-inbound", "第一条合成咨询")
	source := persist("reply-inbound", "第二条合成咨询")
	batch, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 1 || batch.MessageIDs[0] != fmt.Sprint(first.ID) || first.ID == source.ID {
		t.Fatalf("本轮应只消费较早的计数收据，错误 %v", err)
	}
	return source, &replyMessageBatchClaim{repository: batches, identity: identity, batch: batch}
}

func claimDelayedReplyForTest(t *testing.T, channel WebhookChannel, kind string) claimedReplyFixture {
	t.Helper()
	if kind != model.DelayedKindSendRetry {
		t.Fatalf("执行租约夹具只接受合法 send_retry，收到 %q", kind)
	}
	if bridgeOutboxCapable(channel) {
		useLegacyBridgeFixture(t)
	}
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc.cache = newIsolatedCacheForTest(t)
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(channel), "reply-fixture")
	seedCanonicalAccountReplyPolicy(t, database, tenant.DefaultTenantID, accountID, 71)
	correlationID := "reply-" + kind
	ctx := OutboundCorrelationToContext(outboundParityContext(t, tenant.DefaultTenantID, channel, accountID), correlationID)
	source, batch := persistReplyBatchSource(t, database, service, ctx, channel, accountID)
	staging, err := service.accountReplyContext(ctx, messagePolicyScope(source.GroupCode, accountID, source.IsGroup, source.Extra))
	if err != nil {
		t.Fatal(err)
	}
	staging = context.WithValue(staging, replyMessageBatchClaimContextKey{}, batch)
	payload := &ParsedPayload{EventID: "stage-" + correlationID, Sender: source.SenderID}
	releaseReplyClaimForTest(t, payload.EventID)
	sender := &lifecycleSenderStub{}
	service.senders[channel] = sender
	service.senders[WebhookChannel(normalizeServiceGroupCode(string(channel)))] = sender
	sender.err = retryableSendErr()
	accepted, sendErr := service.sendOutbound(staging, channel, accountID, payload, "合成回复", source, nil)
	if accepted || sendErr == nil || sender.calls != 1 || !batch.consumed.Load() {
		t.Fatalf("首次处理异常，类别 %s，受理 %v，错误 %v，调用 %d，批次消费 %v", kind, accepted, sendErr, sender.calls, batch.consumed.Load())
	}
	row := readOutboundParityRow(t, database, channel, correlationID)
	if row.Status != OutboundStatusPending || quietHoursHeld(row) || row.Extra["source_message_id"] != source.MsgID || row.Extra["turn_id"] != source.Extra["turn_id"] || row.Extra["reply_message_batch_id"] != batch.batch.BatchID {
		t.Fatal("正式出站未保留生成来源、批次或隔离状态")
	}
	task, err := service.delayedRepo.FindByCorrelationID(ctx, source.TenantID, correlationID)
	if err != nil || task == nil || task.Kind != kind || task.Status != model.DelayedStatusPending || task.Origin != string(OutboundOriginAI) || task.IsGroup != source.IsGroup || task.GroupID != source.GroupID || task.HubExtra["custom_extra"] != "preserve" || task.Content != row.Content {
		t.Fatalf("未生成同一身份、范围和正文的待处理任务，错误 %v", err)
	}
	seedReplayAISession(t, database, ctx, task)
	if err := database.WithContext(ctx).Model(task).Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	claimed, err := service.delayedRepo.ClaimForReplay(ctx, task.ID, task.GroupCode, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed == nil || claimed.ID != task.ID || claimed.ClaimToken == "" || claimed.Status != model.DelayedStatusSending {
		t.Fatal("未取得原任务的执行租约")
	}
	releaseReplyClaimForTest(t, fmt.Sprintf("delayed-%d-%s", claimed.ID, claimed.ClaimToken))
	sender = &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
	service.senders[channel] = sender
	service.senders[WebhookChannel(normalizeServiceGroupCode(string(channel)))] = sender
	return claimedReplyFixture{database, service, ctx, sender, row, claimed}
}

func (fixture claimedReplyFixture) storedTask(t *testing.T) model.DelayedOutboundReply {
	t.Helper()
	var stored model.DelayedOutboundReply
	if err := fixture.database.WithContext(fixture.ctx).First(&stored, fixture.claim.ID).Error; err != nil {
		t.Fatal(err)
	}
	return stored
}
