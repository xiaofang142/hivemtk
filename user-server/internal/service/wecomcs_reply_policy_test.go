package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestWeComCSReplyDeduplicationPerConversation(t *testing.T) {
	var decisions int
	svc := &WebhookService{messageGate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		decisions++
		return nil, ErrChannelIdentityInvalid
	}}}
	messageID := fmt.Sprintf("same-customer-message-%d", time.Now().UnixNano())
	trigger := func(tenantID uint, accountID, customerID string) {
		ctx := tenant.WithTenantID(context.Background(), tenantID)
		svc.TriggerInboundAI(ctx, model.ChannelWeComCS, accountID, customerID, customerID, "咨询", messageID, WithAccountNamespace(AccountNamespacePlatform))
	}
	trigger(1, "41", "buyer")
	trigger(1, "41", "buyer")
	trigger(1, "42", "buyer")
	trigger(1, "41", "another-buyer")
	trigger(2, "41", "buyer")
	if decisions != 4 {
		t.Fatalf("四个独立会话和一次重复通知，实际进入回复策略 %d 次", decisions)
	}
}

func TestWeComCSCustomerReplyBatch(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, model.ChannelWeComCS, "41", &model.AdapterAccount{})
	acc := &model.AdapterAccount{ID: 41, AccountName: "support", CorpID: "corp", Secret: "sim", Token: "fixed", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := f.database.WithContext(f.ctx).Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/sync_msg":
			var body wecomcs.SyncMsgReq
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Token != "" || body.OpenKfID != "kf" {
				t.Error("补拉只能使用客服号与游标")
			}
			switch body.Cursor {
			case "":
				fmt.Fprint(w, `{"errcode":0,"has_more":1,"next_cursor":"page2","msg_list":[]}`)
			case "page2":
				fmt.Fprintf(w, `{"errcode":0,"has_more":0,"next_cursor":"page3","msg_list":[{"origin":4,"msgtype":"event"},{"origin":3,"msgid":"m1","open_kfid":"kf","external_userid":"buyer","send_time":%d,"msgtype":"text","text":{"content":"咨询"}},{"origin":3,"msgid":"m1","open_kfid":"kf","external_userid":"buyer","send_time":%d,"msgtype":"text","text":{"content":"咨询"}}]}`, time.Now().Unix(), time.Now().Unix())
			default:
				fmt.Fprint(w, `{"errcode":0,"has_more":0,"next_cursor":"wrong","msg_list":[{"origin":3,"msgid":"m2","send_time":1700000000,"open_kfid":"other","external_userid":"buyer","msgtype":"text","text":{"content":"跨号"}}]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	svc := &WebhookService{ingressSvc: f.svc, wecomCSRepo: repository.NewAdapterAccountRepository("wecomcs")}
	svc.wecomCSRepo.SetDB(f.ctx, f.database)
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	if err := svc.ensureWeComCS().pullOnce(f.ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 1 || f.trigger.lastAccount != "41" || f.trigger.lastConv != "buyer" || f.trigger.lastContent != "咨询" {
		t.Fatalf("单条客户消息应只触发一个私聊批次，实际触发 %d 次", f.trigger.called)
	}
	f.requireClaim(t, "m1")
	if err := svc.ensureWeComCS().pullOnce(f.ctx, acc.ID); err == nil {
		t.Fatal("错误客服号的消息不能推进游标")
	}
	if err := f.database.WithContext(f.ctx).First(acc, acc.ID).Error; err != nil || acc.SyncCursor != "page3" || f.trigger.called != 1 {
		t.Fatalf("跨号入站或游标错误 %q, %v", acc.SyncCursor, err)
	}
}

func TestWeComCSReplyPolicy(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	svc.SetSalesEngine(ctx, &SalesEngine{})
	acc := &model.AdapterAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1}
	if err := dbutil.GetDB().Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(acc.ID)
	for _, customer := range []string{"0", "2", "3", "4", "9", "missing", "error"} {
		seedInboundHub(t, dbutil.GetDB(), model.ChannelWeComCS, accountID, customer, "customer-"+customer)
	}
	var sends, queries atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			queries.Add(1)
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["open_kfid"] != "kf" {
				t.Error("客服号错误")
			}
			switch customer := body["external_userid"]; customer {
			case "missing":
				fmt.Fprint(w, `{"errcode":0}`)
			case "error":
				fmt.Fprint(w, `{"errcode":40001,"service_state":0}`)
			default:
				fmt.Fprintf(w, `{"errcode":0,"service_state":%s}`, customer)
			}
		case "/cgi-bin/kf/send_msg":
			sends.Add(1)
			fmt.Fprint(w, `{"errcode":0,"msgid":"delivered"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	check := func(customer string, allowed bool) {
		t.Helper()
		before := sends.Load()
		payload, source := replyFor(model.ChannelWeComCS, "", customer, customer)
		sent, failure := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "hello", source, nil)
		if sent != allowed || (failure == nil) != allowed || (sends.Load() == before+1) != allowed {
			t.Errorf("客户 %s 回复结果 %v 错误 %v", customer, sent, failure)
		}
	}
	if !channelHasAIAgentSwitch(ChannelWeComCS) || svc.shouldTriggerAI(ctx, ChannelWeComCS, accountID) {
		t.Error("关闭 AI 时仍能触发")
	}
	check("0", false)
	if err := dbutil.GetDB().Model(acc).Update("ai_agent_enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if !svc.shouldTriggerAI(ctx, ChannelWeComCS, accountID) {
		t.Error("启用后未触发")
	}
	for _, customer := range []string{"2", "3", "4", "9", "missing", "error"} {
		check(customer, false)
	}
	check("0", true)
	if err := dbutil.GetDB().Model(acc).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if svc.shouldTriggerAI(ctx, ChannelWeComCS, accountID) {
		t.Error("停用账号仍能触发")
	}
	check("0", false)
	if sends.Load() != 1 || queries.Load() != 7 {
		t.Errorf("实际发送 %d 次，查询 %d 次", sends.Load(), queries.Load())
	}
}

func TestWeComCSReplyBypassesForbiddenServiceState(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	acc := &model.AdapterAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(acc.ID)
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":48002,"errmsg":"api forbidden"}`)
		case "/cgi-bin/kf/send_msg":
			sends.Add(1)
			fmt.Fprint(w, `{"errcode":0,"msgid":"delivered"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(server.URL)) })
	seedInboundHub(t, database, model.ChannelWeComCS, accountID, "buyer", "hello")
	payload, source := replyFor(model.ChannelWeComCS, "", "buyer", "buyer")
	sent, failure := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "你好", source, nil)
	if !sent || failure != nil || sends.Load() != 1 {
		t.Fatalf("service_state/get 无权限时应依赖 send_msg 校验，sent=%t err=%v sends=%d", sent, failure, sends.Load())
	}
}

func TestWeComCSRecoveryReplaysExpiredNoticeFromSavedCursor(t *testing.T) {
	svc := acceptanceDB(t)
	svc.SetIngressSvc(NewInboxIngressService())
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	acc := &model.AdapterAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AESKey: newWecomEncodingAESKey(t), SyncCursor: "saved"}
	if err := database.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	notice := fmt.Sprintf(`<xml><ToUserName>corp</ToUserName><MsgType>event</MsgType><Event>kf_msg_or_event</Event><Token>expired</Token><OpenKfId>kf</OpenKfId><CreateTime>%d</CreateTime></xml>`, time.Now().Add(-11*time.Minute).Unix())
	ciphertext := wecomOfficialEncrypt(t, acc.AESKey, notice, acc.CorpID)
	event := &model.WebhookEvent{EventID: "recover-wecomcs", GroupCode: model.ChannelWeComCS, AccountID: fmt.Sprint(acc.ID), RawData: "<xml><Encrypt>" + ciphertext + "</Encrypt></xml>"}
	if err := database.Create(event).Error; err != nil {
		t.Fatal(err)
	}
	var pulls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/sync_msg":
			var request wecomcs.SyncMsgReq
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Token != "" || request.Cursor != "saved" || request.OpenKfID != "kf" {
				t.Error("重放应省略过期令牌并保留原游标和客服号")
			}
			if pulls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				fmt.Fprint(w, `{}`)
				return
			}
			fmt.Fprint(w, `{"errcode":0,"next_cursor":"restored","has_more":0,"msg_list":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(server.URL)) })
	scanner := newWebhookRecoveryScanner(svc)
	if scanner.replay(ctx, event) || database.First(event, event.ID).Error != nil || event.Processed || event.RecoveryAttempts != 1 {
		t.Fatal("网关异常应保留待恢复事件并记录失败")
	}
	if !scanner.replay(ctx, event) || database.First(event, event.ID).Error != nil || !event.Processed {
		t.Fatal("恢复成功后应标记处理完成")
	}
	if database.First(acc, acc.ID).Error != nil || acc.SyncCursor != "restored" || pulls.Load() != 2 {
		t.Fatal("重放没有从原游标继续")
	}
}

func TestWeComCSReplyWindowAndQuota(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	acc := &model.AdapterAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(acc.ID)
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			sends.Add(1)
			fmt.Fprint(w, `{"errcode":0,"msgid":"accepted"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(server.URL)) })
	check := func(allowed bool) {
		t.Helper()
		before := sends.Load()
		payload, source := replyFor(model.ChannelWeComCS, "", "buyer", "buyer")
		sent, sendErr := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "答复", source, nil)
		if sent != allowed || (sendErr == nil) != allowed || (sends.Load() == before+1) != allowed {
			t.Errorf("期望允许发送 %t，实际发送 %t，错误 %v", allowed, sent, sendErr)
		}
	}
	seedInboundHub(t, database, model.ChannelWeComCS, "other", "buyer", "other-account")
	check(false)
	old := seedInboundHub(t, database, model.ChannelWeComCS, accountID, "buyer", "expired")
	if err := database.Model(old).Update("sent_at", time.Now().Add(-49*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	check(false)
	seedInboundHub(t, database, model.ChannelWeComCS, accountID, "buyer", "recent")
	for index := range 5 {
		row := &model.MessageHub{GroupCode: model.ChannelWeComCS, AccountID: accountID, Direction: "outbound", ConversationID: "buyer", ReceiverID: "buyer", Status: OutboundStatusSent, SentAt: time.Now(), MsgID: fmt.Sprint(index), MsgType: "text"}
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	check(false)
	seedInboundHub(t, database, model.ChannelWeComCS, accountID, "buyer", "new-inquiry")
	check(true)
}

func TestWeComCSUnconfirmedDeliveryIsNotRetried(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	acc := &model.AdapterAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(acc.ID)
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			sends.Add(1)
			fmt.Fprint(w, `{"errcode":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(server.URL)) })
	payload, _ := replyFor(model.ChannelWeComCS, "cs-unconfirmed", "buyer", "buyer")
	releaseReplyClaimForTest(t, payload.EventID)
	inbound := seedInboundHub(t, database, model.ChannelWeComCS, accountID, payload.Sender, payload.EventID)
	sent, err := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "答复", inbound, nil)
	if sent || err == nil || sends.Load() != 1 {
		t.Fatalf("未确认的接口回执，发送次数 %d, sent=%t err=%v", sends.Load(), sent, err)
	}
	var reply model.MessageHub
	if err := database.Where("account_id = ? AND direction = ?", accountID, "outbound").First(&reply).Error; err != nil || reply.Status != OutboundStatusUnknown {
		t.Errorf("未确认的回复状态 %q, err=%v", reply.Status, err)
	}
	var retries int64
	if err := database.Model(&model.DelayedOutboundReply{}).Where("account_id = ?", accountID).Count(&retries).Error; err != nil || retries != 0 {
		t.Errorf("未确认的回复不应自动重发，重试数 %d, err=%v", retries, err)
	}
	result := svc.outboundWeComCS(ctx, &OutboundRequest{Channel: ChannelWeComCS, AccountID: accountID, Payload: payload, Content: strings.Repeat("字", 683), Fail: func(error) {}})
	if sends.Load() != 1 || result.Sent {
		t.Error("超过 2048 字节的文本不应被平台截断后发送")
	}
}

func TestWeComCSInvalidCustomerPageKeepsCursor(t *testing.T) {
	for _, message := range []string{
		`{"origin":3,"msgid":"m1","external_userid":"buyer","send_time":1700000000,"msgtype":"text"}`,
		`{"origin":3,"msgid":"m1","external_userid":"buyer","open_kfid":"kf1","msgtype":"text"}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/cgi-bin/gettoken" {
				fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
				return
			}
			fmt.Fprintf(w, `{"errcode":0,"has_more":0,"next_cursor":"skip","msg_list":[%s]}`, message)
		}))
		puller, client := faWecomCSSvc(server.URL, func(_ context.Context, _ *core.InboundMessage) (*model.MessageHub, error) {
			t.Error("不完整的客户消息不应入站")
			return nil, nil
		}, nil)
		account := faWecomCSAcc("saved")
		err := puller.pullPages(outboundTestContext(), account, client, "")
		server.Close()
		if err == nil || account.SyncCursor != "saved" {
			t.Errorf("不完整的消息不能推进游标 %q", account.SyncCursor)
		}
	}
}
