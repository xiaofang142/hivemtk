package wecomcs

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/model"
)

func TestClientTokenCacheAndSyncCursor(t *testing.T) {
	var tokenCalls int32
	var gotCursor atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			atomic.AddInt32(&tokenCalls, 1)
			fmt.Fprint(w, `{"errcode":0,"access_token":"tok-1","expires_in":7200}`)
		case "/cgi-bin/kf/account/list":
			fmt.Fprint(w, `{"errcode":0,"account_list":[{"open_kfid":"kf1","name":"售后"}]}`)
		case "/cgi-bin/kf/sync_msg":
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			gotCursor.Store(string(body))
			fmt.Fprint(w, `{"errcode":0,"next_cursor":"c2","has_more":0,"msg_list":[{"msgid":"m1","open_kfid":"kf1","external_userid":"u1","send_time":1700000000,"origin":3,"msgtype":"text","text":{"content":"你好"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(core.WithBaseURL(srv.URL))
	for i := 0; i < 2; i++ {
		if _, err := c.GetToken(context.Background(), "corp", "secret"); err != nil {
			t.Fatalf("GetToken: %v", err)
		}
	}
	if tokenCalls != 1 {
		t.Fatalf("token 未缓存，调用 %d 次", tokenCalls)
	}
	accounts, err := c.ListAccounts(context.Background(), "tok-1")
	if err != nil || len(accounts) != 1 || accounts[0].OpenKfID != "kf1" {
		t.Fatalf("ListAccounts = %+v, %v", accounts, err)
	}
	resp, err := c.SyncMsg(context.Background(), "tok-1", SyncMsgReq{Cursor: "c1", Token: "cb", OpenKfID: "kf1"})
	if err != nil {
		t.Fatalf("SyncMsg: %v", err)
	}
	if resp.NextCursor != "c2" || len(resp.MsgList) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	if !strings.Contains(gotCursor.Load().(string), `"cursor":"c1"`) {
		t.Fatalf("游标未透传: %s", gotCursor.Load())
	}
	in := resp.MsgList[0].ToInbound("7")
	if in == nil || in.Content != "你好" || in.SenderID != "u1" || in.MessageID != "m1" {
		t.Fatalf("ToInbound = %+v", in)
	}
	if resp.MsgList[0].EventID() != "wecomcs_m1" {
		t.Fatalf("EventID = %q", resp.MsgList[0].EventID())
	}
}

func TestSyncMsgWindowError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"errcode":95021,"errmsg":"session expired"}`)
	}))
	defer srv.Close()
	c := NewClient(core.WithBaseURL(srv.URL))
	_, err := c.SendMsg(context.Background(), "tok", &SendMsgReq{Touser: "u", MsgType: "text"})
	var ce *Error
	if !asError(err, &ce) || !ce.IsWindowExpired() {
		t.Fatalf("期望窗口过期错误, got %v", err)
	}
}

func TestWeComCSRejectsUnconfirmedResponses(t *testing.T) {
	for _, response := range []struct {
		name   string
		status int
		body   string
	}{
		{"bad gateway", 502, `{"errcode":0,"access_token":"sim","next_cursor":"skip","service_state":0,"msgid":"bad"}`},
		{"missing status", 200, `{"access_token":"sim","next_cursor":"skip","service_state":0,"msgid":"bad"}`},
		{"empty result", 200, `{"errcode":0}`},
	} {
		t.Run(response.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(response.status)
				fmt.Fprint(w, response.body)
			}))
			defer server.Close()
			client := NewClient(core.WithBaseURL(server.URL))
			ctx := context.Background()
			if _, err := client.GetToken(ctx, "corp", "sim"); err == nil {
				t.Error("凭证未获确认")
			}
			if _, err := client.ListAccounts(ctx, "sim"); err == nil {
				t.Error("客服账号列表未获确认")
			}
			if _, err := client.SyncMsg(ctx, "sim", SyncMsgReq{OpenKfID: "kf"}); err == nil {
				t.Error("无效响应不能推进游标")
			}
			if _, err := client.ServiceState(ctx, "sim", "kf", "customer"); err == nil {
				t.Error("会话状态未获确认")
			}
			if _, err := client.SendMsg(ctx, "sim", &SendMsgReq{Touser: "customer"}); err == nil {
				t.Error("无效回执不能视为发送成功")
			}
		})
	}
}

func TestToInboundSkipsNonCustomerAndMapsTypes(t *testing.T) {
	if (&SyncMsg{Origin: 5, ExternalUserID: "u"}).ToInbound("a") != nil {
		t.Fatal("origin=5（客服自己）不应入站")
	}
	cases := map[string]string{
		"image": model.MsgTypeImage, "voice": model.MsgTypeAudio,
		"video": model.MsgTypeVideo, "file": model.MsgTypeFile,
		"link": model.MsgTypeLink, "miniprogram": model.MsgTypeCard,
	}
	for platform, want := range cases {
		m := &SyncMsg{Origin: 3, ExternalUserID: "u", MsgType: platform}
		if got := m.ToInbound("a"); got == nil || got.MsgType != want {
			t.Errorf("%s → %v, want %s", platform, got, want)
		}
	}
}

func TestVerifySignature(t *testing.T) {
	token, nonce, encrypt := "tok", "42", "cipher"
	now := time.Now()
	ts := strconv.FormatInt(now.Unix(), 10)
	parts := []string{token, ts, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	sig := hex.EncodeToString(sum[:])
	if !VerifySignatureAt(token, sig, ts, nonce, encrypt, now) {
		t.Fatal("正确签名应通过")
	}
	if VerifySignatureAt(token, sig, ts, nonce, "other", now) {
		t.Fatal("被篡改的 encrypt 必须拒绝")
	}
	// 审计 S054-04：签名参与时间戳但不比对当前时间 ⇒ 旧回调可永久重放。
	old := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	oldParts := []string{token, old, nonce, encrypt}
	sort.Strings(oldParts)
	oldSum := sha1.Sum([]byte(strings.Join(oldParts, "")))
	if VerifySignatureAt(token, hex.EncodeToString(oldSum[:]), old, nonce, encrypt, now) {
		t.Fatal("1 小时前的合法签名必须按重放拒绝")
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}
