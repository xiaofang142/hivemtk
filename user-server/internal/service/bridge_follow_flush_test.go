package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"
)

func seedFollowFlushAIReply(t *testing.T, ctx context.Context, svc *InboxIngressService, accountID, conversation, correlationID, content, status string, quietHours bool) *model.MessageHub {
	t.Helper()
	canonicalAccountID, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || canonicalAccountID == 0 {
		t.Fatalf("关注补发需要真实账号，实际 %q，错误 %v", accountID, err)
	}
	identity := repository.ReplyMessageBatchIdentity{
		CanonicalAccountID: uint(canonicalAccountID), GroupCode: string(ChannelXiaohongshu), Namespace: AccountNamespaceChannel,
		AccountID: accountID, ConversationID: conversation,
	}
	source := &model.MessageHub{
		TenantID: tenant.WriteTenantID(ctx), GroupCode: normalizeServiceGroupCode(identity.GroupCode), AccountID: identity.AccountID, ConversationID: conversation,
		MsgID: "in-" + correlationID, Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "cust", SentAt: time.Now().Add(-time.Minute),
		Extra: model.JSONMap{"account_namespace": identity.Namespace, "ingress_entry": "gateway"},
	}
	source.Extra["turn_id"] = tracing.BusinessTurnID(source.TenantID, source.GroupCode, source.AccountID, conversation, source.MsgID)
	if err := svc.hubRepo.Create(ctx, source); err != nil {
		t.Fatalf("写入积压回复来源失败: %v", err)
	}
	batches := svc.replyMessageBatches
	if err := batches.Register(ctx, identity, int64(source.ID)); err != nil {
		t.Fatalf("登记回复来源失败: %v", err)
	}
	batch, err := batches.Claim(ctx, identity, 1, time.Minute)
	if err != nil || batch == nil {
		t.Fatalf("认领回复批次失败: %v", err)
	}
	source.Extra["reply_message_batch_id"] = batch.BatchID
	reply, err := newOutboundLifecycle(svc.hubRepo).Begin(OutboundCorrelationToContext(ctx, correlationID), outboundLifecycleRequest{
		Channel: ChannelXiaohongshu, AccountID: identity.AccountID, Source: source, Content: content,
		Origin: OutboundOriginAI, QuietHoursDeferred: quietHours,
	})
	if err != nil {
		t.Fatalf("写入正式出站失败: %v", err)
	}
	if err := batches.Consume(ctx, identity, batch.BatchID, batch.LeaseToken); err != nil {
		t.Fatalf("消费回复批次失败: %v", err)
	}
	if status != OutboundStatusPending {
		reply.Status = status
		if status == OutboundStatusSendFailed {
			reply.PushAttempts = 9
			reply.PushError = "platform_limit"
			reply.Extra["outbound_protocol"] = 4
		}
		if err := svc.hubRepo.Update(ctx, reply); err != nil {
			t.Fatalf("预置回复状态 %s 失败: %v", status, err)
		}
	}
	return reply
}

func TestFlushConversationBacklog_RevivesAndMatures(t *testing.T) {
	database := delayedReplayTestDB(t)
	previousConfig := GlobalConfigParam()
	config := &ConfigParamService{cache: map[string]paramEntry{}, loaded: map[string]bool{}, nowFn: time.Now}
	for _, prefix := range []string{"", tenantCachePrefix(18)} {
		config.cache[prefix+"bridge."+FollowFlushBacklogParam] = paramEntry{value: "true", expiresAt: time.Now().Add(time.Hour)}
	}
	SetGlobalForTest(config)
	t.Cleanup(func() { SetGlobalForTest(previousConfig) })
	svc := NewInboxIngressService()
	ctx := customEditionContext(tenant.WithTenantID(context.Background(), 18))
	accountID := seedCanonicalOutboundAccount(t, database, 18, string(ChannelXiaohongshu), "follow-flush")
	seedCanonicalAccountReplyPolicy(t, database, 18, accountID, 71)
	if !FollowFlushBacklogEnabled(ctx) {
		t.Fatal("本用例必须显式开启关注补发")
	}
	const conv = "conv-flush"
	failed := seedFollowFlushAIReply(t, ctx, svc, accountID, conv, "flush-sf", "被限额阻塞的回复", OutboundStatusSendFailed, false)
	delivered := seedFollowFlushAIReply(t, ctx, svc, accountID, conv, "flush-done", "已投递", model.BridgeAckStatusDelivered, false)
	unrelated := seedFollowFlushAIReply(t, ctx, svc, accountID, "conv-other", "flush-other", "无关会话", OutboundStatusSendFailed, false)
	history := seedFollowFlushAIReply(t, ctx, svc, accountID, conv, "flush-history", "历史回复", OutboundStatusSendFailed, false)
	history.Extra["history_only"] = true
	if err := svc.hubRepo.Update(ctx, history); err != nil {
		t.Fatalf("标记历史回复失败: %v", err)
	}
	future := time.Now().Add(2 * time.Hour).Truncate(time.Microsecond)
	for _, kind := range []string{model.DelayedKindSendRetry, model.DelayedKindQuietHours} {
		reply := seedFollowFlushAIReply(t, ctx, svc, accountID, conv, kind, "延后回复-"+kind, OutboundStatusPending, kind == model.DelayedKindQuietHours)
		task := newDelayedOutboundRecord(ctx, ChannelXiaohongshu, reply.AccountID, nil, reply.Content, reply, nil, kind)
		task.SendAt = future
		if err := svc.pendingOutbound.CreatePending(ctx, task); err != nil {
			t.Fatalf("写入延后回复 %s 失败: %v", kind, err)
		}
	}

	flushStarted := time.Now().Truncate(time.Microsecond)
	svc.FlushConversationBacklog(ctx, failed.GroupCode, failed.AccountID, conv)

	revived, err := svc.hubRepo.GetByID(ctx, failed.ID)
	if err != nil {
		t.Fatalf("读取恢复行失败: %v", err)
	}
	if revived.Status != "pending" || revived.PushAttempts != 9 || revived.PushError != "" || revived.ClaimedAt != nil || revived.Extra["outbound_protocol"] != float64(4) {
		t.Fatalf("send_failed 行应复活为 pending/保留9次已用预算，实际 %+v", revived)
	}
	done, err := svc.hubRepo.GetByID(ctx, delivered.ID)
	if err != nil {
		t.Fatalf("读取已投递行失败: %v", err)
	}
	if done.Status != "delivered" {
		t.Fatalf("delivered 终态不应被动，实际 %s", done.Status)
	}
	other, err := svc.hubRepo.GetByID(ctx, unrelated.ID)
	if err != nil {
		t.Fatalf("读取无关会话行失败: %v", err)
	}
	if other.Status != "send_failed" {
		t.Fatalf("无关会话不应被复活，实际 %s", other.Status)
	}
	archived, err := svc.hubRepo.GetByID(ctx, history.ID)
	if err != nil || archived.Status != OutboundStatusSendFailed || archived.PushAttempts != 9 || archived.PushError != "platform_limit" {
		t.Fatalf("历史回复不得恢复或重置预算，实际 %+v，错误 %v", archived, err)
	}
	due, err := svc.pendingOutbound.FindByCorrelationID(ctx, failed.TenantID, model.DelayedKindSendRetry)
	if err != nil || due == nil {
		t.Fatalf("读取延后回复失败: %v", err)
	}
	if due.SendAt.Before(flushStarted) || due.SendAt.After(time.Now()) || due.Status != model.DelayedStatusPending {
		t.Fatalf("重试任务应在本次刷新中到期，实际 send_at=%v，状态 %s", due.SendAt, due.Status)
	}
	held, err := svc.pendingOutbound.FindByCorrelationID(ctx, failed.TenantID, model.DelayedKindQuietHours)
	if err != nil || held == nil || !held.SendAt.Equal(future) || held.Status != model.DelayedStatusPending {
		t.Fatalf("免打扰任务应保留原定时间 %v，实际 %+v，错误 %v", future, held, err)
	}
	deniedAccountID := seedCanonicalOutboundAccount(t, database, 18, string(ChannelXiaohongshu), "follow-flush-without-policy")
	denied := seedFollowFlushAIReply(t, ctx, svc, deniedAccountID, conv, "flush-denied", "未授权不得补发", OutboundStatusSendFailed, false)
	svc.FlushConversationBacklog(ctx, denied.GroupCode, denied.AccountID, denied.ConversationID)
	storedDenied, err := svc.hubRepo.GetByID(ctx, denied.ID)
	if err != nil || storedDenied.Status != OutboundStatusSendFailed || storedDenied.PushAttempts != 9 || storedDenied.PushError != "platform_limit" {
		t.Fatalf("来源完整但未授权的出站不得恢复或重置预算，实际 %+v，错误 %v", storedDenied, err)
	}
}

func TestFlushConversationBacklog_NilReposNoPanic(t *testing.T) {
	svc := NewInboxIngressService()
	svc.FlushConversationBacklog(context.Background(), "douyin", "acc", "conv")
}
