package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func delayedReplayTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t,
		&model.ChannelGroup{}, &model.ChannelAccount{}, &model.BridgeAccount{}, &model.CapabilitySourceBinding{},
		&model.MessageHub{}, &model.SessionMessage{}, &model.CustomerSession{}, &model.InboxConversation{},
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.DelayedOutboundReply{},
		&model.AgentQualityPolicy{}, &model.ReplyGroupGrant{},
	)
}

func installDelayedBridgeAuthorization(t *testing.T, task *model.DelayedOutboundReply) {
	t.Helper()
	priorEdition := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(priorEdition) })
	binding, evidence := localSubmitFixture(t, capregistry.SubmissionSourceBridge, task.GroupCode, task.AccountID, "message.text.send", capregistry.ModeBridge)
	binding.Key.TenantID, evidence.TenantID = task.TenantID, task.TenantID
	ingress := NewInboxIngressService(func(ctx context.Context, platform, accountID, msgType string, now time.Time) error {
		ctx = capregistry.WithCellEvidence(capregistry.WithSubmissionBinding(ctx, binding), evidence)
		return capregistry.AuthorizeBridgeSubmission(ctx, platform, accountID, msgType, now)
	})
	priorIngress := GlobalInboxIngressService()
	SetGlobalInboxIngressService(ingress)
	t.Cleanup(func() { SetGlobalInboxIngressService(priorIngress) })
}

func seedDelayedAIOutbound(t *testing.T, database *gorm.DB, ctx context.Context, channel WebhookChannel, conversationID, content, kind string, cards ...model.RichCard) *model.MessageHub {
	t.Helper()
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenantID == 0 || tenant.IsSystemScope(ctx) {
		t.Fatal("合成延迟回复需要明确的租户")
	}
	accountID := seedCanonicalOutboundAccount(t, database, tenantID, string(channel), "delayed-"+conversationID)
	seedCanonicalAccountReplyPolicy(t, database, tenantID, accountID, 71)
	account, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	source := &model.MessageHub{
		TenantID: tenantID, GroupCode: normalizeServiceGroupCode(string(channel)), AccountID: accountID, ConversationID: conversationID,
		MsgID: "in-" + conversationID, Direction: "inbound", Status: "received", MsgType: model.MsgTypeText,
		SenderID: "sender-" + conversationID, Content: "合成咨询", SentAt: time.Now().Add(-time.Minute),
		Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel, "ingress_entry": "gateway"},
	}
	source.Extra["turn_id"] = tracing.BusinessTurnID(tenantID, source.GroupCode, accountID, conversationID, source.MsgID)
	messages := repository.NewMessageHubRepositoryWithDB(database)
	if err := messages.Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	identity := repository.ReplyMessageBatchIdentity{
		CanonicalAccountID: uint(account), GroupCode: source.GroupCode, Namespace: AccountNamespaceChannel,
		AccountID: accountID, ConversationID: conversationID,
	}
	batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
	if err := batches.Register(ctx, identity, int64(source.ID)); err != nil {
		t.Fatal(err)
	}
	batch, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 1 || batch.MessageIDs[0] != strconv.FormatUint(uint64(source.ID), 10) {
		t.Fatalf("未认领本次入站的回复批次，错误 %v", err)
	}
	source.Extra["reply_message_batch_id"] = batch.BatchID
	original, err := newOutboundLifecycle(messages).Begin(OutboundCorrelationToContext(ctx, "reply-"+conversationID), outboundLifecycleRequest{
		Channel: channel, AccountID: accountID, Content: content, Source: source, Origin: OutboundOriginAI, SessionID: outboundSessionIDFromContext(ctx),
		QuietHoursDeferred: kind == model.DelayedKindQuietHours, Cards: cards,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := batches.Consume(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
		t.Fatal(err)
	}
	return original
}

func seedPendingAIReplay(t *testing.T, database *gorm.DB, ctx context.Context, conversationID, content, kind string, sendAt time.Time, cards ...model.RichCard) (*model.MessageHub, *model.DelayedOutboundReply) {
	t.Helper()
	if kind != model.DelayedKindSendRetry {
		t.Fatalf("可执行延迟回复必须为 send_retry，收到 %q", kind)
	}
	original := seedDelayedAIOutbound(t, database, ctx, ChannelDouyin, conversationID, content, kind, cards...)
	ctx = OutboundCorrelationToContext(ctx, hubCorrelationID(original.Extra))
	task := newDelayedOutboundRecord(ctx, ChannelDouyin, original.AccountID, nil, original.Content, original, cards, kind)
	task.SendAt = sendAt.Truncate(time.Microsecond)
	tasks := repository.NewDelayedOutboundRepositoryWithDB(database)
	err := tasks.CreatePending(ctx, task)
	if err != nil || task.ID == 0 {
		t.Fatalf("未能暂存延迟回复，错误 %v", err)
	}
	return original, task
}

func seedRetiredQuietHoursReply(t *testing.T, database *gorm.DB, ctx context.Context, channel WebhookChannel, conversationID string, sendAt time.Time) (*model.MessageHub, *model.DelayedOutboundReply) {
	t.Helper()
	original := seedDelayedAIOutbound(t, database, ctx, channel, conversationID, "已退役静默回复不得补投", model.DelayedKindQuietHours)
	ctx = OutboundCorrelationToContext(ctx, hubCorrelationID(original.Extra))
	task := newDelayedOutboundRecord(ctx, channel, original.AccountID, nil, original.Content, original, nil, model.DelayedKindQuietHours)
	task.SendAt = sendAt.Truncate(time.Microsecond)
	if err := repository.NewDelayedOutboundRepositoryWithDB(database).CreatePending(ctx, task); err != nil {
		t.Fatalf("构造历史静默记录失败：%v", err)
	}
	return original, task
}

func assertDelayedBridgeClaim(t *testing.T, database *gorm.DB, ctx context.Context, original *model.MessageHub, wantClaim bool) {
	t.Helper()
	messages := repository.NewMessageHubRepositoryWithDB(database)
	rows, err := messages.ClaimPendingOutbound(ctx, original.GroupCode, original.AccountID, 2, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !wantClaim {
		if len(rows) != 0 {
			t.Fatalf("隔离期间不应有可认领的出站，得到 %d 条", len(rows))
		}
		return
	}
	if len(rows) != 1 || rows[0].ID != original.ID || rows[0].MsgID != original.MsgID || rows[0].Content != original.Content ||
		rows[0].Status != "inflight" || quietHoursHeld(&rows[0]) || rows[0].IsAIReply != original.IsAIReply ||
		rows[0].TenantID != original.TenantID || rows[0].ReceiverID != original.ReceiverID || rows[0].PushAttempts != 1 ||
		rows[0].Extra["source_message_id"] != original.Extra["source_message_id"] || rows[0].Extra["reply_message_batch_id"] != original.Extra["reply_message_batch_id"] {
		t.Fatalf("应只认领同租户同来源同批次的原出站 %d，取得 %d 条", original.ID, len(rows))
	}
}
