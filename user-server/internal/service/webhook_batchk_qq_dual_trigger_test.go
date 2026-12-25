package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/event"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"

	"gorm.io/gorm"
)

func batchKEnforceReplyPolicy(t *testing.T, ctx context.Context, database *gorm.DB, platform, accountID string) {
	t.Helper()
	decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{
		Namespace: defaultAccountNamespace(platform), GroupCode: platform, AccountID: accountID,
	}, AccountMessageReply)
	if err != nil || decision.Account == nil || !decision.Enabled {
		t.Fatalf("回复策略必须绑定真实启用账号，实际 %+v，错误 %v", decision, err)
	}
	updated := database.WithContext(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), decision.Account.ID).
		Updates(map[string]any{"private_reply_message_threshold": 1, "group_reply_message_threshold": 1})
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("单条回复阈值应更新一个账号，实际 %d 行，错误 %v", updated.RowsAffected, updated.Error)
	}
	policy := model.AgentQualityPolicy{TenantID: tenant.WriteTenantID(ctx), GroupCode: platform, AccountID: decision.Account.ID,
		Module: "reply", AgentID: decision.AgentID, Version: 1, Mode: "enforce", IsCurrent: true}
	if err := database.WithContext(ctx).Create(&policy).Error; err != nil {
		t.Fatalf("创建强制回复策略失败，错误 %v", err)
	}
}

func batchKRequireReplyBatch(t *testing.T, ctx context.Context, database *gorm.DB, platform, accountID, eventID string) {
	t.Helper()
	var source model.MessageHub
	if err := database.WithContext(ctx).Where("group_code = ? AND account_id = ? AND msg_id = ? AND direction = ?", normalizeServiceGroupCode(platform), accountID, eventID, "inbound").Take(&source).Error; err != nil {
		t.Fatalf("触发必须有对应的持久入站来源，错误 %v", err)
	}
	var receipt model.ReplyMessageReceipt
	if err := database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil || receipt.State != "frozen" || receipt.BatchID == "" {
		t.Fatalf("触发必须冻结对应来源收据，实际 %+v，错误 %v", receipt, err)
	}
	var batch model.ReplyMessageBatch
	if err := database.WithContext(ctx).Where("tenant_id = ? AND batch_id = ?", source.TenantID, receipt.BatchID).Take(&batch).Error; err != nil ||
		batch.Status != "running" || len(batch.MessageIDs) != 1 || batch.MessageIDs[0] != strconv.FormatUint(uint64(source.ID), 10) {
		t.Fatalf("触发必须认领恰一条真实来源，实际 %+v，错误 %v", batch, err)
	}
}

func batchKGrantReplyGroup(t *testing.T, ctx context.Context, platform, accountID, groupID string, topics, help model.JSONStrings) {
	t.Helper()
	decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{
		Namespace: defaultAccountNamespace(platform), GroupCode: platform, AccountID: accountID, IsGroup: true,
	}, AccountMessageReply)
	if err != nil || decision.Account == nil || !decision.Enabled {
		t.Fatalf("群控制腿必须绑定真实启用账号，实际 %+v，错误 %v", decision, err)
	}
	grant := model.ReplyGroupGrant{AccountID: decision.Account.ID, GroupCode: platform, GroupID: groupID, AgentID: decision.AgentID,
		Topics: topics, HelpExpressions: help, Exclusions: model.JSONStrings{}}
	if err := NewReplyAuthorizationServiceDefault().SaveGroupGrant(ctx, &grant); err != nil {
		t.Fatalf("建立群回复授权失败，错误 %v", err)
	}
}

func batchKReplySource(t *testing.T, ctx context.Context, ws *WebhookService, platform, accountID, eventID, conversationID, groupID, content string) (*ParsedPayload, *model.MessageHub) {
	t.Helper()
	namespace := defaultAccountNamespace(platform)
	source := &model.MessageHub{TenantID: tenant.WriteTenantID(ctx), GroupCode: platform, AccountID: accountID, MsgID: eventID,
		ConversationID: conversationID, SenderID: "control-customer", Content: content, Direction: "inbound", MsgType: "text", Status: "received", SentAt: time.Now(),
		IsGroup: groupID != "", GroupID: groupID, Extra: model.JSONMap{"account_namespace": namespace}}
	if err := ws.messageHubRepo.Create(ctx, source); err != nil {
		t.Fatalf("控制腿必须持久化完整入站来源，错误 %v", err)
	}
	payload := &ParsedPayload{EventID: eventID, Sender: source.SenderID, ChatID: conversationID, Content: content, Extra: map[string]any{"account_namespace": namespace}}
	return payload, source
}

func batchKSalesEngineEntryCounter(t *testing.T) func() int {
	t.Helper()
	var mu sync.Mutex
	count := 0
	bus := event.New(1, 64)
	bus.Subscribe(event.TopicCustomerMessageReceived, func(evt event.Event) error {
		if _, ok := evt.Payload.(event.CustomerMessagePayload); !ok {
			return nil
		}
		mu.Lock()
		count++
		mu.Unlock()
		return nil
	})
	event.SetGlobalBus(bus)
	t.Cleanup(event.StopGlobal)
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
}

// batchKQQGroupEvent 拼一条群 @ 事件；会话与发言人按 evtID 取唯一值，免得与同包其它 QQ 用例
// 共用会话而被 ai_processing 排他标记挡下触发。官方口径里 content 是剥掉 @ 之后的正文，
// 纯 @机器人不带字的事件该字段就是空串。
func batchKQQGroupEvent(evtID, content string) []byte {
	return []byte(`{"id":"` + evtID + `","op":0,"t":"GROUP_AT_MESSAGE_CREATE","d":{` +
		`"id":"ROBOT1.0_` + evtID + `",` +
		`"group_openid":"G-k-` + evtID + `",` +
		`"content":"` + content + `",` +
		`"author":{"member_openid":"M-k-` + evtID + `"},` +
		`"timestamp":"` + time.Now().Format(time.RFC3339) + `"}}`)
}

func TestBatchK_QQHandleJobDoesNotDoubleTriggerAI(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	ctx := customEditionContext(tenant.ContextWithDefault(context.Background()))
	db := inboundfixture.NewTestDB(t, &model.AdapterAccount{}, &model.MessageHub{}, &model.InboxConversation{}, &model.WebhookEvent{},
		&model.IntegrationAccount{}, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.AIAgent{},
		&model.ChannelRouteRule{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.DelayedOutboundReply{}, &model.FeedbackRecordORM{}).WithContext(ctx)
	account := &model.AdapterAccount{
		TenantID:       tenant.DefaultTenantID,
		GroupCode:      "sagex",
		AccountName:    "批K双触发号",
		AppID:          "app-k-dup",
		AppSecret:      "sec-k-dup",
		WebhookSecret:  "wh-k-dup",
		Status:         1,
		WebhookEnabled: true,
		AIAgentEnabled: true,
	}
	if err := db.Create(account).Error; err != nil {
		t.Fatalf("seed qq account: %v", err)
	}
	accountID := fmt.Sprintf("%d", account.ID)
	agent := seedPlatformReplyPolicy(t, db, tenant.DefaultTenantID, "qq", accountID, true, true)
	batchKEnforceReplyPolicy(t, ctx, db, "qq", accountID)
	ws := NewWebhookService()
	ws.SetAgentBindingService(ctx, NewChannelAgentBindingService())
	t.Cleanup(func() { ws.Stop(context.Background()) })

	tr := &fakeAITrigger{}
	ing := NewInboxIngressService()
	ing.cache = newIsolatedCacheForTest(t)
	fixture := &replyIngressFixture{ctx: ctx, database: db, svc: ing, trigger: tr, scope: inboxScopeForChannelAccount("qq", accountID)}
	ing.SetAITrigger(fixture)
	ws.SetIngressSvc(ing)

	salesEntry := batchKSalesEngineEntryCounter(t)

	// 前提 1：守卫只有在 triggerAI 本应为 true 时才有牙齿，所以必须先把它成立的条件钉住。
	ws.SetSalesEngine(ctx, &SalesEngine{})
	SetSalesEngineHandleFault(func(*SalesRequest) error { return errors.New("批 K 仅记录销售引擎入口") })
	t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
	if !ws.shouldTriggerAI(ctx, ChannelQQ, accountID) {
		t.Fatal("前置不成立：QQ 账号的 AI 开关没生效，守卫这一格无从判定（后面的 0 次断言没有意义）")
	}

	// 正例腿（先跑）：证明总线接缝是活的，否则下面的 0 次分不清是守卫挡下了还是根本没接上。
	controlPayload, controlSource := batchKReplySource(t, ctx, ws, "qq", accountID, "k-control", "k-control-conv", "", "控制腿咨询")
	ws.triggerSalesEngine(ctx, ChannelQQ, accountID, controlPayload, controlSource)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && salesEntry() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if got := salesEntry(); got != 1 {
		t.Fatalf("triggerSalesEngine 没在总线上留下计数（got %d）——计数器是哑的，本用例的 0 次断言不成立", got)
	}
	if !replyMetadataBool(controlSource.Extra, "reply_authorization_checked") {
		t.Fatal("QQ 控制腿必须经过强制回复授权")
	}
	batchKRequireReplyBatch(t, ctx, db, "qq", accountID, "k-control")
	base := salesEntry()

	evtID := fmt.Sprintf("k-qq-dup-%d", time.Now().UnixNano())
	batchKGrantReplyGroup(t, ctx, "qq", accountID, "G-k-"+evtID, model.JSONStrings{"产品"}, model.JSONStrings{"介绍"})
	raw := batchKQQGroupEvent(evtID, "能介绍一下产品吗")
	evt := &model.WebhookEvent{
		TenantID:  tenant.DefaultTenantID,
		GroupCode: string(ChannelQQ), EventID: evtID, EventType: "message",
		AccountID: accountID, RawData: string(raw), Processed: false,
	}
	if err := db.Create(evt).Error; err != nil {
		t.Fatalf("seed event: %v", err)
	}

	// 生产入口是 Receive → 队列 → handleJob；这里直调 handleJob，被测判据就在该函数体内。
	ws.handleJob(ctx, &webhookJob{event: evt, raw: raw, channel: ChannelQQ, account: accountID})

	// 到达见证：message_hub 落在 dispatch 之后、AI 触发判定之前。缺了这一步，
	// 「0 次触发」也可能只是 handleJob 中途 return（非消息事件 / dispatch 失败）。
	var unified int64
	if err := db.Model(&model.MessageHub{}).Where("group_code = ? AND account_id = ? AND msg_id = ?", "sagex", accountID, "qq_evt_"+evtID).Count(&unified).Error; err != nil {
		t.Fatalf("count unified: %v", err)
	}
	if unified != 1 {
		t.Fatalf("QQ 入站应恰好落库一行，实际 %d 行", unified)
	}

	if tr.called != 1 {
		t.Fatalf("QQ 入站的 AI 触发归属在中台 Ingress，期望恰好 1 次，实际 %d 次", tr.called)
	}
	if tr.lastChannel != "qq" || tr.lastAccount != accountID || tr.lastEventID != "qq_evt_"+evtID {
		t.Fatalf("中台触发的不是这条 QQ 消息：channel=%q event_id=%q want qq / qq_evt_%s",
			tr.lastChannel, tr.lastEventID, evtID)
	}
	if tr.lastMeta == nil || !tr.lastMeta.IsGroup || tr.lastMeta.GroupID != "G-k-"+evtID || tr.lastContent != "能介绍一下产品吗" {
		t.Fatalf("QQ 群消息的会话或正文不匹配，实际 %+v，正文 %q", tr.lastMeta, tr.lastContent)
	}
	fixture.requireClaim(t, "qq_evt_"+evtID)

	event.StopGlobal()
	if got := salesEntry() - base; got != 0 {
		t.Fatalf("同一条 QQ 消息在 handleJob 里被二次触发 AI（就是双重回复那个老病），多打 %d 次；承重守卫是 webhook.go 的 channel != ChannelQQ", got)
	}

	dyEvtID := fmt.Sprintf("k-dy-%d", time.Now().UnixNano())
	dyAccountID := seedCanonicalBridgeOutboundAccount(t, db, tenant.DefaultTenantID, "douyin", "batchk-douyin")
	seedCanonicalAccountReplyPolicy(t, db, tenant.DefaultTenantID, dyAccountID, agent.AgentID)
	batchKEnforceReplyPolicy(t, ctx, db, "douyin", dyAccountID)
	douyinSalesEntry := batchKSalesEngineEntryCounter(t)
	dyEvt := &model.WebhookEvent{
		TenantID:  tenant.DefaultTenantID,
		GroupCode: string(ChannelDouyin), EventID: dyEvtID, EventType: "message",
		AccountID: dyAccountID, RawData: `{"event_id":"` + dyEvtID + `"}`, Processed: false,
	}
	if err := db.Create(dyEvt).Error; err != nil {
		t.Fatalf("seed douyin event: %v", err)
	}
	ws.handleJob(ctx, &webhookJob{
		event: dyEvt, raw: []byte(`{"event_id":"` + dyEvtID + `"}`), channel: ChannelDouyin, account: dyAccountID,
		payload: &ParsedPayload{EventID: dyEvtID, EventType: "message", Sender: "u-k-dy", ChatID: "c-k-dy", Content: "控制腿抖音咨询"},
	})
	var dyHub int64
	if err := db.Model(&model.MessageHub{}).Where("account_id = ? AND sender_id = ?", dyAccountID, "u-k-dy").Count(&dyHub).Error; err != nil {
		t.Fatalf("count douyin hub: %v", err)
	}
	if dyHub == 0 {
		t.Fatal("抖音那一臂没产出 hub 行（triggerAI 的前置 hubMsg != nil 不成立）——下面的 1 次断言无效")
	}
	var dySource model.MessageHub
	if err := db.Where("group_code = ? AND account_id = ? AND sender_id = ? AND direction = ?", "sagex", dyAccountID, "u-k-dy", "inbound").Take(&dySource).Error; err != nil {
		t.Fatal(err)
	}
	event.StopGlobal()
	if got := douyinSalesEntry(); got != 1 {
		t.Fatalf("抖音入箱生成仍应保留一次客户消息通知，实际 %d 次", got)
	}
	if tr.called != 2 || tr.lastChannel != "douyin" || tr.lastAccount != dyAccountID || tr.lastEventID != dySource.MsgID {
		t.Fatalf("QQ 加抖音应各经入箱触发一次，实际累计 %d 次，渠道 %q，账号 %q，事件 %q", tr.called, tr.lastChannel, tr.lastAccount, tr.lastEventID)
	}
	batchKRequireReplyBatch(t, ctx, db, "douyin", dyAccountID, dySource.MsgID)
}
