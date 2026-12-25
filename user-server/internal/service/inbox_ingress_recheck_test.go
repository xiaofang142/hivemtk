package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

type replyIngressFixture struct {
	ctx      context.Context
	database *gorm.DB
	svc      *InboxIngressService
	scope    repository.MessageHubConversationScope
	trigger  *fakeAITrigger
	claim    *replyMessageBatchClaim
}

func newReplyIngressFixture(t *testing.T, platform, accountID string, models ...any) *replyIngressFixture {
	t.Helper()
	return newReplyIngressFixtureWithDB(t, testutil.NewTestDBOrSkip, platform, accountID, models...)
}

func newReplyIngressFixtureWithDB(t *testing.T, openDB func(testing.TB, ...any) *gorm.DB, platform, accountID string, models ...any) *replyIngressFixture {
	t.Helper()
	ctx := edition.WithContext(tenant.ContextWithDefault(context.Background()), edition.TypeCustom)
	models = append(models,
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.DelayedOutboundReply{}, &model.TenantConfigParam{})
	if platform == "telegram" {
		models = append(models, &model.AdapterAccount{})
	}
	database := openDB(t, inboundfixture.Models(models...)...)
	memCache := cache.NewMemoryCache()
	t.Cleanup(memCache.Close)
	f := &replyIngressFixture{
		ctx: ctx, database: database, svc: NewInboxIngressService(),
		scope: inboxScopeForChannelAccount(platform, accountID), trigger: &fakeAITrigger{},
	}
	f.addReplyAccount(t, platform, accountID)
	f.svc.cache = memCache
	f.svc.SetAITrigger(f)
	return f
}

func (f *replyIngressFixture) addReplyAccount(t *testing.T, platform, accountID string) {
	t.Helper()
	database, ctx := f.database, f.ctx
	channel := model.Channel{TenantID: tenant.DefaultTenantID, Name: platform, Code: platform, Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("创建回复渠道失败，错误 %v", err)
	}
	account := model.ChannelAccount{
		TenantID: channel.TenantID, GroupCode: channelgroup.LegacyChannelGroupCode(platform), Name: accountID, IdentifyCode: "cid_" + platform, DataScope: "{}",
		Status: 1, AutoReplyAgentID: uintPtr(8), PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1,
		GroupReplyEnabled: true, GroupReplyMessageThreshold: 1,
	}
	if id, err := strconv.ParseUint(accountID, 10, 64); err == nil && defaultAccountNamespace(platform) == AccountNamespaceChannel {
		account.ID = uint(id)
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("创建自动回复账号失败，错误 %v", err)
	}
	if defaultAccountNamespace(platform) == AccountNamespacePlatform {
		platformID, err := strconv.ParseUint(accountID, 10, 64)
		if err != nil || platformID == 0 {
			t.Fatalf("解析 %s 平台账号 %q 失败，错误 %v", platform, accountID, err)
		}
		if platform == "telegram" {
			telegram := model.AdapterAccount{GroupCode: "telegram", ID: uint(platformID), TenantID: account.TenantID, AccountName: account.Name, Status: 1}
			if err := database.WithContext(ctx).Create(&telegram).Error; err != nil {
				t.Fatalf("创建 Telegram 账号失败，错误 %v", err)
			}
		}
		if err := repository.NewPlatformChannelAccountRepositoryWithDB(database).EnsureMapping(ctx, account.TenantID, platform, uint(platformID), account.ID); err != nil {
			t.Fatalf("建立 %s 渠道账号映射失败，错误 %v", platform, err)
		}
	}
}

func (f *replyIngressFixture) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	f.claim = replyMessageBatchClaimFromContext(ctx)
	f.trigger.TriggerInboundAI(ctx, channel, accountID, conversationID, customerID, content, eventID, opts...)
}

func (f *replyIngressFixture) inbound(msgID, conversationID, content string, sentAt time.Time) *model.MessageEvent {
	return &model.MessageEvent{
		EventID: msgID, GroupCode: f.scope.GroupCode, ConversationID: conversationID,
		SenderID: "cust1", SenderName: "客户A", SenderType: "customer", MsgType: "text", Content: content,
		Timestamp: sentAt, Extra: map[string]any{"account_id": f.scope.AccountID},
	}
}

func (f *replyIngressFixture) registerInbound(t *testing.T, event *model.MessageEvent) {
	t.Helper()
	if err := f.svc.NormalizeEvent(f.ctx, event); err != nil {
		t.Fatalf("入站消息 %s 归一化失败，错误 %v", event.EventID, err)
	}
	result, err := f.svc.handleIngressSingleForBatch(f.ctx, event)
	if err != nil || result == nil || !result.Accepted || !result.QueuedForAI || result.Duplicate {
		t.Fatalf("客户消息 %s 应作为新入站等待批次触发，实际 %+v，错误 %v", event.EventID, result, err)
	}
}

func (f *replyIngressFixture) requirePendingReceipt(t *testing.T, event *model.MessageEvent) {
	t.Helper()
	hub, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, event.EventID)
	if err != nil {
		t.Fatalf("查询已登记的入站 %s 失败，错误 %v", event.EventID, err)
	}
	var receipt model.ReplyMessageReceipt
	if err := f.database.WithContext(f.ctx).Where("tenant_id = ? AND hub_id = ?", hub.TenantID, hub.ID).Take(&receipt).Error; err != nil || receipt.State != "pending" {
		t.Fatalf("入站 %s 应有待认领收据，实际状态 %q，错误 %v", event.EventID, receipt.State, err)
	}
}

func (f *replyIngressFixture) persistHistory(t *testing.T, event *model.MessageEvent) {
	t.Helper()
	msgID, err := f.svc.PersistBridgeHistoryWithStatus(f.ctx, event, "inbound")
	if err != nil || msgID != event.EventID {
		t.Fatalf("历史入站应落库为 %s，实际 %q，错误 %v", event.EventID, msgID, err)
	}
}

func (f *replyIngressFixture) requireClaim(t *testing.T, msgID string) *replyMessageBatchClaim {
	t.Helper()
	hub, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, f.trigger.lastChannel, f.trigger.lastAccount, f.trigger.lastConv, msgID)
	if err != nil {
		t.Fatalf("查询原入站 %s 失败，错误 %v", msgID, err)
	}
	if f.claim == nil || f.claim.batch == nil || len(f.claim.batch.MessageIDs) != 1 ||
		f.claim.batch.MessageIDs[0] != strconv.FormatUint(uint64(hub.ID), 10) || f.claim.identity.Namespace != hub.Extra["account_namespace"] ||
		f.claim.identity.GroupCode != hub.GroupCode || f.claim.identity.AccountID != hub.AccountID || f.claim.identity.IsGroup != hub.IsGroup {
		t.Fatalf("触发必须认领原命名空间下的入站 %s，实际批次 %+v", msgID, f.claim)
	}
	return f.claim
}

func (f *replyIngressFixture) seedOutbound(t *testing.T, msgID, conversationID, content string, sentAt time.Time) {
	t.Helper()
	if err := f.database.WithContext(f.ctx).Create(&model.MessageHub{
		TenantID: tenant.DefaultTenantID, MsgID: msgID, GroupCode: f.scope.GroupCode, AccountID: f.scope.AccountID,
		Direction: "outbound", Status: "delivered", MsgType: "text", SenderID: f.scope.AccountID, ReceiverID: "cust1",
		Content: content, ConversationID: conversationID, IsAIReply: true, AIAgent: "sales_engine", SentAt: sentAt,
	}).Error; err != nil {
		t.Fatalf("写入已投递回复 %s 失败，错误 %v", msgID, err)
	}
}

func TestRecheck_NoHubRepo_SafelySkips(t *testing.T) {
	svc := NewInboxIngressService()
	svc.RecheckUnrepliedAndTrigger(context.Background(), "conv1", "sess1")
}

func TestRecheck_EmptyConvID_SafelySkips(t *testing.T) {
	svc := NewInboxIngressService()
	svc.RecheckUnrepliedAndTrigger(context.Background(), "", "sess1")
}

func TestRecheck_LastIsOutbound_NoTrigger(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	now := time.Now()
	f.registerInbound(t, f.inbound("in1", "conv-out", "你好", now.Add(-10*time.Second)))
	f.seedOutbound(t, "out1", "conv-out", "AI回复", now.Add(-time.Second))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-out", "", f.scope)

	if f.trigger.called != 0 {
		t.Fatalf("最后一条是 outbound 时不应补触发 AI，实际调用 %d 次", f.trigger.called)
	}
}

func TestRecheck_LastInboundWithinWindow_TriggersAI(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	expectedContent := "我要咨询订单"
	f.registerInbound(t, f.inbound("in1", "conv-recheck-1", expectedContent, time.Now().Add(-time.Second)))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-recheck-1", "")

	tr := f.trigger
	if tr.called != 1 {
		t.Fatalf("最后一条是 inbound 且在窗口内时应补触发 AI 1 次，实际 %d 次", tr.called)
	}
	if tr.lastContent != expectedContent {
		t.Fatalf("补触发内容应为 %q，实际 %q", expectedContent, tr.lastContent)
	}
	if tr.lastConv != "conv-recheck-1" {
		t.Fatalf("补触发 conversationID 应为 conv-recheck-1，实际 %q", tr.lastConv)
	}
	if tr.lastChannel != normalizeServiceGroupCode("douyin") {
		t.Fatalf("补触发 channel 应为 sagex，实际 %q", tr.lastChannel)
	}
	f.requireClaim(t, "in1")
}

func TestRecheck_LastInboundIsBridgeHistory_NoTrigger(t *testing.T) {
	f := newReplyIngressFixture(t, "xiaohongshu", "acc1")
	sentAt := time.Now().Add(-time.Second)
	history := f.inbound("mh:hist#1", "conv-recheck-hist", "能详细介绍吗", sentAt)
	history.Extra["bridge"] = true
	history.Extra["sender_type"] = "customer"
	history.Extra["direction_observed"] = "customer"
	f.persistHistory(t, history)
	live := f.inbound("mh:live", "conv-recheck-live", history.Content, sentAt)
	live.Extra["bridge"] = true
	live.Extra["sender_type"] = "customer"
	live.Extra["direction_observed"] = "customer"
	live.Extra["ingress_entry"] = "gateway"
	f.registerInbound(t, live)

	tr := f.trigger
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, history.ConversationID, "", f.scope)
	if tr.called != 0 {
		t.Fatalf("扩展 history 行不应被 recheck 补触发 AI，实际 %d 次", tr.called)
	}

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, live.ConversationID, "", f.scope)
	if tr.called != 1 {
		t.Fatalf("实时帧入站行应照常补触发 AI 1 次，实际 %d 次", tr.called)
	}
	if tr.lastConv != "conv-recheck-live" {
		t.Fatalf("补触发 conversationID 应为 conv-recheck-live，实际 %q", tr.lastConv)
	}
	f.requireClaim(t, live.EventID)
}

func TestRecheck_LastInboundOutsideWindow_NoTrigger(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	f.registerInbound(t, f.inbound("in-old", "conv-old", "历史消息", time.Now().Add(-6*time.Minute)))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-old", "", f.scope)

	if f.trigger.called != 0 {
		t.Fatalf("最后一条 inbound 超 5min 窗口时不应补触发，实际调用 %d 次", f.trigger.called)
	}
}

func TestRecheck_AIProcessingFlagExists_NoTrigger(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	f.registerInbound(t, f.inbound("in-flag", "conv-flag", "新消息", time.Now()))
	aiKey := InboxAIProcessingKeyForConversation(f.ctx, "conv-flag", f.scope)
	if err := f.svc.cache.Set(f.ctx, aiKey, "1", InboxAIProcessingTTL); err != nil {
		t.Fatalf("设置 ai_processing 标记失败: %v", err)
	}

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-flag", "", f.scope)

	if f.trigger.called != 0 {
		t.Fatalf("ai_processing 标记存在时不应补触发（新一轮 AI 已在处理），实际调用 %d 次", f.trigger.called)
	}
}

func TestRecheck_HumanLocked_NoTrigger(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	f.registerInbound(t, f.inbound("in-human", "conv-human", "新消息", time.Now()))
	sessionID := "sess-human"
	if err := f.svc.LockSessionForHuman(f.ctx, sessionID, "test"); err != nil {
		t.Fatalf("设置人工接管锁失败: %v", err)
	}

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-human", sessionID, f.scope)

	if f.trigger.called != 0 {
		t.Fatalf("会话被人工接管时不应补触发 AI，实际调用 %d 次", f.trigger.called)
	}
}

func TestRecheck_FullScenario_OrphanMessage(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1")
	now := time.Now()
	convID := "conv-orphan"
	first := f.inbound("in1", convID, "第一条消息", now.Add(-10*time.Second))
	result, err := f.svc.HandleIngressBatch(f.ctx, []*model.MessageEvent{first})
	if err != nil || result == nil || !result.TriggeredAI || f.trigger.called != 1 {
		t.Fatalf("首条消息应触发一次 AI，实际 %+v，调用 %d 次，错误 %v", result, f.trigger.called, err)
	}
	firstClaim := f.requireClaim(t, first.EventID)

	msg2Content := "第二条消息（遗漏）"
	second := f.inbound("in2", convID, msg2Content, now.Add(-time.Second))
	result, err = f.svc.HandleIngressBatch(f.ctx, []*model.MessageEvent{second})
	if err != nil || result == nil || result.TriggeredAI || f.trigger.called != 1 || len(result.PerEvent) != 1 ||
		result.PerEvent[0] == nil || !result.PerEvent[0].Accepted || !result.PerEvent[0].QueuedForAI {
		t.Fatalf("生成期间第二条消息应接收入队且不重复触发，实际 %+v，调用 %d 次，错误 %v", result, f.trigger.called, err)
	}
	unreplied, withinWindow, err := f.svc.hubRepo.HasUnrepliedCustomerMessage(f.ctx, convID, InboxReplyWindow, f.scope)
	if err != nil {
		t.Fatalf("HasUnrepliedCustomerMessage 失败: %v", err)
	}
	if !unreplied || !withinWindow {
		t.Fatalf("期望 unreplied=true withinWindow=true，实际 unreplied=%v withinWindow=%v", unreplied, withinWindow)
	}
	aiKey := InboxAIProcessingKeyForConversation(f.ctx, convID, f.scope)
	if flagExists, err := f.svc.cache.Exists(f.ctx, aiKey); err != nil || !flagExists {
		t.Fatalf("ai_processing 标记应存在，实际 %v，错误 %v", flagExists, err)
	}
	f.seedOutbound(t, "out1", convID, "AI回复消息1", now.Add(-5*time.Second))
	if err := firstClaim.consume(f.ctx); err != nil {
		t.Fatalf("消费第一条消息的回复批次失败，错误 %v", err)
	}
	f.svc.ReleaseAIProcessingFlag(f.ctx, convID, f.scope)
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convID, "", f.scope)

	if f.trigger.called != 2 {
		t.Fatalf("AI 回复后用户新发消息应补触发 AI 1 次，实际新增 %d 次", f.trigger.called-1)
	}
	if f.trigger.lastContent != msg2Content {
		t.Fatalf("补触发内容应为最后一条 inbound %q，实际 %q", msg2Content, f.trigger.lastContent)
	}
	f.requireClaim(t, second.EventID)
}

func TestRecheck_PersistentSendFailure_BudgetCapped(t *testing.T) {
	f := newReplyIngressFixture(t, "telegram", "5")
	f.registerInbound(t, f.inbound("in-stuck", "conv-stuck", "这条消息的回复永远投递不出去", time.Now().Add(-2*time.Second)))

	for i := 0; i < 3; i++ {
		f.svc.RecheckUnrepliedAndTrigger(f.ctx, "conv-stuck", "", f.scope)
		if f.trigger.called != 1 {
			t.Fatalf("第 %d 轮后同一条入站消息应累计补触发 1 次，实际 %d 次", i+1, f.trigger.called)
		}
		if i == 0 {
			if err := f.requireClaim(t, "in-stuck").release(f.ctx); err != nil {
				t.Fatalf("释放投递失败的批次租约失败，错误 %v", err)
			}
		}
		f.svc.ReleaseAIProcessingFlag(f.ctx, "conv-stuck", f.scope)
	}
}

func TestRecheck_NewMessageGetsFreshBudget(t *testing.T) {
	f := newReplyIngressFixture(t, "telegram", "5")
	now := time.Now()
	convID := "conv-budget"
	f.registerInbound(t, f.inbound("in-old", convID, "旧消息已耗尽预算", now.Add(-3*time.Second)))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convID, "", f.scope)
	tr := f.trigger
	if tr.called != 1 {
		t.Fatalf("旧消息首轮应补触发 1 次，实际 %d 次", tr.called)
	}
	if err := f.requireClaim(t, "in-old").consume(f.ctx); err != nil {
		t.Fatalf("消费旧消息批次失败，错误 %v", err)
	}
	f.svc.ReleaseAIProcessingFlag(f.ctx, convID, f.scope)
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convID, "", f.scope)
	f.svc.ReleaseAIProcessingFlag(f.ctx, convID, f.scope)
	first := tr.called
	if first != 1 {
		t.Fatalf("旧消息应只补触发 1 次，实际 %d 次", first)
	}

	f.seedOutbound(t, "out-old", convID, "已回复旧消息", now)
	f.registerInbound(t, f.inbound("in-new", convID, "推理期间到达的新消息", time.Now()))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, convID, "", f.scope)
	if tr.called != first+1 {
		t.Fatalf("新消息应获得独立预算并补触发，实际总触发 %d 次", tr.called)
	}
	if tr.lastContent != "推理期间到达的新消息" {
		t.Fatalf("补触发内容应为新消息，实际 %q", tr.lastContent)
	}
	f.requireClaim(t, "in-new")
}

func TestRecheck_ContextCanceled_NoBlock(t *testing.T) {
	svc := NewInboxIngressService()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	utils.SafeGo(ctx, "recheck-canceled", func(ctx context.Context) {
		svc.RecheckUnrepliedAndTrigger(ctx, "conv1", "")
		close(done)
	})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("context 取消后 RecheckUnrepliedAndTrigger 应立即返回，但阻塞了 2s")
	}
}
