package controller

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/wecombot"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

func TestWeComApplicationAccountToInbox(t *testing.T) {
	e := newIMPlatformEnv(t)
	if err := e.db.AutoMigrate(&model.AdapterAccount{}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Create(&model.AdapterAccount{TenantID: 7, CorpID: "previous"}).Error; err != nil {
		t.Fatal(err)
	}
	accounts := NewWeComController(nil)
	e.g.POST("/api/wecom/accounts", accounts.CreateAccount)
	e.g.PUT("/api/wecom/accounts/:id", accounts.UpdateAccount)
	key := base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	input := service.CreateAccountRequest{CorpID: "ww-test", AgentID: 1000012, CorpSecret: "sim-secret", CallbackToken: "sim-token", EncodingAESKey: key, WebhookEnabled: true}
	save := func(method, suffix string, status int) wecomAccountVO {
		t.Helper()
		body, _ := json.Marshal(input)
		request := httptest.NewRequest(method, "/api/wecom/accounts"+suffix, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		ctx := edition.WithContext(tenant.WithTenantID(request.Context(), 7), edition.TypeCustom)
		response := httptest.NewRecorder()
		e.g.ServeHTTP(response, request.WithContext(ctx))
		if response.Code != status {
			t.Fatalf("%s 应返回 %d，实际 %d", method, status, response.Code)
		}
		for _, secret := range []string{key, "sim-token", "sim-secret", "rotated-secret", "old-token"} {
			if strings.Contains(response.Body.String(), secret) {
				t.Errorf("%s 响应包含凭据", method)
			}
		}
		var result struct {
			Account wecomAccountVO `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Account
	}
	account := save("POST", "", 200)
	if account.ID == 0 || account.ChannelAccountID == 0 || account.ID == account.ChannelAccountID || account.IdentifyCode == "" || account.AIAgentEnabled {
		t.Fatal("建号未返回独立的渠道账号、识别码或默认关闭的 AI")
	}
	var linked model.ChannelAccount
	if err := e.db.First(&linked, account.ChannelAccountID).Error; err != nil || linked.Type != "dm" || linked.TenantID != 7 {
		t.Errorf("企微应用账号应关联本租户私聊账号，类型 %s，错误 %v", linked.Type, err)
	}
	base := fmt.Sprintf("/api/webhook/wecom/%d?identify_code=%s", account.ID, url.QueryEscape(account.IdentifyCode))
	signed := func(plain, corp string) (string, string) {
		ciphertext, err := wecombot.Encrypt(key, corp, []byte(plain))
		if err != nil {
			t.Fatal(err)
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		parts := []string{"sim-token", ts, "7", ciphertext}
		sort.Strings(parts)
		return fmt.Sprintf("%s&timestamp=%s&nonce=7&msg_signature=%x", base, ts, sha1.Sum([]byte(strings.Join(parts, "")))), ciphertext
	}
	challenge, echo := signed("ready%42", "ww-test")
	response := httptest.NewRecorder()
	e.g.ServeHTTP(response, httptest.NewRequest("GET", challenge+"&echostr="+url.QueryEscape(echo), nil))
	if response.Code != 200 || response.Body.String() != "ready%42" {
		t.Errorf("回调握手失败，状态 %d", response.Code)
	}
	sentAt := time.Now().Add(-time.Minute).Unix()
	message := fmt.Sprintf(`<xml><ToUserName>ww-test</ToUserName><FromUserName>member42</FromUserName><AgentID>1000012</AgentID><CreateTime>%d</CreateTime><MsgId>987654321012345678</MsgId><MsgType>text</MsgType><Content>考勤时间</Content></xml>`, sentAt)
	post := func(plain, corp string, signature bool, status int) {
		t.Helper()
		path, encrypted := signed(plain, corp)
		if !signature {
			path = base
		}
		body := []byte("<xml><Encrypt><![CDATA[" + encrypted + "]]></Encrypt></xml>")
		got := e.post(t, path, body, nil)
		if got.Code != status || status == 200 && got.Body.String() != "success" {
			t.Errorf("企微通知期望 %d，实际 %d %s", status, got.Code, got.Body.String())
		}
	}
	post(message, "ww-test", false, 401)
	post(message, "other", true, 401)
	post(strings.Replace(message, "1000012", "42", 1), "ww-test", true, 401)
	assertWebhookStoresEmpty(t, e.db)
	post(message, "ww-test", true, 200)
	post(message, "ww-test", true, 200)
	hub := e.waitHub(t, "wecom", "考勤时间")
	if hub.SenderID != "member42" || hub.AccountID != fmt.Sprint(account.ID) || hub.TenantID != 7 || hub.MsgID != "987654321012345678" || hub.SentAt.Unix() != sentAt || hub.Extra["wecom_member_id"] != "member42" || hub.Extra["account_namespace"] != service.AccountNamespacePlatform || hub.IsGroup {
		t.Error("企微应用的成员、账号、租户、消息 ID 或平台时间丢失")
	}
	var events []model.WebhookEvent
	if err := e.db.Find(&events).Error; err != nil || len(events) != 1 || events[0].TenantID != 7 || strings.Contains(events[0].RawData, "考勤时间") {
		t.Fatalf("重复加密通知应只保留一条密文事件，实际 %d，错误 %v", len(events), err)
	}
	waitWebhookEventProcessed(t, e.db, events[0].EventID)
	if e.countHub(t, "wecom", "考勤时间") != 1 {
		t.Fatal("重复入箱")
	}
	if err := e.db.Model(&model.AdapterAccount{}).Where("id = ?", account.ID).Update("access_token", "old-token").Error; err != nil {
		t.Fatal(err)
	}
	input.CorpSecret, input.CallbackToken, input.EncodingAESKey = "", "", ""
	input.AgentSecret, input.WebhookEnabled = "rotated-secret", false
	updated := save("PUT", fmt.Sprintf("/%d", account.ID), 200)
	var stored model.AdapterAccount
	if err := e.db.First(&stored, account.ID).Error; err != nil || stored.AccessToken != "" || stored.AgentSecret != input.AgentSecret || stored.CallbackToken != "sim-token" || stored.EncodingAESKey != key || updated.IdentifyCode != account.IdentifyCode {
		t.Fatal("轮换应用凭据后应清除旧令牌并保留回调身份")
	}
	post(message, "ww-test", true, 401)
}
