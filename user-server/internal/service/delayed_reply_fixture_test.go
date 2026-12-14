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
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: uint(account), Platform: string(channel), Namespace: AccountNamespaceChannel, AccountID: accountID, IsGroup: true, ConversationID: "reply-group"}
	batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
	ingress := &InboxIngressService{hubRepo: service.messageHubRepo, cache: service.ingressSvc.cache}
	persist := func(eventID, content string) *model.MessageHub {
		t.Helper()
		event := &model.MessageEvent{
			Channel: identity.Platform, EventID: eventID, ConversationID: "reply-conversation", GroupID: identity.ConversationID, IsGroup: true,
			SenderID: "reply-customer", SenderType: "customer", MsgType: "text", Content: content, Timestamp: time.Now(),
			Extra: model.JSONMap{"account_id": accountID, "account_namespace": identity.Namespace, "custom_extra": "preserve"},
		}
		if err := ingress.persistMessage(ctx, event); err != nil {
			t.Fatal(err)
		}
		var source model.MessageHub
		if err := database.WithContext(ctx).Where("account_id = ? AND msg_id = ? AND direction = 'inbound'", accountID, eventID).First(&source).Error; err != nil {
			t.Fatal(err)
		}
		turn := tracing.BusinessTurnID(source.TenantID, source.Platform, accountID, event.ConversationID, eventID)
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
	t.Cleanup(DisableAIQuietHoursForTest(true))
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
	staging, err := service.accountReplyContext(ctx, messagePolicyScope(source.Platform, accountID, true, source.Extra))
	if err != nil {
		t.Fatal(err)
	}
	staging = context.WithValue(staging, replyMessageBatchClaimContextKey{}, batch)
	payload := &ParsedPayload{EventID: "stage-" + correlationID, Sender: source.SenderID}
	releaseReplyClaimForTest(t, payload.EventID)
	sender := &lifecycleSenderStub{}
	service.senders[channel] = sender
	quiet := kind == model.DelayedKindQuietHours
	if quiet {
		storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	} else {
		sender.err = retryableSendErr()
	}
	accepted, sendErr := service.sendOutbound(staging, channel, accountID, payload, "合成回复", source, nil)
	storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
	if quiet && (!accepted || sendErr != nil || sender.calls != 0) || !quiet && (accepted || sendErr == nil || sender.calls != 1) || !batch.consumed.Load() {
		t.Fatalf("首次处理异常，类别 %s，受理 %v，错误 %v，调用 %d，批次消费 %v", kind, accepted, sendErr, sender.calls, batch.consumed.Load())
	}
	row := readOutboundParityRow(t, database, channel, correlationID)
	if row.Status != OutboundStatusPending || quietHoursHeld(row) != quiet || row.Extra["source_message_id"] != source.MsgID || row.Extra["turn_id"] != source.Extra["turn_id"] || row.Extra["reply_message_batch_id"] != batch.batch.BatchID {
		t.Fatal("正式出站未保留生成来源、批次或隔离状态")
	}
	task, err := service.delayedRepo.FindByCorrelationID(ctx, source.TenantID, correlationID)
	if err != nil || task == nil || task.Kind != kind || task.Status != model.DelayedStatusPending || task.Origin != string(OutboundOriginAI) || !task.IsGroup || task.GroupID != source.GroupID || task.HubExtra["custom_extra"] != "preserve" || task.Content != row.Content {
		t.Fatalf("未生成同一身份、范围和正文的待处理任务，错误 %v", err)
	}
	seedReplayAISession(t, database, ctx, task)
	if err := database.WithContext(ctx).Model(task).Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	var claimed *model.DelayedOutboundReply
	if quiet {
		claims, err := service.delayedRepo.PickDueForUpdate(ctx, time.Now(), 1)
		if err != nil || len(claims) != 1 {
			t.Fatalf("到期静默任务应可认领，取得 %d 条，错误 %v", len(claims), err)
		}
		claimed = &claims[0]
	} else {
		claimed, err = service.delayedRepo.ClaimForReplay(ctx, task.ID, task.Platform, accountID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if claimed == nil || claimed.ID != task.ID || claimed.ClaimToken == "" || claimed.Status != model.DelayedStatusSending {
		t.Fatal("未取得原任务的执行租约")
	}
	releaseReplyClaimForTest(t, fmt.Sprintf("delayed-%d-%s", claimed.ID, claimed.ClaimToken))
	sender = &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
	service.senders[channel] = sender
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
