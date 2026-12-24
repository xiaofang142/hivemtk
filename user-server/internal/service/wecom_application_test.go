package service

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestWeComApplicationTokenScopeAndRotation(t *testing.T) {
	database := senderTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 7)
	account := &model.WeComAccount{TenantID: 7, CorpID: "ww-team", AgentID: 42, AgentSecret: "initial", Status: 1, AccessToken: "cached", TokenExpires: time.Now().Add(time.Hour)}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	var calls []goldenCall
	senderCapture(t, newGoldenRouter(t), "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
		"/cgi-bin/gettoken": func(request *http.Request) (int, string) {
			if request.URL.Query().Get("corpsecret") != "rotated" {
				t.Error("刷新使用了已轮换的旧凭据")
			}
			return 200, `{"errcode":0,"access_token":"current","expires_in":7200}`
		},
	})
	svc := NewWeComService()
	if token, err := svc.GetAccessToken(tenant.WithTenantID(ctx, 8), account); err == nil || token != "" {
		t.Error("跨租户读取了缓存令牌")
	}
	updated, err := svc.UpdateAccount(ctx, account.ID, &CreateAccountRequest{CorpID: account.CorpID, AgentID: account.AgentID, AgentSecret: "rotated"})
	if err != nil {
		t.Fatal(err)
	}
	if token, err := svc.GetAccessToken(ctx, account); err == nil || token != "" {
		t.Error("轮换后旧账号快照仍能取得令牌")
	}
	if err := svc.accountRepo.StoreApplicationToken(ctx, account, "expired", time.Now().Add(time.Hour)); err == nil {
		t.Error("旧凭据的刷新结果覆盖了新配置")
	}
	for range 2 {
		if token, err := svc.GetAccessToken(ctx, updated); err != nil || token != "current" {
			t.Fatalf("轮换后获取新令牌失败，错误 %v", err)
		}
	}
	if len(calls) != 1 {
		t.Fatalf("轮换后应只刷新一次，实际请求 %d 次", len(calls))
	}
}

func TestWeComApplicationMemberReplyAndTakeover(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "")
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, model.ChannelWeCom, "41", &model.WeComAccount{}, &model.WebhookEvent{}, &model.ChannelRouteRule{}, &model.CustomerSession{}, &model.AIAgent{})
	globalConfigParamMu.RLock()
	previousParams := globalConfigParam
	globalConfigParamMu.RUnlock()
	t.Cleanup(func() { SetGlobalForTest(previousParams) })
	paramTenantID, _ := tenantParamScope(f.ctx)
	SetGlobalForTest(&ConfigParamService{cache: map[string]paramEntry{
		tenantCachePrefix(paramTenantID) + "bridge." + BridgeAIDebounceParam: {value: "0", expiresAt: time.Now().Add(time.Hour)},
	}, loaded: make(map[string]bool)})
	if seconds := BridgeAIDebounceSeconds(f.ctx); seconds != 0 {
		t.Fatalf("成员回复夹具必须通过参数中心显式关闭防抖，实际 %d 秒", seconds)
	}
	account, key := n08Seed(t, f.database, 41)
	if err := f.database.WithContext(f.ctx).Model(&model.ChannelAccount{}).Where("name = ?", "41").Update("group_reply_enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.database.Model(account).Update("ai_agent_enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	decision, err := NewAccountMessageGate().Decide(f.ctx, AccountMessageScope{Namespace: AccountNamespacePlatform, GroupCode: model.ChannelWeCom, AccountID: "41"}, AccountMessageReply)
	if err != nil || !decision.Enabled || decision.Account == nil {
		t.Fatalf("企微成员回复必须绑定真实账号，实际 %+v，错误 %v", decision, err)
	}
	agent := model.AIAgent{ID: decision.AgentID, TenantID: account.TenantID, AgentCode: "wecom-member-reply", Name: "企微成员回复", Persona: "处理成员咨询", Status: 1}
	if err := f.database.WithContext(f.ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	policy := model.AgentQualityPolicy{TenantID: account.TenantID, AccountID: decision.Account.ID, GroupCode: model.ChannelWeCom, Module: "reply", AgentID: agent.ID, Mode: "enforce", Version: 1, IsCurrent: true}
	if err := f.database.WithContext(f.ctx).Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	ws := &WebhookService{
		eventRepo: repository.NewWebhookEventRepository(), wecomRepo: repository.NewWeComAccountRepository(), ingressSvc: f.svc,
	}
	if !ws.connected() {
		t.Fatal("企微回调夹具必须装配真实连接的事件仓储")
	}
	dispatch := func(id, member, kind, extra string) *model.MessageHub {
		t.Helper()
		plain := fmt.Sprintf(`{"ToUserName":"%s","AgentID":%d,"CreateTime":%d,"FromUserName":"%s","MsgType":"%s","MsgId":%s,"Content":"咨询试用"%s}`, account.CorpID, account.AgentID, time.Now().Unix(), member, kind, id, extra)
		enc := wecomOfficialEncrypt(t, key, plain, account.CorpID)
		raw := n08EnvelopeXML(enc)
		request := &ReceiveRequest{AccountID: "41", Channel: ChannelWeCom, Body: raw, Query: n08Query(account.CallbackToken, enc)}
		if _, err := ws.verifiedWeComPayload(tenant.WithTenantID(f.ctx, 9), request); err == nil {
			t.Fatal("跨租户回调被接收")
		}
		badSignature := *request
		badSignature.Query = map[string]string{"timestamp": request.Query["timestamp"], "nonce": request.Query["nonce"], "msg_signature": "invalid"}
		if _, err := ws.verifiedWeComPayload(f.ctx, &badSignature); err == nil {
			t.Fatal("错误签名不得通过企微应用验证")
		}
		wrongAccount := *request
		wrongAccount.AccountID = "42"
		if _, err := ws.verifiedWeComPayload(f.ctx, &wrongAccount); err == nil {
			t.Fatal("有效签名不得借用不存在的应用账号")
		}
		payload, err := ws.verifiedWeComPayload(f.ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		hub, err := ws.dispatchWeCom(f.ctx, "41", payload, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return hub
	}
	const original = "987654321012345678"
	dispatch(original, "staff", "text", "")
	dispatch(original, "staff", "text", "")
	dispatch("2", "staff", "text", `,"ChatId":"group"`)
	dispatch("2", "staff", "text", `,"ChatId":"group"`)
	dispatch("3", "staff", "image", "")
	dispatch("4", "staff", "event", `,"Event":"enter_agent"`)
	if f.trigger.called != 1 || f.trigger.lastConv != "wecom-41-staff" || f.trigger.lastMeta.WeComMemberID != "staff" || f.trigger.lastMeta.ChannelMsgID != original {
		t.Fatalf("只有成员私聊文本能触发一次，实际 %+v", f.trigger)
	}
	f.requireClaim(t, original)
	if f.trigger.lastMeta.ReplyAuthorization == nil || !f.trigger.lastMeta.ReplyAuthorization.Enforced || !f.trigger.lastMeta.ReplyAuthorization.Allowed {
		t.Fatal("成员私聊正例必须经过强制回复授权")
	}
	var receipts int64
	if err := f.database.WithContext(f.ctx).Model(&model.ReplyMessageReceipt{}).Count(&receipts).Error; err != nil || receipts != 1 {
		t.Errorf("仅私聊文本可注册批次，收据 %d，错误 %v", receipts, err)
	}
	const lockedSession = "sess_wecom_41_second"
	if err := f.svc.LockSessionForHuman(f.ctx, lockedSession, "人工回复"); err != nil {
		t.Fatal(err)
	}
	last := dispatch("5", "second", "text", "")
	if last == nil {
		t.Fatal("人工接管期间也必须入箱")
	}
	lockedSource, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, model.ChannelWeCom, "41", last.ConversationID, "5")
	if err != nil || lockedSource == nil || lockedSource.Direction != "inbound" {
		t.Fatalf("人工期消息必须真实持久化，实际 %+v，错误 %v", lockedSource, err)
	}
	requireNoLockedReceipt := func() {
		t.Helper()
		var count int64
		if err := f.database.WithContext(f.ctx).Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND hub_id = ?", lockedSource.TenantID, lockedSource.ID).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("人工期消息不得成为回复候选，收据 %d，错误 %v", count, err)
		}
	}
	requireNoLockedReceipt()
	worker := NewAIReplyRecoveryWorker(nil, f.svc)
	if !worker.sessionHumanLocked(f.ctx, last) || aiReplyRecoveryEvent(last).SessionID != lockedSession || f.trigger.called != 1 {
		t.Errorf("接管应阻止实时及恢复触发，实际触发 %d 次", f.trigger.called)
	}
	other := *last
	other.AccountID = "42"
	if worker.sessionHumanLocked(f.ctx, &other) {
		t.Error("接管影响了其他应用")
	}
	if outcome := f.svc.attemptAITrigger(f.ctx, aiReplyRecoveryEvent(last), "delayed"); outcome == aiTriggerStarted {
		t.Error("延迟触发绕过了人工接管")
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, last.ConversationID, "", f.scope)
	if f.trigger.called != 1 {
		t.Errorf("补触发绕过了人工接管，触发 %d 次", f.trigger.called)
	}
	if err := f.svc.UnlockSessionForHuman(f.ctx, lockedSession); err != nil {
		t.Fatal(err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, last.ConversationID, lockedSession, f.scope)
	if f.trigger.called != 1 {
		t.Fatalf("释放人工接管不得自动重放人工期消息，实际触发 %d 次", f.trigger.called)
	}
	requireNoLockedReceipt()
	if future := dispatch("6", "second", "text", ""); future == nil {
		t.Fatal("释放接管后的新消息必须入箱")
	}
	if f.trigger.called != 2 || f.trigger.lastMeta.WeComMemberID != "second" {
		t.Fatalf("解除接管后只有新消息可以恢复触发，实际 %+v", f.trigger)
	}
	f.requireClaim(t, "6")
	requireNoLockedReceipt()
	updated := f.database.WithContext(f.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", account.TenantID, decision.Account.ID).Update("private_reply_enabled", false)
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("撤销私聊回复权限必须更新一个真实账号，实际 %d 行，错误 %v", updated.RowsAffected, updated.Error)
	}
	if blocked := dispatch("7", "third", "text", ""); blocked == nil || f.trigger.called != 2 {
		t.Fatalf("撤权后的新消息仍须入箱且不得触发，实际 %+v，次数 %d", blocked, f.trigger.called)
	}
	if err := f.database.WithContext(f.ctx).Model(&model.ReplyMessageReceipt{}).Count(&receipts).Error; err != nil || receipts != 2 {
		t.Fatalf("仅两条有权限的新私聊可注册回复收据，实际 %d，错误 %v", receipts, err)
	}
}

func TestWeComApplicationSessionsAreAccountScoped(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CustomerSession{})
	orchestrator := &SmartCSOrchestrator{sessionRepo: repository.NewCustomerSessionRepositoryWithDB(database)}
	for _, account := range []string{"41", "42", "41"} {
		in := &IncomingContext{GroupCode: model.ChannelWeCom, AccountID: account, SenderID: "staff", OneID: "staff", Content: "咨询"}
		session, err := orchestrator.findOrCreateSession(outboundTestContext(), in)
		if err != nil || session.SessionID != "sess_wecom_"+account+"_staff" || session.AccountID != account {
			t.Fatalf("应用 %s 复用了错误的成员会话 %+v，错误 %v", account, session, err)
		}
	}
}

func TestWeComApplicationRejectsUnconfirmedDelivery(t *testing.T) {
	quietHoursOffForTest(t)
	t.Setenv("WECOM_ALLOW_OUTBOUND", "1")
	t.Setenv("WECOM_DISABLE_OUTBOUND", "0")
	database := senderTestDB(t)
	account := &model.WeComAccount{ID: 24, TenantID: 1, CorpID: "corp", AgentID: 42, CorpSecret: "sim", Status: 1, WebhookEnabled: true, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	router := newGoldenRouter(t)
	var calls []goldenCall
	senderCapture(t, router, "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
		"/cgi-bin/gettoken":     func(*http.Request) (int, string) { return 200, `{"errcode":0,"access_token":"sim","expires_in":7200}` },
		"/cgi-bin/message/send": func(*http.Request) (int, string) { return 200, `{"errcode":0}` },
	})
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	ctx := outboundTestContext()
	source := &model.MessageHub{TenantID: 1, GroupCode: "wecom", AccountID: "24", Direction: "inbound", SenderID: "staff", MsgID: "missing-receipt", ConversationID: "wecom-24-staff", Extra: model.JSONMap{"wecom_member_id": "staff"}}
	payload := &ParsedPayload{Sender: source.SenderID, EventID: source.MsgID, ChatID: source.ConversationID}
	sent, err := svc.sendOutbound(ctx, ChannelWeCom, "24", payload, "测试", source, nil)
	var rows []model.MessageHub
	if queryErr := database.Where("direction = ?", "outbound").Find(&rows).Error; queryErr != nil || sent || err == nil || len(rows) != 1 || rows[0].Status != "unknown" || len(calls) != 2 {
		t.Fatalf("缺少 msgid 应只写一条待核实记录，发送 %v，错误 %v，记录 %d，调用 %d", sent, err, len(rows), len(calls))
	}
	var retries int64
	if err := database.Model(&model.DelayedOutboundReply{}).Count(&retries).Error; err != nil || retries != 0 {
		t.Fatalf("回执不明不能自动重试，任务数 %d，错误 %v", retries, err)
	}
	if err := database.First(account, account.ID).Error; err != nil || account.DailyMsgUsed != 1 || account.TotalSent != 1 {
		t.Fatalf("回执不明应保留一份配额，已用 %d，错误 %v", account.DailyMsgUsed, err)
	}
}

func TestWeComApplicationMissingCredentialsCannotSucceed(t *testing.T) {
	t.Setenv("WECOM_ALLOW_OUTBOUND", "1")
	t.Setenv("WECOM_DISABLE_OUTBOUND", "0")
	database := senderTestDB(t)
	account := &model.WeComAccount{ID: 25, TenantID: 1, CorpID: "corp", AgentID: 42, Status: 1, WebhookEnabled: true, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	for _, member := range []string{"staff", "@all", "staff|other"} {
		var failure error
		row := &model.MessageHub{ID: 1, TenantID: 1, GroupCode: "wecom", AccountID: "25", ReceiverID: member, ConversationID: "wecom-25-" + member, Direction: "outbound", Status: OutboundStatusPending, Content: "测试", Extra: model.JSONMap{"wecom_member_id": member}}
		result := (&WeComOutboundSender{svc: svc}).Send(outboundTestContext(), &OutboundRequest{Channel: ChannelWeCom, AccountID: "25", Hub: row, Content: row.Content, Payload: &ParsedPayload{Sender: member}, Fail: func(err error) { failure = err }})
		if result.Sent || failure == nil {
			t.Errorf("缺少凭据或收件人错误时不应成功，收件人 %s", member)
		}
	}
	if err := database.First(account, account.ID).Error; err != nil || account.DailyMsgUsed != 0 {
		t.Fatalf("未发送不应扣减配额，已用 %d，错误 %v", account.DailyMsgUsed, err)
	}
}

func TestWeComApplicationTakeoverBeforeSend(t *testing.T) {
	quietHoursOffForTest(t)
	t.Setenv("WECOM_ALLOW_OUTBOUND", "1")
	t.Setenv("WECOM_DISABLE_OUTBOUND", "0")
	database := senderTestDB(t)
	account := &model.WeComAccount{ID: 27, TenantID: 7, CorpID: "corp", AgentID: 42, AgentSecret: "sim", Status: 1, WebhookEnabled: true, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	var calls []goldenCall
	senderCapture(t, newGoldenRouter(t), "qyapi.weixin.qq.com", &calls, nil)
	ctx := tenant.WithTenantID(context.Background(), account.TenantID)
	locks := cache.NewMemoryCache()
	t.Cleanup(locks.Close)
	ingress := &InboxIngressService{cache: locks}
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	svc.SetIngressSvc(ingress)
	source := &model.MessageHub{TenantID: 7, GroupCode: "wecom", AccountID: "27", Direction: "inbound", SenderID: "staff", MsgID: "takeover", ConversationID: "wecom-27-staff", Extra: model.JSONMap{"wecom_member_id": "staff"}}
	payload := &ParsedPayload{Sender: source.SenderID, EventID: source.MsgID, ChatID: source.ConversationID}
	if err := ingress.LockSessionForHuman(ctx, "sess_wecom_27_staff", "人工回复"); err != nil {
		t.Fatal(err)
	}
	sent, err := svc.sendOutbound(ctx, ChannelWeCom, "27", payload, "测试", source, nil)
	var row model.MessageHub
	if queryErr := database.Where("direction = ?", "outbound").First(&row).Error; queryErr != nil || sent || err == nil || !row.IsAIReply || row.Status != OutboundStatusSendFailed || len(calls) != 0 {
		t.Fatalf("接管后应在调用平台前终止自动回复，状态 %s，调用 %d，错误 %v，查询 %v", row.Status, len(calls), err, queryErr)
	}
	if err := database.First(account, account.ID).Error; err != nil || account.DailyMsgUsed != 0 || account.TotalSent != 0 {
		t.Fatalf("接管后不应扣减额度，已用 %d，错误 %v", account.DailyMsgUsed, err)
	}
}

func TestWeComApplicationSettlementSurvivesCancellation(t *testing.T) {
	quietHoursOffForTest(t)
	t.Setenv("WECOM_ALLOW_OUTBOUND", "1")
	t.Setenv("WECOM_DISABLE_OUTBOUND", "0")
	for _, receipt := range []struct {
		name, body, status string
		used               int
	}{
		{"rejected", `{"errcode":0,"invaliduser":"staff","msgid":"rejected"}`, OutboundStatusSendFailed, 0},
		{"unknown", `{"errcode":0}`, "unknown", 1},
		{"accepted", `{"errcode":0,"msgid":"receipt"}`, OutboundStatusSent, 1},
	} {
		t.Run(receipt.name, func(t *testing.T) {
			database := senderTestDB(t)
			account := &model.WeComAccount{ID: 26, TenantID: 7, CorpID: "corp", AgentID: 42, AgentSecret: "sim", Status: 1, WebhookEnabled: true, AIAgentEnabled: true}
			if err := database.Create(account).Error; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), account.TenantID))
			defer cancel()
			var calls []goldenCall
			senderCapture(t, newGoldenRouter(t), "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
				"/cgi-bin/gettoken":     func(*http.Request) (int, string) { return 200, `{"errcode":0,"access_token":"sim","expires_in":7200}` },
				"/cgi-bin/message/send": func(*http.Request) (int, string) { cancel(); return 200, receipt.body },
			})
			svc := NewWebhookService()
			t.Cleanup(func() { svc.Stop(context.Background()) })
			source := &model.MessageHub{TenantID: account.TenantID, GroupCode: "wecom", AccountID: "26", Direction: "inbound", SenderID: "staff", MsgID: receipt.name, ConversationID: "wecom-26-staff", Extra: model.JSONMap{"wecom_member_id": "staff"}}
			payload := &ParsedPayload{Sender: source.SenderID, EventID: source.MsgID, ChatID: source.ConversationID}
			sent, err := svc.sendOutbound(ctx, ChannelWeCom, "26", payload, "测试", source, nil)
			var row model.MessageHub
			wantSent := receipt.status == OutboundStatusSent
			if queryErr := database.Where("direction = ?", "outbound").First(&row).Error; queryErr != nil || sent != wantSent || (err == nil) != wantSent || row.Status != receipt.status || len(calls) != 2 {
				t.Errorf("取消后应结算为 %s，实际 %s，错误 %v，调用 %d", receipt.status, row.Status, err, len(calls))
			}
			if err := database.First(account, account.ID).Error; err != nil || account.DailyMsgUsed != receipt.used || account.TotalSent != int64(receipt.used) {
				t.Fatalf("预期保留 %d 份配额，实际 %d，错误 %v", receipt.used, account.DailyMsgUsed, err)
			}
			var messages []model.WeComMessage
			if err := database.Find(&messages).Error; err != nil || (!wantSent && len(messages) != 0) || (wantSent && (len(messages) != 1 || messages[0].TenantID != account.TenantID || messages[0].AccountID != account.ID || messages[0].ToUser != source.SenderID || messages[0].MsgID != "receipt")) {
				t.Fatalf("发送日志与应用、租户或回执不符，记录数 %d，错误 %v", len(messages), err)
			}
		})
	}
}

func TestWeComApplicationReplyEligible_SupportsMemberAndGroup(t *testing.T) {
	private := &model.MessageEvent{
		GroupCode: model.ChannelWeCom, SenderID: "member", ConversationID: "wecom-4-member",
		MsgType: model.MsgTypeText, Extra: model.JSONMap{
			"account_id": "4", "account_namespace": AccountNamespacePlatform, "wecom_member_id": "member", "wecom_msg_type": "text",
		},
	}
	if !weComApplicationReplyEligible(private) {
		t.Fatal("合法企业微信私聊文本应可触发自动回复")
	}
	group := &model.MessageEvent{
		GroupCode: model.ChannelWeCom, SenderID: "member", ConversationID: "wecom-group-4-chat-1", IsGroup: true, GroupID: "chat-1",
		MsgType: model.MsgTypeText, Extra: model.JSONMap{
			"account_id": "4", "account_namespace": AccountNamespacePlatform, "wecom_member_id": "member", "wecom_msg_type": "text",
		},
	}
	if !weComApplicationReplyEligible(group) {
		t.Fatal("合法企业微信群聊文本应可触发自动回复")
	}
	group.ConversationID = "wecom-4-member"
	if weComApplicationReplyEligible(group) {
		t.Fatal("群聊会话标识不匹配不得触发")
	}
	if !isWeComExternalRecipient(&model.MessageHub{Extra: model.JSONMap{"wecom_external_contact": true}}, "any") ||
		!isWeComExternalRecipient(nil, "wm-external") || isWeComExternalRecipient(nil, "XiaoHuangPei") {
		t.Fatal("外部联系人识别异常")
	}
}
