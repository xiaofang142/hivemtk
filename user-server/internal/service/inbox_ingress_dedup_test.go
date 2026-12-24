package service

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func requireBatchMergeSources(t *testing.T, fixture *replyIngressFixture, events []*model.MessageEvent, expectedBatches int) {
	t.Helper()
	messageIDsByBatch := make(map[string]map[string]bool)
	for _, event := range events {
		source, err := fixture.svc.hubRepo.GetByEventIDInScope(fixture.ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, event.EventID)
		if err != nil || source == nil || source.Direction != "inbound" || source.TenantID != tenant.WriteTenantID(fixture.ctx) || source.Content != event.Content {
			t.Fatalf("合并触发必须保留原入站 %s，实际 %+v，错误 %v", event.EventID, source, err)
		}
		var receipt model.ReplyMessageReceipt
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil || receipt.State != "frozen" || receipt.BatchID == "" {
			t.Fatalf("合并来源 %s 必须有冻结收据，实际 %+v，错误 %v", event.EventID, receipt, err)
		}
		var scope model.ReplyMessageScope
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND scope_id = ?", source.TenantID, receipt.ScopeID).Take(&scope).Error; err != nil ||
			scope.CanonicalAccountID == 0 || normalizeServiceGroupCode(scope.GroupCode) != normalizeServiceGroupCode(event.GroupCode) || scope.Namespace != event.Extra["account_namespace"] ||
			scope.AccountID != resolveAccountID(event) || scope.ConversationID != event.ConversationID || scope.IsGroup != event.IsGroup {
			t.Fatalf("合并批次必须隔离原租户、渠道、账号和会话，实际 %+v，错误 %v", scope, err)
		}
		if messageIDsByBatch[receipt.BatchID] == nil {
			messageIDsByBatch[receipt.BatchID] = make(map[string]bool)
		}
		messageIDsByBatch[receipt.BatchID][strconv.FormatUint(uint64(source.ID), 10)] = true
	}
	if len(messageIDsByBatch) != expectedBatches {
		t.Fatalf("期望 %d 个隔离批次，实际 %d", expectedBatches, len(messageIDsByBatch))
	}
	for batchID, expectedIDs := range messageIDsByBatch {
		var batch model.ReplyMessageBatch
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND batch_id = ?", tenant.WriteTenantID(fixture.ctx), batchID).Take(&batch).Error; err != nil || batch.Status != "running" || len(batch.MessageIDs) != len(expectedIDs) {
			t.Fatalf("批次必须恰包含本次合并的来源，实际 %+v，错误 %v", batch, err)
		}
		for _, messageID := range batch.MessageIDs {
			if !expectedIDs[messageID] {
				t.Fatalf("批次混入其他来源 %s", messageID)
			}
		}
	}
	if meta := fixture.trigger.lastMeta; meta == nil || meta.ReplyAuthorization == nil || !meta.ReplyAuthorization.Enforced || !meta.ReplyAuthorization.Allowed {
		t.Fatalf("合并触发必须经过强制授权，实际 %+v", meta)
	}
}

func TestInboxIngress_BatchMerge_Scenarios(t *testing.T) {
	fixture := newAuthorizedReplyIngressFixture(t, model.ChannelXHS, "xhs-acct-1")
	ctx, svc, trigger := fixture.ctx, fixture.svc, fixture.trigger
	decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{Namespace: AccountNamespaceChannel, GroupCode: model.ChannelXHS, AccountID: "xhs-acct-1"}, AccountMessageReply)
	if err != nil || decision.Account == nil || !decision.Enabled {
		t.Fatalf("批次夹具账号必须可解析，错误 %v", err)
	}
	for _, name := range []string{"xhs-acct-A", "xhs-acct-B"} {
		account := model.ChannelAccount{TenantID: tenant.WriteTenantID(ctx), GroupCode: model.ChannelXHS, Name: name, IdentifyCode: "cid_" + name, DataScope: "{}", Status: 1,
			AutoReplyAgentID: &decision.AgentID, PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1}
		if err := fixture.database.WithContext(ctx).Create(&account).Error; err != nil {
			t.Fatal(err)
		}
		policy := model.AgentQualityPolicy{TenantID: account.TenantID, GroupCode: model.ChannelXHS, AccountID: account.ID, Module: "reply", AgentID: decision.AgentID, Version: 1, Mode: "enforce", IsCurrent: true}
		if err := fixture.database.WithContext(ctx).Create(&policy).Error; err != nil {
			t.Fatal(err)
		}
	}
	douyinID := seedCanonicalBridgeOutboundAccount(t, fixture.database, tenant.WriteTenantID(ctx), model.ChannelDouyin, "dy-acct-1")
	seedCanonicalAccountReplyPolicy(t, fixture.database, tenant.WriteTenantID(ctx), douyinID, decision.AgentID)
	batchKEnforceReplyPolicy(t, ctx, fixture.database, model.ChannelDouyin, douyinID)
	setThreshold := func(t *testing.T, threshold int) {
		t.Helper()
		updated := fixture.database.WithContext(ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), decision.Account.ID).Update("private_reply_message_threshold", threshold)
		if updated.Error != nil || updated.RowsAffected != 1 {
			t.Fatalf("合并阈值必须更新一个真实账号，实际 %d 行，错误 %v", updated.RowsAffected, updated.Error)
		}
	}

	makeEvent := func(channel, accountID, convID, content string, seq int) *model.MessageEvent {
		return &model.MessageEvent{
			GroupCode:      channel,
			SenderID:       "customer-" + convID,
			SenderType:     "customer",
			Content:        content,
			EventID:        fmt.Sprintf("evt-%s-%s-%d", channel, convID, seq),
			ConversationID: convID,
			MsgType:        model.MsgTypeText,
			Timestamp:      time.Now(),
			Extra:          map[string]interface{}{"account_id": accountID},
		}
	}

	t.Run("场景1_相同会话多条消息_合并一次AI回复", func(t *testing.T) {
		trigger.called = 0
		setThreshold(t, 3)
		convID := "conv-batch-1"

		events := []*model.MessageEvent{
			makeEvent(model.ChannelXHS, "xhs-acct-1", convID, "你好", 0),
			makeEvent(model.ChannelXHS, "xhs-acct-1", convID, "请问这个商品还在吗？", 1),
			makeEvent(model.ChannelXHS, "xhs-acct-1", convID, "多少钱？", 2),
		}

		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 1 {
			t.Fatalf("3 条同会话消息应合并触发 1 次 AI，实际: %d", trigger.called)
		}
		if !result.TriggeredAI {
			t.Fatal("TriggeredAI 应为 true")
		}
		expectedMerged := "你好\n请问这个商品还在吗？\n多少钱？"
		if trigger.lastContent != expectedMerged {
			t.Fatalf("合并内容应为 %q，实际: %q", expectedMerged, trigger.lastContent)
		}
		if len(result.PerEvent) != 3 {
			t.Fatalf("应返回 3 个 PerEvent，实际: %d", len(result.PerEvent))
		}
		for i, r := range result.PerEvent {
			if !r.Accepted {
				t.Fatalf("第 %d 条消息应被接受，实际: %+v", i, r)
			}
		}
		requireBatchMergeSources(t, fixture, events, 1)
		replayed, err := svc.HandleIngressBatch(ctx, events)
		if err != nil || replayed.TriggeredAI || trigger.called != 1 {
			t.Fatalf("同批次重放不得再次触发，实际 %+v，次数 %d，错误 %v", replayed, trigger.called, err)
		}
		for _, receipt := range replayed.PerEvent {
			if !receipt.Accepted || !receipt.Duplicate || receipt.QueuedForAI {
				t.Fatalf("重放必须返回幂等收据，实际 %+v", receipt)
			}
		}
		t.Logf("✅ 3 条同会话消息合并触发 1 次 AI: merged_content=%q", trigger.lastContent)
	})

	t.Run("场景2_不同会话_各自触发AI", func(t *testing.T) {
		trigger.called = 0
		setThreshold(t, 1)

		events := []*model.MessageEvent{
			makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-A", "这个多少钱？", 0),
			makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-B", "那个多少钱？", 1),
		}

		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 2 {
			t.Fatalf("2 个不同会话应触发 2 次 AI，实际: %d", trigger.called)
		}
		if !result.TriggeredAI {
			t.Fatal("TriggeredAI 应为 true")
		}
		requireBatchMergeSources(t, fixture, events, 2)
		t.Logf("✅ 2 个不同会话各自触发 AI: 调用次数=%d", trigger.called)
	})

	t.Run("场景3_不同渠道相同会话_各自触发", func(t *testing.T) {
		trigger.called = 0
		convID := "conv-cross-channel"

		events := []*model.MessageEvent{
			makeEvent(model.ChannelXHS, "xhs-acct-1", convID, "小红书消息", 0),
			makeEvent(model.ChannelDouyin, "dy-acct-1", convID, "抖音消息", 1),
		}

		_, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 2 {
			t.Fatalf("相同会话不同渠道应各自触发 AI，实际: %d", trigger.called)
		}
		if trigger.lastContent != "小红书消息" && trigger.lastContent != "抖音消息" {
			t.Fatalf("各渠道内容不得混合，实际: %q", trigger.lastContent)
		}
		requireBatchMergeSources(t, fixture, events, 2)
	})

	t.Run("场景4_不同账号不同会话_各自触发AI", func(t *testing.T) {
		trigger.called = 0

		events := []*model.MessageEvent{
			{
				GroupCode:      model.ChannelXHS,
				SenderID:       "customer-accountA",
				SenderType:     "customer",
				Timestamp:      time.Now(),
				Content:        "账号A消息",
				EventID:        "evt-xhs-acctA-0",
				ConversationID: "conv-cross-account-A",
				MsgType:        model.MsgTypeText,
				Extra:          map[string]interface{}{"account_id": "xhs-acct-A"},
			},
			{
				GroupCode:      model.ChannelXHS,
				SenderID:       "customer-accountB",
				SenderType:     "customer",
				Timestamp:      time.Now(),
				Content:        "账号B消息",
				EventID:        "evt-xhs-acctB-1",
				ConversationID: "conv-cross-account-B",
				MsgType:        model.MsgTypeText,
				Extra:          map[string]interface{}{"account_id": "xhs-acct-B"},
			},
		}

		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 2 {
			t.Fatalf("2 个不同账号不同会话应触发 2 次 AI，实际: %d", trigger.called)
		}
		if !result.TriggeredAI {
			t.Fatal("TriggeredAI 应为 true")
		}
		requireBatchMergeSources(t, fixture, events, 2)
		t.Logf("✅ 不同账号不同会话各自触发 AI: 调用次数=%d", trigger.called)
	})

	t.Run("场景5_sender_type平等处理", func(t *testing.T) {
		trigger.called = 0
		setThreshold(t, 2)

		events := []*model.MessageEvent{
			{
				GroupCode:      model.ChannelXHS,
				SenderID:       "customer-1",
				Content:        "客户消息",
				EventID:        "evt-customer-0",
				ConversationID: "conv-filter-1",
				SenderType:     "customer",
				Timestamp:      time.Now(),
				MsgType:        model.MsgTypeText,
				Extra:          map[string]interface{}{"account_id": "xhs-acct-1"},
			},
			{
				GroupCode:      model.ChannelXHS,
				SenderID:       "visitor-1",
				Content:        "访客咨询消息",
				EventID:        "evt-self-1",
				ConversationID: "conv-filter-1",
				SenderType:     "user",
				Timestamp:      time.Now(),
				MsgType:        model.MsgTypeText,
				Extra:          map[string]interface{}{"account_id": "xhs-acct-1"},
			},
		}

		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 1 {
			t.Fatalf("同会话 2 条消息应合并触发 1 次 AI，实际: %d", trigger.called)
		}
		if len(result.PerEvent) != 2 {
			t.Fatalf("应返回 2 个 PerEvent，实际: %d", len(result.PerEvent))
		}
		if result.PerEvent[0].Accepted != true || result.PerEvent[1].Accepted != true {
			t.Fatalf("两条消息均应被接受: %+v / %+v", result.PerEvent[0], result.PerEvent[1])
		}
		requireBatchMergeSources(t, fixture, events, 1)
		t.Logf("✅ sender_type 不再区分：两条消息同等对待，批次合并触发 1 次 AI")
	})

	t.Run("场景6_系统消息仅落库", func(t *testing.T) {
		trigger.called = 0

		events := []*model.MessageEvent{
			{
				GroupCode:      model.ChannelXHS,
				SenderID:       "system-1",
				Content:        "系统通知",
				EventID:        "evt-system-0",
				ConversationID: "conv-system-1",
				SenderType:     "system",
				Timestamp:      time.Now(),
				MsgType:        model.MsgTypeText,
				Extra:          map[string]interface{}{"account_id": "xhs-acct-1"},
			},
		}

		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 0 {
			t.Fatalf("系统消息不应触发 AI，实际: %d", trigger.called)
		}
		if result.TriggeredAI {
			t.Fatal("TriggeredAI 应为 false")
		}
		t.Logf("✅ 系统消息仅落库不触发 AI")
	})

	t.Run("场景7_空batch", func(t *testing.T) {
		trigger.called = 0

		result, err := svc.HandleIngressBatch(ctx, nil)
		if err != nil {
			t.Fatalf("HandleIngressBatch: %v", err)
		}
		if trigger.called != 0 {
			t.Fatalf("空 batch 不应触发 AI，实际: %d", trigger.called)
		}
		if result.TriggeredAI {
			t.Fatal("TriggeredAI 应为 false")
		}
		t.Logf("✅ 空 batch 不触发 AI")
	})

	t.Run("场景8_未知方向历史与自发消息不得触发", func(t *testing.T) {
		trigger.called = 0
		setThreshold(t, 1)
		unknown := makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-unknown", "未确认方向", 0)
		unknown.SenderType = "unknown"
		history := makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-history", "旧咨询", 0)
		history.Timestamp = time.Now().Add(-time.Hour)
		self := makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-self", "已发送人工答复", 0)
		self.SenderType = "self"
		events := []*model.MessageEvent{unknown, history, self}
		result, err := svc.HandleIngressBatch(ctx, events)
		if err != nil || result == nil || result.TriggeredAI || trigger.called != 0 || len(result.PerEvent) != len(events) {
			t.Fatalf("未知方向、历史及自发消息不得触发，实际 %+v，次数 %d，错误 %v", result, trigger.called, err)
		}
		for index, receipt := range result.PerEvent {
			if receipt == nil || !receipt.Accepted {
				t.Fatalf("非候选消息仍须真实持久化，实际 %+v", receipt)
			}
			if index != 1 && receipt.QueuedForAI {
				t.Fatalf("未知方向及自发消息不得入队，实际 %+v", receipt)
			}
			event := events[index]
			source, err := svc.hubRepo.GetByEventIDInScope(ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, event.EventID)
			if err != nil || source == nil || source.Content != event.Content {
				t.Fatalf("非候选消息必须保留原来源，实际 %+v，错误 %v", source, err)
			}
			var receipts int64
			if err := fixture.database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).
				Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Count(&receipts).Error; err != nil || receipts != 0 {
				t.Fatalf("非候选消息不得产生回复收据，实际 %d 条，错误 %v", receipts, err)
			}
		}
		live := []*model.MessageEvent{makeEvent(model.ChannelXHS, "xhs-acct-1", "conv-live-control", "可信实时咨询", 0)}
		result, err = svc.HandleIngressBatch(ctx, live)
		if err != nil || !result.TriggeredAI || trigger.called != 1 {
			t.Fatalf("同账号实时控制必须恰一次，实际 %+v，次数 %d，错误 %v", result, trigger.called, err)
		}
		requireBatchMergeSources(t, fixture, live, 1)
	})
}
