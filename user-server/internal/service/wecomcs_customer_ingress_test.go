package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestWeComCSPrivateAccountDefaults(t *testing.T) {
	if channelTypeForPlatform(model.ChannelWeComCS) != "dm" || platformAccountType(model.ChannelWeComCS) != "dm" {
		t.Fatal("微信客服的渠道与账号均应按私聊创建")
	}
}

func newWeComCSIngressFixture(t *testing.T) *replyIngressFixture {
	t.Helper()
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, model.ChannelWeComCS, "41", &model.AdapterAccount{}, &model.ChannelRouteRule{})
	account := &model.AdapterAccount{ID: 41, AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := f.database.WithContext(f.ctx).Create(account).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func TestWeComCSRecoverySkipsCardAfterPendingText(t *testing.T) {
	f := newWeComCSIngressFixture(t)
	question := f.inbound("question", "buyer", "营业时间", time.Now().Add(-time.Second))
	question.Extra["account_namespace"] = AccountNamespacePlatform
	f.registerInbound(t, question)
	card := f.inbound("card", "buyer", "商品详情", time.Now())
	card.MsgType = model.MsgTypeCard
	card.Extra["account_namespace"] = AccountNamespacePlatform
	if err := f.svc.persistMessage(f.ctx, card); err != nil {
		t.Fatal(err)
	}
	last, err := f.svc.hubRepo.GetLastInboundInScope(f.ctx, model.ChannelWeComCS, "41", "buyer")
	if err != nil || last == nil || last.MsgID != "card" {
		t.Fatalf("末条应为卡片，实际 %v，错误 %v", last, err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, "buyer", "wecomcs:41:buyer", f.scope)
	outcome := f.svc.attemptAITrigger(f.ctx, aiReplyRecoveryEvent(last), "card-recovery")
	if f.trigger.called != 0 || outcome != aiTriggerPolicyDenied {
		t.Errorf("卡片不能触发补偿回复，触发 %d 次，恢复结果 %v", f.trigger.called, outcome)
	}
	f.requirePendingReceipt(t, question)
}

func TestWeComCSMixedPagePersistsBeforeCursorAdvance(t *testing.T) {
	f := newWeComCSIngressFixture(t)
	if err := f.svc.LockSessionForHuman(f.ctx, "wecomcs:41:assisted", "客服接管"); err != nil {
		t.Fatal(err)
	}
	type expectedMessage struct{ id, buyer, source, kind, text string }
	expected := []expectedMessage{
		{"app", "buyer", "miniprogram", "card", "[小程序]"},
		{"site", "buyer", "link", "link", "[链接]"},
		{"shop", "buyer", "location", "location", "[位置]"},
		{"other", "buyer", "future_type", "card", "[未知消息]"},
		{"human", "assisted", "text", "text", "已转人工"},
		{"literal", "assisted", "text", "text", "[图片]"},
		{"question", "buyer", "text", "text", "营业时间"},
	}
	var page []wecomcs.SyncMsg
	for _, want := range expected {
		msg := wecomcs.SyncMsg{Origin: 3, OpenKfID: "kf", ExternalUserID: want.buyer, MsgID: want.id, SendTime: time.Now().Unix(), MsgType: want.source}
		if want.source == "text" {
			msg.Text.Content = want.text
		}
		page = append(page, msg)
	}
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gettoken" {
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
			return
		}
		if r.URL.Path != "/cgi-bin/kf/sync_msg" {
			t.Errorf("非预期调用 %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(wecomcs.SyncMsgResp{NextCursor: "after", MsgList: page}); err != nil {
			t.Error(err)
		}
	}))
	defer platform.Close()
	svc := &WebhookService{ingressSvc: f.svc, wecomCSRepo: repository.NewAdapterAccountRepository("wecomcs")}
	svc.wecomCSRepo.SetDB(f.ctx, f.database)
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	for range 2 {
		if err := svc.ensureWeComCS().pullOnce(f.ctx, 41); err != nil {
			t.Fatal(err)
		}
	}
	var account model.AdapterAccount
	if err := f.database.WithContext(f.ctx).First(&account, 41).Error; err != nil || account.SyncCursor != "after" {
		t.Fatalf("游标未保存 %q %v", account.SyncCursor, err)
	}
	var rows []model.MessageHub
	if err := f.database.WithContext(f.ctx).Where("group_code = ? AND account_id = ?", model.ChannelWeComCS, "41").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(expected) {
		t.Errorf("游标已推进，两次拉取后应有 %d 条消息，实际 %d 条", len(expected), len(rows))
	}
	for _, want := range expected {
		hub, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, model.ChannelWeComCS, "41", want.buyer, want.id)
		if err != nil || hub == nil || hub.MsgType != want.kind || hub.Content != want.text || hub.Extra["msg_type"] != want.source {
			t.Errorf("%s 入箱类型、原始类型或内容不符，消息 %v，错误 %v", want.id, hub, err)
		}
	}
	if f.trigger.called != 1 || f.trigger.lastContent != "营业时间" {
		t.Fatalf("仅未接管的客户文本可触发，实际 %d 次，最后内容 %q", f.trigger.called, f.trigger.lastContent)
	}
	f.requireClaim(t, "question")
}
