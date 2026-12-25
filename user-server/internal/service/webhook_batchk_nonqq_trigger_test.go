package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/event"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func batchKNonQQAccount(t *testing.T, db *gorm.DB, channel WebhookChannel, tag string) string {
	t.Helper()
	var id uint
	switch channel {
	case ChannelWeCom:
		acc := &model.AdapterAccount{
			CorpID: "corp-" + tag, CorpSecret: "sec-" + tag,
			AgentID: 1, CallbackToken: "tok-" + tag,
			EncodingAESKey: newWecomEncodingAESKey(t),
			WebhookEnabled: true, AIAgentEnabled: true, Status: 1,
		}
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("seed wecom account: %v", err)
		}
		id = acc.ID
	case ChannelFeishu:
		acc := &model.AdapterAccount{
			AccountName: "飞书-" + tag, AppID: "app-" + tag, AppSecret: "sec-" + tag,
			WebhookEnabled: true, AIAgentEnabled: true, Status: 1,
		}
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("seed feishu account: %v", err)
		}
		id = acc.ID
	case ChannelWhatsapp:
		acc := &model.AdapterAccount{
			AccountName: "WhatsApp-" + tag, PhoneNumberID: "pn-" + tag,
			WhatsAppBusinessID: "waba-" + tag, AccessToken: "tk-" + tag,
			WebhookEnabled: true, AIAgentEnabled: true, Status: 1,
		}
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("seed whatsapp account: %v", err)
		}
		id = acc.ID
	default:
		t.Fatalf("batchKNonQQAccount 不支持渠道 %s", channel)
	}
	return fmt.Sprintf("%d", id)
}

func TestBatchK_NonQQHomeChannelsTriggerAIExactlyOnce(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	SetSalesEngineHandleFault(func(*SalesRequest) error { return errors.New("非 QQ 控制腿仅记录引擎入口") })
	t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
	cases := []struct {
		name      string
		channel   WebhookChannel
		platform  string
		eventType string
		body      func(tag string) []byte
	}{
		{
			name:      "WeCom",
			channel:   ChannelWeCom,
			platform:  "wecom",
			eventType: "message",
			body: func(tag string) []byte {
				return []byte(`{"ToUserName":"corp-` + tag + `","FromUserName":"wm-user-` + tag +
					`","CreateTime":` + fmt.Sprint(time.Now().Unix()) + `,"AgentID":1,"MsgType":"text","Content":"企微正文",` +
					`"MsgId":"m-k-` + tag + `"}`)
			},
		},
		{
			name:      "Feishu",
			channel:   ChannelFeishu,
			platform:  "feishu",
			eventType: "im.message.receive_v1",
			body: func(tag string) []byte {
				return []byte(`{"schema":"2.0","header":{"event_type":"im.message.receive_v1",` +
					`"app_id":"a","event_id":"e-k-` + tag + `","token":"v"},"event":{` +
					`"sender":{"sender_type":"user","sender_id":{"open_id":"ou-k-` + tag + `"}},` +
					`"message":{"message_id":"om-k-` + tag + `","chat_id":"oc-k-` + tag +
					`","create_time":"` + fmt.Sprint(time.Now().UnixMilli()) + `","chat_type":"p2p","message_type":"text","content":"{\"text\":\"飞书正文\"}"}}}`)
			},
		},
		{
			name:      "WhatsApp",
			channel:   ChannelWhatsapp,
			platform:  "whatsapp",
			eventType: "messages",
			body: func(tag string) []byte {
				return []byte(`{"object":"whatsapp_business_account","entry":[{"id":"waba-` + tag +
					`","changes":[{"value":{"messaging_product":"whatsapp","messages":[{` +
					`"from":"` + tag + `","id":"wamid.k-` + tag +
					`","timestamp":"` + fmt.Sprint(time.Now().Unix()) + `","type":"text","text":{"body":"WhatsApp正文"}}]},` +
					`"field":"messages"}]}]}`)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, restoreHTTP := withCaptureHTTPClient(t)
			defer restoreHTTP()

			db := setupChannelFullDB(t)
			testutil.ResetSchema(t, db, inboundfixture.Models(&model.AIAgent{})...)
			ctx := customEditionContext(tenant.WithTenantID(context.Background(), tenant.DefaultTenantID))
			tag := fmt.Sprintf("k-nonqq-%d", time.Now().UnixNano())
			accountID := batchKNonQQAccount(t, db, c.channel, tag)
			seedPlatformReplyPolicy(t, db, tenant.DefaultTenantID, c.platform, accountID, true, false)
			batchKEnforceReplyPolicy(t, ctx, db, c.platform, accountID)

			salesEntry := batchKSalesEngineEntryCounter(t)

			ws := NewWebhookService()
			ws.SetAgentBindingService(ctx, NewChannelAgentBindingService())
			t.Cleanup(func() { ws.Stop(context.Background()) })

			tr := &fakeAITrigger{}
			ing := NewInboxIngressService()
			ing.cache = newIsolatedCacheForTest(t)
			ing.SetAITrigger(tr)
			ws.SetIngressSvc(ing)

			ws.SetSalesEngine(ctx, &SalesEngine{polisher: NewHumanizePolisher()})
			if !ws.shouldTriggerAI(ctx, c.channel, accountID) {
				t.Fatalf("前置不成立：%s 账号 %s 的 AIAgentEnabled 没让 shouldTriggerAI 放行，"+
					"后面的\"恰好 1 次\"没有意义（这一格测的是开关接线，不是触发归属）", c.channel, accountID)
			}

			raw := c.body(tag)
			if c.channel == ChannelWeCom {
				var account model.AdapterAccount
				if err := db.First(&account, "id = ?", accountID).Error; err != nil {
					t.Fatal(err)
				}
				raw = []byte(`{"Encrypt":"` + wecomOfficialEncrypt(t, account.EncodingAESKey, string(raw), account.CorpID) + `"}`)
			}
			payload, err := ws.ParsePayload(ctx, c.channel, raw)
			if err != nil {
				t.Fatalf("%s ParsePayload: %v", c.channel, err)
			}
			evt := &model.WebhookEvent{
				TenantID:  tenant.DefaultTenantID,
				GroupCode: string(c.channel), EventID: payload.EventID, EventType: c.eventType,
				AccountID: accountID, RawData: string(raw), Processed: false,
			}
			if err := db.Create(evt).Error; err != nil {
				t.Fatalf("seed event: %v", err)
			}

			base := salesEntry()

			ws.handleJob(ctx, &webhookJob{
				event: evt, raw: raw, channel: c.channel, account: accountID, payload: payload,
			})

			var unified int64
			if err := db.Model(&model.MessageHub{}).
				Where("group_code = ? AND account_id = ?", model.Platform(c.platform), accountID).
				Count(&unified).Error; err != nil {
				t.Fatalf("count unified: %v", err)
			}
			if unified == 0 {
				t.Fatalf("handleJob 没走到触发判定那一行（platform=%s 的 message_hub 零行）——后面的计数无效", c.platform)
			}
			var hub int64
			if err := db.Model(&model.MessageHub{}).
				Where("group_code = ? AND account_id = ? AND direction = ?", c.platform, accountID, "inbound").
				Count(&hub).Error; err != nil {
				t.Fatalf("count hub: %v", err)
			}
			if hub == 0 {
				t.Fatalf("%s 那一臂没产出 hub 行（triggerAI 的前置 hubMsg != nil 不成立）——下面的 1 次断言无效", c.platform)
			}
			var source model.MessageHub
			if err := db.WithContext(ctx).Where("group_code = ? AND account_id = ? AND direction = ?", c.platform, accountID, "inbound").Take(&source).Error; err != nil {
				t.Fatal(err)
			}
			batchKRequireReplyBatch(t, ctx, db, c.platform, accountID, source.MsgID)
			event.StopGlobal()

			if c.channel == ChannelWeCom {
				if tr.called != 1 || salesEntry() != base {
					t.Fatalf("企业微信只允许入箱触发一次，入箱 %d 次，回调 %d 次", tr.called, salesEntry()-base)
				}
				return
			}
			expectedIngress := 0
			if c.channel == ChannelFeishu {
				expectedIngress = 1
			}
			if tr.called != expectedIngress {
				t.Fatalf("%s 的入箱触发应为 %d 次，实际 %d 次", c.channel, expectedIngress, tr.called)
			}
			if got := salesEntry() - base; got != 1 {
				t.Fatalf("%s 应保留恰好一次客户消息通知，实际 %d 次", c.channel, got)
			}
		})
	}
}

type batchKIngressChannel struct {
	name     string
	channel  WebhookChannel
	official bool
}

var batchKIngressChannels = []batchKIngressChannel{
	{name: "Feishu", channel: ChannelFeishu, official: true},
	{name: "DouyinOfficial", channel: ChannelDouyin, official: true},
	{name: "DouyinGeneric", channel: ChannelDouyin},
	{name: "TikTokOfficial", channel: ChannelTiktok, official: true},
	{name: "TikTokGeneric", channel: ChannelTiktok},
}

type batchKIngressOwnershipFixture struct {
	ctx           context.Context
	database      *gorm.DB
	webhook       *WebhookService
	ingress       *InboxIngressService
	trigger       *stubAITrigger
	channel       batchKIngressChannel
	accountID     string
	canonicalID   uint
	callbackCalls func() int64
}

func newBatchKIngressOwnershipFixture(t *testing.T, channel batchKIngressChannel) *batchKIngressOwnershipFixture {
	t.Helper()
	ctx := customEditionContext(tenant.ContextWithDefault(context.Background()))
	database := inboundfixture.NewTestDB(t, &model.AdapterAccount{}, &model.AIAgent{}, &model.WebhookEvent{},
		&model.InboxConversation{}, &model.ChannelRouteRule{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{},
		&model.ReplyMessageBatch{}, &model.DelayedOutboundReply{}).WithContext(ctx)
	var accountID string
	if channel.channel == ChannelFeishu {
		accountID = batchKNonQQAccount(t, database, ChannelFeishu, channel.name)
		seedPlatformReplyPolicy(t, database, tenant.WriteTenantID(ctx), string(channel.channel), accountID, true, true)
	} else {
		accountID = seedCanonicalBridgeOutboundAccount(t, database, tenant.WriteTenantID(ctx), string(channel.channel), channel.name)
		seedCanonicalReplyPolicy(t, database, tenant.WriteTenantID(ctx), accountID, true, true)
	}
	batchKEnforceReplyPolicy(t, ctx, database, string(channel.channel), accountID)
	decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{
		Namespace: defaultAccountNamespace(string(channel.channel)), GroupCode: string(channel.channel), AccountID: accountID,
	}, AccountMessageReply)
	if err != nil || !decision.Enabled || decision.Account == nil {
		t.Fatalf("归属夹具必须有真实回复账号，实际 %+v，错误 %v", decision, err)
	}
	ingress := NewInboxIngressService()
	ingress.cache = newIsolatedCacheForTest(t)
	trigger := &stubAITrigger{}
	ingress.SetAITrigger(trigger)
	webhook := &WebhookService{
		eventRepo: repository.NewWebhookEventRepository(), messageHubRepo: ingress.hubRepo,
		feishuRepo: repository.NewAdapterAccountRepository("feishu"), replyAuthorization: NewReplyAuthorizationServiceDefault(),
		agentBindingSvc: NewChannelAgentBindingService(), salesEngine: &SalesEngine{},
	}
	webhook.SetIngressSvc(ingress)
	var callbacks atomic.Int64
	SetSalesEngineHandleFault(func(*SalesRequest) error {
		callbacks.Add(1)
		return errors.New("归属测试只记录回调生成入口")
	})
	t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
	controlPayload, controlSource := batchKReplySource(t, ctx, webhook, string(channel.channel), accountID,
		"ownership-engine-control", "ownership-engine-control", "", "生成入口正控制")
	webhook.triggerSalesEngine(ctx, channel.channel, accountID, controlPayload, controlSource)
	if callbacks.Load() != 1 {
		t.Fatalf("回调生成计数器必须先经真实授权及批次命中一次，实际 %d", callbacks.Load())
	}
	return &batchKIngressOwnershipFixture{ctx: ctx, database: database, webhook: webhook, ingress: ingress,
		trigger: trigger, channel: channel, accountID: accountID, canonicalID: decision.Account.ID,
		callbackCalls: func() int64 { return callbacks.Load() - 1 }}
}

func (fixture *batchKIngressOwnershipFixture) job(t *testing.T, id, conversation, content, messageType string, group bool) (*webhookJob, string) {
	t.Helper()
	encode := func(value any) []byte {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("编码归属测试消息失败，错误 %v", err)
		}
		return encoded
	}
	var raw []byte
	messageID := id
	if fixture.channel.channel == ChannelFeishu {
		chatType := "p2p"
		if group {
			chatType = "group"
		}
		raw = encode(map[string]any{
			"header": map[string]any{"event_id": "event-" + id, "event_type": "im.message.receive_v1"},
			"event": map[string]any{
				"sender": map[string]any{"sender_type": "user", "sender_id": map[string]any{"open_id": "ownership-customer"}},
				"message": map[string]any{"message_id": id, "chat_id": conversation, "chat_type": chatType,
					"message_type": messageType, "create_time": fmt.Sprint(time.Now().UnixMilli()), "content": string(encode(map[string]any{"text": content}))},
			},
		})
	} else if fixture.channel.official {
		eventType := dyEventReceiveMsg
		if group {
			eventType = dyEventGroupRecvMsg
		}
		raw = encode(map[string]any{"event": eventType, "log_id": "log-" + id, "from_user_id": "ownership-customer", "to_user_id": "ownership-bot",
			"content": map[string]any{"server_message_id": "server-" + id, "conversation_short_id": conversation, "message_type": messageType,
				"text": content, "create_time": time.Now().UnixMilli(), "resource_url": "https://media.invalid/ownership.png", "item_id": "item-" + id,
				"user_infos": []map[string]any{{"open_id": "ownership-customer", "nick_name": "咨询客户"}}}})
		_, prefix := douyinPlatformKeyPrefix(fixture.channel.channel)
		messageID = prefix + "_" + fixture.accountID + "_" + douyinMsgKey("server-"+id)
	} else {
		raw = encode(map[string]any{"event_id": id, "event_type": "message", "sender": "ownership-customer", "chat_id": conversation, "content": content})
		_, prefix := douyinPlatformKeyPrefix(fixture.channel.channel)
		messageID = prefix + "_" + fixture.accountID + "_generic_" + ContentHashMsgID(string(fixture.channel.channel), "ownership-customer", content)
	}
	payload, err := fixture.webhook.ParsePayload(fixture.ctx, fixture.channel.channel, raw)
	if err != nil {
		t.Fatalf("解析真实渠道消息失败，错误 %v", err)
	}
	if payload.EventID == "" {
		payload.EventID = officialEventID(fixture.channel.channel, fixture.accountID, raw)
	}
	if payload.EventID == "" {
		payload.EventID = fixture.webhook.generateEventID(fixture.ctx, fixture.channel.channel, fixture.accountID, raw)
	}
	storedEvent := &model.WebhookEvent{TenantID: tenant.WriteTenantID(fixture.ctx), GroupCode: string(fixture.channel.channel),
		AccountID: fixture.accountID, EventID: payload.EventID, EventType: payload.EventType, RawData: string(raw)}
	if err := fixture.database.Create(storedEvent).Error; err != nil {
		t.Fatalf("持久化真实 webhook 事件失败，错误 %v", err)
	}
	return &webhookJob{event: storedEvent, raw: raw, channel: fixture.channel.channel, account: fixture.accountID, payload: payload}, messageID
}

func (fixture *batchKIngressOwnershipFixture) source(t *testing.T, messageID string) model.MessageHub {
	t.Helper()
	var source model.MessageHub
	if err := fixture.database.WithContext(fixture.ctx).Where("group_code = ? AND account_id = ? AND msg_id = ?",
		normalizeServiceGroupCode(string(fixture.channel.channel)), fixture.accountID, messageID).Take(&source).Error; err != nil ||
		source.ID == 0 || source.TenantID != tenant.WriteTenantID(fixture.ctx) || source.Direction != "inbound" {
		t.Fatalf("必须有当前租户的真实入站来源 %s，实际 %+v，错误 %v", messageID, source, err)
	}
	return source
}

func (fixture *batchKIngressOwnershipFixture) requireState(t *testing.T, conversation string, messages, receipts, batches int64, triggers int) {
	t.Helper()
	var sourceIDs []uint
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
		Where("group_code = ? AND account_id = ? AND conversation_id = ?", normalizeServiceGroupCode(string(fixture.channel.channel)), fixture.accountID, conversation).
		Pluck("id", &sourceIDs).Error; err != nil || int64(len(sourceIDs)) != messages {
		t.Fatalf("会话应有 %d 条真实消息，实际 %v，错误 %v", messages, sourceIDs, err)
	}
	var receiptCount, batchCount int64
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND hub_id IN ?", tenant.WriteTenantID(fixture.ctx), sourceIDs).Count(&receiptCount).Error; err != nil || receiptCount != receipts {
		t.Fatalf("会话应有 %d 条回复收据，实际 %d，错误 %v", receipts, receiptCount, err)
	}
	var scopeIDs []string
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ReplyMessageScope{}).
		Where("group_code = ? AND account_id = ? AND conversation_id = ?", normalizeServiceGroupCode(string(fixture.channel.channel)), fixture.accountID, conversation).
		Pluck("scope_id", &scopeIDs).Error; err != nil {
		t.Fatalf("读取真实批次作用域失败，错误 %v", err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ReplyMessageBatch{}).
		Where("tenant_id = ? AND scope_id IN ?", tenant.WriteTenantID(fixture.ctx), scopeIDs).Count(&batchCount).Error; err != nil || batchCount != batches {
		t.Fatalf("会话应有 %d 个回复批次，实际 %d，错误 %v", batches, batchCount, err)
	}
	if fixture.trigger.count() != triggers || fixture.callbackCalls() != 0 {
		t.Fatalf("仅入箱可触发 %d 次，实际入箱 %d、回调生成 %d", triggers, fixture.trigger.count(), fixture.callbackCalls())
	}
}

func (fixture *batchKIngressOwnershipFixture) requireClaim(t *testing.T, sources ...model.MessageHub) {
	t.Helper()
	call := fixture.trigger.last()
	claim := requireDebounceClaim(t, call, len(sources))
	if claim.identity.CanonicalAccountID != fixture.canonicalID || claim.identity.AccountID != fixture.accountID ||
		claim.identity.GroupCode != normalizeServiceGroupCode(string(fixture.channel.channel)) || claim.identity.Namespace != defaultAccountNamespace(string(fixture.channel.channel)) {
		t.Fatalf("触发必须保留 canonical 账号与命名空间，实际 %+v", claim.identity)
	}
	for index, source := range sources {
		if claim.batch.MessageIDs[index] != strconv.FormatUint(uint64(source.ID), 10) {
			t.Fatalf("认领批次只能包含按到达顺序的真实文本来源，实际 %v，来源 %+v", claim.batch.MessageIDs, sources)
		}
		var receipt model.ReplyMessageReceipt
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil ||
			receipt.State != "frozen" || receipt.BatchID != claim.batch.BatchID {
			t.Fatalf("每条真实来源必须冻结在触发批次，实际 %+v，错误 %v", receipt, err)
		}
	}
}

func batchKCaptureCustomerMessages(t *testing.T) func() []event.CustomerMessagePayload {
	t.Helper()
	previous := event.GetGlobalBus()
	bus := event.New(1, 64)
	var mu sync.Mutex
	var messages []event.CustomerMessagePayload
	bus.Subscribe(event.TopicCustomerMessageReceived, func(received event.Event) error {
		if payload, ok := received.Payload.(event.CustomerMessagePayload); ok {
			mu.Lock()
			messages = append(messages, payload)
			mu.Unlock()
		}
		return nil
	})
	event.SetGlobalBus(bus)
	t.Cleanup(func() { bus.Stop(); event.SetGlobalBus(previous) })
	return func() []event.CustomerMessagePayload {
		bus.Stop()
		mu.Lock()
		defer mu.Unlock()
		return append([]event.CustomerMessagePayload(nil), messages...)
	}
}

func TestBatchK_IngressOwnedChannelsPreserveNotificationAndMetadata(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	for _, channel := range batchKIngressChannels {
		t.Run(channel.name, func(t *testing.T) {
			fixture := newBatchKIngressOwnershipFixture(t, channel)
			const conversation = "group_ownership"
			batchKGrantReplyGroup(t, fixture.ctx, string(channel.channel), fixture.accountID, conversation, model.JSONStrings{"产品"}, model.JSONStrings{"介绍"})
			job, messageID := fixture.job(t, "ownership-positive", conversation, "请介绍产品", "text", true)
			drain := batchKCaptureCustomerMessages(t)
			fixture.webhook.handleJob(fixture.ctx, job)
			fixture.requireState(t, conversation, 1, 1, 1, 1)
			source := fixture.source(t, messageID)
			fixture.requireClaim(t, source)
			call := fixture.trigger.last()
			if !call.meta.IsGroup || call.meta.GroupID != conversation || call.meta.ConversationID != conversation ||
				call.meta.MessageID != messageID || call.meta.Direction != "inbound" || call.meta.OriginalSentAt.IsZero() || call.content != "请介绍产品" {
				t.Fatalf("入箱触发必须保留群、会话、消息、方向、时间及正文，实际 %+v", call)
			}
			if channel.channel == ChannelFeishu && (call.meta.ChannelMsgID != messageID || source.Extra["channel_msg_id"] != messageID) {
				t.Fatalf("飞书回复引用必须保留官方消息 ID，实际 %+v，来源 %+v", call.meta, source.Extra)
			}
			if channel.channel != ChannelFeishu && channel.official && (source.Extra["server_message_id"] != "server-ownership-positive" ||
				source.Extra["log_id"] != "log-ownership-positive" || source.ReceiverID != "ownership-bot" || source.SenderName != "咨询客户") {
				t.Fatalf("官方信封的来源元数据不得丢失，实际 %+v", source)
			}
			notifications := drain()
			if len(notifications) != 1 {
				t.Fatalf("一次新入站应恰有一次内容审查／GEO 通知，实际 %+v", notifications)
			}
			notice := notifications[0]
			if notice.TenantID != tenant.WriteTenantID(fixture.ctx) || notice.ChannelType != string(channel.channel) || notice.AccountID != fixture.accountID ||
				notice.CustomerID != source.SenderID || notice.SessionID != conversation || notice.Content != source.Content || notice.TraceID != job.payload.EventID {
				t.Fatalf("通知必须保留既有租户、账号、客户、会话、正文与事件字段，实际 %+v", notice)
			}
			replayDrain := batchKCaptureCustomerMessages(t)
			fixture.webhook.handleJob(fixture.ctx, job)
			fixture.requireState(t, conversation, 1, 1, 1, 1)
			if notifications := replayDrain(); len(notifications) != 0 {
				t.Fatalf("重复回调不得重发通知，实际 %+v", notifications)
			}
		})
	}
}

func TestBatchK_IngressOwnedCallbacksCannotRegisterExcludedSources(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	for _, channel := range batchKIngressChannels {
		for _, exclusion := range []string{"human", "revoked", "media", "foreign_tenant"} {
			t.Run(channel.name+"/"+exclusion, func(t *testing.T) {
				fixture := newBatchKIngressOwnershipFixture(t, channel)
				const conversation = "ownership-exclusion"
				content, messageType := "请介绍产品方案", "text"
				if exclusion == "media" {
					messageType = "image"
					if !channel.official {
						content = "[图片]"
					}
				}
				job, messageID := fixture.job(t, "ownership-excluded", conversation, content, messageType, false)
				if exclusion == "human" {
					if err := fixture.ingress.LockSessionForHuman(fixture.ctx, string(channel.channel)+":ownership-customer", "人工正在处理"); err != nil {
						t.Fatal(err)
					}
				}
				if exclusion == "revoked" {
					updated := fixture.database.Model(&model.ChannelAccount{}).Where("id = ?", fixture.canonicalID).Update("private_reply_enabled", false)
					if updated.Error != nil || updated.RowsAffected != 1 {
						t.Fatalf("撤权必须更新真实账号，错误 %v", updated.Error)
					}
				}
				requestContext := fixture.ctx
				if exclusion == "foreign_tenant" {
					requestContext = customEditionContext(tenant.WithTenantID(context.Background(), tenant.DefaultTenantID+73))
				}
				drain := batchKCaptureCustomerMessages(t)
				fixture.webhook.handleJob(requestContext, job)
				if fixture.trigger.count() != 0 || fixture.callbackCalls() != 0 {
					t.Fatalf("被排除来源不得经任一入口生成，入箱 %d、回调 %d", fixture.trigger.count(), fixture.callbackCalls())
				}
				var receipts int64
				if err := fixture.database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.ReplyMessageReceipt{}).
					Where("hub_id IN (?)", fixture.database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.MessageHub{}).
						Select("id").Where("group_code = ? AND account_id = ? AND msg_id = ?", normalizeServiceGroupCode(string(channel.channel)), fixture.accountID, messageID)).Count(&receipts).Error; err != nil || receipts != 0 {
					t.Fatalf("人工／撤权／媒体／异租户来源必须保持零收据，实际 %d，错误 %v", receipts, err)
				}
				if exclusion != "foreign_tenant" {
					fixture.source(t, messageID)
				}
				wantNotices := 1
				if exclusion == "revoked" || exclusion == "foreign_tenant" {
					wantNotices = 0
				}
				if notices := drain(); len(notices) != wantNotices {
					t.Fatalf("通知保留原账号授权边界，应有 %d 次，实际 %+v", wantNotices, notices)
				}
				if exclusion == "human" {
					if err := fixture.ingress.UnlockSessionForHuman(fixture.ctx, string(channel.channel)+":ownership-customer"); err != nil {
						t.Fatal(err)
					}
					future, futureID := fixture.job(t, "ownership-future", conversation, "现在请介绍交付方式", "text", false)
					futureDrain := batchKCaptureCustomerMessages(t)
					fixture.webhook.handleJob(fixture.ctx, future)
					fixture.requireState(t, conversation, 2, 1, 1, 1)
					fixture.requireClaim(t, fixture.source(t, futureID))
					if notices := futureDrain(); len(notices) != 1 {
						t.Fatalf("解锁后的新消息必须恢复通知，实际 %+v", notices)
					}
				}
			})
		}
	}
}

type batchKDebounceBarrierCache struct {
	cache.Cache
	release <-chan struct{}
}

func (barrier *batchKDebounceBarrierCache) PopAll(ctx context.Context, key string) ([]string, error) {
	<-barrier.release
	return barrier.Cache.PopAll(ctx, key)
}

type batchKDebounceCompletionTrigger struct {
	trigger *stubAITrigger
	done    chan struct{}
	once    sync.Once
}

func (trigger *batchKDebounceCompletionTrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, options ...TriggerInboundOption) {
	trigger.trigger.TriggerInboundAI(ctx, channel, accountID, conversationID, customerID, content, eventID, options...)
	trigger.once.Do(func() { close(trigger.done) })
}

func TestBatchK_IngressOwnedCallbacksRespectDebounceAndThreshold(t *testing.T) {
	for _, channel := range batchKIngressChannels {
		for _, mode := range []string{"debounce", "threshold"} {
			t.Run(channel.name+"/"+mode, func(t *testing.T) {
				t.Setenv("AI_DEBOUNCE_SECONDS", "0")
				fixture := newBatchKIngressOwnershipFixture(t, channel)
				const conversation = "ownership-wait"
				updated := fixture.database.Model(&model.ChannelAccount{}).Where("id = ?", fixture.canonicalID).Update("private_reply_message_threshold", 2)
				if updated.Error != nil || updated.RowsAffected != 1 {
					t.Fatalf("阈值必须更新一个真实账号，错误 %v", updated.Error)
				}
				var release func()
				var completed chan struct{}
				if mode == "debounce" {
					t.Setenv("AI_DEBOUNCE_SECONDS", "1")
					allowWindow := make(chan struct{})
					var once sync.Once
					release = func() { once.Do(func() { close(allowWindow) }) }
					completed = make(chan struct{})
					fixture.ingress.cache = &batchKDebounceBarrierCache{Cache: fixture.ingress.cache, release: allowWindow}
					fixture.ingress.SetAITrigger(&batchKDebounceCompletionTrigger{trigger: fixture.trigger, done: completed})
					t.Cleanup(func() {
						release()
						select {
						case <-completed:
						case <-time.After(5 * time.Second):
							t.Error("防抖回调必须在切换测试库前结束")
						}
					})
				}
				drain := batchKCaptureCustomerMessages(t)
				first, firstID := fixture.job(t, "ownership-wait-one", conversation, "请介绍产品", "text", false)
				fixture.webhook.handleJob(fixture.ctx, first)
				fixture.requireState(t, conversation, 1, 1, 0, 0)
				var receipt model.ReplyMessageReceipt
				firstSource := fixture.source(t, firstID)
				if err := fixture.database.Where("hub_id = ?", firstSource.ID).Take(&receipt).Error; err != nil || receipt.State != "pending" || receipt.BatchID != "" {
					t.Fatalf("回调不得提前认领等待中的真实收据，实际 %+v，错误 %v", receipt, err)
				}
				second, secondID := fixture.job(t, "ownership-wait-two", conversation, "还想了解交付方式", "text", false)
				fixture.webhook.handleJob(fixture.ctx, second)
				if mode == "debounce" {
					fixture.requireState(t, conversation, 2, 2, 0, 0)
					release()
					select {
					case <-completed:
					case <-time.After(5 * time.Second):
						t.Fatal("真实合并窗放行后必须经入箱触发")
					}
				}
				fixture.requireState(t, conversation, 2, 2, 1, 1)
				fixture.requireClaim(t, firstSource, fixture.source(t, secondID))
				if notices := drain(); len(notices) != 2 {
					t.Fatalf("等待合并或阈值时，每条新入站仍各通知一次，实际 %+v", notices)
				}
			})
		}
	}
}
