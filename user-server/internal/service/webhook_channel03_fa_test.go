package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"
)

func TestFAChannel03_DispatchFailureStaysRecoverableThenRecovers(t *testing.T) {
	ctx := customEditionContext(tenant.WithTenantID(context.Background(), tenant.DefaultTenantID))
	database := inboundfixture.NewTestDB(t, &model.WebhookEvent{}, &model.InboxConversation{},
		&model.AdapterAccount{}, &model.AIAgent{}, &model.ReplyMessageScope{},
		&model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}).WithContext(ctx)
	account := &model.AdapterAccount{
		TenantID: tenant.DefaultTenantID, GroupCode: "custom", AccountName: "fa-c03-recovery", AIAgentEnabled: true, Status: 1,
	}
	if err := database.Create(account).Error; err != nil {
		t.Fatalf("创建恢复测试账号失败，错误 %v", err)
	}
	accountID := fmt.Sprintf("%d", account.ID)
	agent := seedPlatformReplyPolicy(t, database, tenant.DefaultTenantID, string(ChannelCustom), accountID, true, false)
	batchKEnforceReplyPolicy(t, ctx, database, string(ChannelCustom), accountID)
	scope := AccountMessageScope{Namespace: AccountNamespacePlatform, GroupCode: string(ChannelCustom), AccountID: accountID}
	decision, err := NewAccountMessageGate().Decide(ctx, scope, AccountMessageReply)
	if err != nil || !decision.Enabled || decision.Account == nil || decision.Account.TenantID != tenant.DefaultTenantID ||
		decision.AgentID != agent.AgentID || decision.Threshold != 1 {
		t.Fatalf("恢复正例必须绑定本租户真实账号、agent 和单条阈值，实际 %+v，错误 %v", decision, err)
	}
	svc := &WebhookService{
		eventRepo:      repository.NewWebhookEventRepository(),
		messageHubRepo: repository.NewMessageHubRepositoryWithInboundReceipts(repository.NewMessageHubRepository(), buildAgentQualityReceipts, false),
		inboxConvRepo:  repository.NewInboxConversationRepository(), replyAuthorization: NewReplyAuthorizationServiceDefault(),
		agentBindingSvc: NewChannelAgentBindingService(), salesEngine: &SalesEngine{},
	}
	eventID := fmt.Sprintf("fa-c03-%d", time.Now().UnixNano())
	conversationID := eventID + ":conv"
	const content = "请介绍恢复后的产品服务"
	raw, err := json.Marshal(map[string]any{"event_id": eventID, "conversation_id": conversationID,
		"sender": map[string]any{"id": "fa-c03-sender"}, "msg_type": "text", "content": content, "timestamp": time.Now().Unix()})
	if err != nil {
		t.Fatalf("编码恢复事件失败，错误 %v", err)
	}
	payload, err := svc.ParsePayload(ctx, ChannelCustom, raw)
	if err != nil || payload.Content != content || payload.ChatID != conversationID || payload.EventID != eventID {
		t.Fatalf("恢复事件必须包含稳定身份和有效正文，实际 %+v，错误 %v", payload, err)
	}
	engineCalls := 0
	SetSalesEngineHandleFault(func(request *SalesRequest) error {
		engineCalls++
		if request.GroupCode != string(ChannelCustom) || request.AccountID != account.ID || request.SessionID != conversationID ||
			request.CustomerID != payload.Sender || request.UserMessage != content || request.AgentContext == nil || request.AgentContext.AgentID != agent.AgentID {
			t.Fatalf("恢复后的生成请求必须保留真实账号、绑定及消息，实际 %+v", request)
		}
		batchKRequireReplyBatch(t, ctx, database, string(ChannelCustom), accountID, eventID+":hub")
		return errors.New("FA 恢复测试只计数生成入口")
	})
	t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
	dispatchFails, dispatchCalls := true, 0
	var recoveredSource *model.MessageHub
	svc.dispatchChannelFn = func(dispatchCtx context.Context, channel WebhookChannel, callbackAccount string, parsed *ParsedPayload, _ []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		dispatchCalls++
		if dispatchFails {
			return nil, nil, errors.New("injected inbound repo failure")
		}
		messageTime := time.Now()
		hub := &model.MessageHub{
			TenantID: tenant.WriteTenantID(dispatchCtx), GroupCode: string(channel), AccountID: callbackAccount,
			MsgID: parsed.EventID + ":hub", Direction: "inbound", MsgType: "text", Status: "received",
			SenderID: parsed.Sender, Content: parsed.Content, ConversationID: parsed.ChatID, SentAt: messageTime,
			Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "sender_type": "customer"},
		}
		if err := svc.messageHubRepo.CreateWithInboxTx(dispatchCtx, hub, svc.inboxConvRepo, repository.UpsertFromMessageInput{
			GroupCode: hub.GroupCode, AccountID: hub.AccountID, CustomerID: hub.SenderID, ConversationID: hub.ConversationID,
			LastMessagePreview: hub.Content, LastMessageAt: messageTime, LastMessageFrom: InboxFromCustomer,
		}); err != nil {
			return nil, nil, err
		}
		recoveredSource = hub
		return hub, nil, nil
	}
	request := &ReceiveRequest{Channel: ChannelCustom, AccountID: accountID, Body: raw}
	admitted, err := svc.Receive(ctx, request)
	if err != nil || admitted == nil || !admitted.Accepted || admitted.Duplicate || admitted.EventID != eventID {
		t.Fatalf("首次投递必须持久接受，实际 %+v，错误 %v", admitted, err)
	}
	var storedEvent model.WebhookEvent
	if err := database.Where("group_code = ? AND account_id = ? AND event_id = ?", string(ChannelCustom), accountID, eventID).Take(&storedEvent).Error; err != nil {
		t.Fatalf("读取持久事件失败，错误 %v", err)
	}
	originalEventID := storedEvent.ID
	requireStoredState := func(processed bool, expectedRows int64) {
		t.Helper()
		if err := database.Where("id = ?", originalEventID).Take(&storedEvent).Error; err != nil ||
			storedEvent.ID != originalEventID || storedEvent.Processed != processed || (storedEvent.ProcessedAt != nil) != processed ||
			storedEvent.EventID != eventID || storedEvent.RawData != string(raw) {
			t.Fatalf("同一事件处理状态应为 %t，实际 %+v，错误 %v", processed, storedEvent, err)
		}
		for _, table := range []struct {
			name  string
			model any
		}{
			{name: "权威消息", model: &model.MessageHub{}},
			{name: "收件箱会话", model: &model.InboxConversation{}},
			{name: "回复作用域", model: &model.ReplyMessageScope{}},
			{name: "回复收据", model: &model.ReplyMessageReceipt{}},
			{name: "回复批次", model: &model.ReplyMessageBatch{}},
		} {
			var count int64
			if err := database.Model(table.model).Where("tenant_id = ?", tenant.DefaultTenantID).Count(&count).Error; err != nil || count != expectedRows {
				t.Fatalf("%s 应有 %d 行，实际 %d 行，错误 %v", table.name, expectedRows, count, err)
			}
		}
		var qualityReceipts int64
		if err := database.Model(&model.AgentQualityReceipt{}).Where("tenant_id = ? AND module = ?", tenant.DefaultTenantID, "reply").Count(&qualityReceipts).Error; err != nil || qualityReceipts != expectedRows {
			t.Fatalf("回复资格快照应有 %d 行，实际 %d 行，错误 %v", expectedRows, qualityReceipts, err)
		}
		var events int64
		if err := database.Model(&model.WebhookEvent{}).Where("tenant_id = ?", tenant.DefaultTenantID).Count(&events).Error; err != nil || events != 1 {
			t.Fatalf("同一投递始终只能有一个持久事件，实际 %d 行，错误 %v", events, err)
		}
	}
	job := &webhookJob{event: &storedEvent, raw: raw, channel: ChannelCustom, account: accountID, payload: payload}
	drainFailed := batchKCaptureCustomerMessages(t)
	svc.handleJob(ctx, job)
	requireStoredState(false, 0)
	if engineCalls != 0 || dispatchCalls != 1 || len(drainFailed()) != 0 {
		t.Fatalf("分发失败只能尝试一次分发且不得通知或生成，实际分发 %d 次、生成 %d 次", dispatchCalls, engineCalls)
	}
	if pending := svc.PendingCount(ctx); pending != 1 {
		t.Fatalf("分发失败必须保留一个可恢复事件，实际 %d", pending)
	}
	dispatchFails = false
	drainRecovered := batchKCaptureCustomerMessages(t)
	svc.handleJob(ctx, job)
	requireStoredState(true, 1)
	notifications := drainRecovered()
	if engineCalls != 1 || dispatchCalls != 2 || len(notifications) != 1 {
		t.Fatalf("同一事件恢复后必须恰生成一次、通知一次，实际分发 %d 次、生成 %d 次、通知 %d 次", dispatchCalls, engineCalls, len(notifications))
	}
	if pending := svc.PendingCount(ctx); pending != 0 {
		t.Fatalf("恢复后不应遗留未处理事件，实际 %d", pending)
	}
	if recoveredSource == nil || recoveredSource.ID == 0 || !replyMetadataBool(recoveredSource.Extra, "reply_authorization_checked") ||
		replyMetadataUint(recoveredSource.Extra, "reply_authorization_account_id") != decision.Account.ID ||
		replyMetadataUint(recoveredSource.Extra, "reply_authorization_agent_id") != agent.AgentID ||
		replyMetadataUint(recoveredSource.Extra, "reply_authorization_policy_version") != 1 {
		t.Fatalf("恢复来源必须经过真实强制授权，实际 %+v", recoveredSource)
	}
	var quality model.AgentQualityReceipt
	if err := database.Where("tenant_id = ? AND hub_id = ? AND module = ?", tenant.DefaultTenantID, recoveredSource.ID, "reply").Take(&quality).Error; err != nil ||
		quality.AccountID != decision.Account.ID || quality.GroupCode != string(ChannelCustom) || quality.AgentID != agent.AgentID ||
		quality.PolicyVersion != 1 || quality.Mode != "enforce" || quality.Eligibility != "eligible" || quality.Partition != "fresh" ||
		!quality.ReceivedAt.Equal(recoveredSource.CreatedAt) {
		t.Fatalf("恢复来源必须有匹配真实账号及当前策略的资格快照，实际 %+v，错误 %v", quality, err)
	}
	var conversation model.InboxConversation
	if err := database.Where("group_code = ? AND account_id = ? AND customer_id = ?", string(ChannelCustom), accountID, payload.Sender).Take(&conversation).Error; err != nil ||
		conversation.ConversationID != conversationID || conversation.LastMessageID != recoveredSource.ID || conversation.TotalCount != 1 || conversation.UnreadCount != 1 {
		t.Fatalf("恢复必须仅一次推进权威会话，实际 %+v，错误 %v", conversation, err)
	}
	var batch model.ReplyMessageBatch
	if err := database.Where("tenant_id = ?", tenant.DefaultTenantID).Take(&batch).Error; err != nil {
		t.Fatalf("读取恢复批次失败，错误 %v", err)
	}
	drainReplay := batchKCaptureCustomerMessages(t)
	replayed, err := svc.Receive(ctx, request)
	if err != nil || replayed == nil || !replayed.Accepted || !replayed.Duplicate || replayed.EventID != eventID {
		t.Fatalf("同一恢复事件再次投递必须持久去重，实际 %+v，错误 %v", replayed, err)
	}
	requireStoredState(true, 1)
	if engineCalls != 1 || dispatchCalls != 2 || len(drainReplay()) != 0 {
		t.Fatalf("恢复后的重放不得重新分发、通知或生成，实际分发 %d 次、生成 %d 次", dispatchCalls, engineCalls)
	}
	batchKRequireReplyBatch(t, ctx, database, string(ChannelCustom), accountID, recoveredSource.MsgID)
	var replayBatch model.ReplyMessageBatch
	if err := database.Where("tenant_id = ?", tenant.DefaultTenantID).Take(&replayBatch).Error; err != nil || replayBatch.BatchID != batch.BatchID || replayBatch.LeaseToken != batch.LeaseToken {
		t.Fatalf("重放不得创建或重新认领回复批次，实际 %+v，错误 %v", replayBatch, err)
	}
	if err := database.Where("id = ?", conversation.ID).Take(&conversation).Error; err != nil || conversation.TotalCount != 1 || conversation.UnreadCount != 1 {
		t.Fatalf("重放不得重复推进会话计数，实际 %+v，错误 %v", conversation, err)
	}
}
