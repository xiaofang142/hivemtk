package wecombot

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
)

func testAESKey() string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	return strings.TrimRight(base64.StdEncoding.EncodeToString(raw), "=")
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := testAESKey()
	plain := []byte(`{"msgtype":"text","msgid":"m1","text":{"content":"你好"}}`)
	enc, err := Encrypt(key, "corp1", plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := Decrypt(key, enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("roundtrip = %s", got)
	}
	m, err := ParseMessage(got)
	if err != nil || m.MsgID != "m1" || m.Text == nil || m.Text.Content != "你好" {
		t.Fatalf("ParseMessage = %+v, %v", m, err)
	}
}

func TestVerifySignature(t *testing.T) {
	token, nonce, encrypt := "tok", "9", "cipher"
	now := time.Now()
	ts := strconv.FormatInt(now.Unix(), 10)
	parts := []string{token, ts, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	if !VerifySignatureAt(token, hex.EncodeToString(sum[:]), ts, nonce, encrypt, now) {
		t.Fatal("正确签名应通过")
	}
	if VerifySignatureAt(token, "bad", ts, nonce, encrypt, now) {
		t.Fatal("错误签名必须拒绝")
	}
}

// TestVerifySignature_StaleTimestampRejected 审计 S054-04：签名不覆盖当前时间时，
// 捕获到的合法回调可永久重放；窗口外必须拒绝。
func TestVerifySignature_StaleTimestampRejected(t *testing.T) {
	token, nonce, encrypt := "tok", "9", "cipher"
	now := time.Now()
	sign := func(ts string) string {
		parts := []string{token, ts, nonce, encrypt}
		sort.Strings(parts)
		sum := sha1.Sum([]byte(strings.Join(parts, "")))
		return hex.EncodeToString(sum[:])
	}
	old := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	if VerifySignatureAt(token, sign(old), old, nonce, encrypt, now) {
		t.Fatal("1 小时前的合法签名必须按重放拒绝")
	}
	edge := strconv.FormatInt(now.Add(-signatureWindow-time.Second).Unix(), 10)
	if VerifySignatureAt(token, sign(edge), edge, nonce, encrypt, now) {
		t.Fatal("窗口外一秒必须拒绝")
	}
}

// TestDecryptWithReceiveID_Mismatch 审计 S054-04：明文尾部的 receiveid 必须与
// 账号配置一致，否则同 key 下发给别的 corp/bot 的密文会被当作本账号回调接受。
func TestDecryptWithReceiveID_Mismatch(t *testing.T) {
	key := testAESKey()
	plain := []byte(`{"msgtype":"text","msgid":"m1"}`)
	enc, err := Encrypt(key, "corpA", plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := DecryptWithReceiveID(key, "corpA", enc)
	if err != nil || string(got) != string(plain) {
		t.Fatalf("匹配的 receiveid 应解密成功: %v", err)
	}
	if _, err := DecryptWithReceiveID(key, "corpB", enc); err == nil {
		t.Fatal("receiveid 不匹配必须报错")
	}
	// 未配置 receiveid 的历史账号保持可解密（由调用方告警）。
	if _, err := DecryptWithReceiveID(key, "", enc); err != nil {
		t.Fatalf("空 receiveid 应跳过校验，got %v", err)
	}
}

func TestPushMessageMarkdown(t *testing.T) {
	// 测试接缝：默认闸门只放行 https://qyapi.weixin.qq.com，httptest 是 127.0.0.1。
	prevValidator, prevTransport := pushURLValidator, pushTransportFactory
	pushURLValidator = func(string) error { return nil }
	pushTransportFactory = func() http.RoundTripper { return http.DefaultTransport }
	t.Cleanup(func() { pushURLValidator, pushTransportFactory = prevValidator, prevTransport })

	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = decode(r, &body)
		got = body
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()
	c := NewClient(core.WithBaseURL(srv.URL))
	if err := c.PushMessage(context.Background(), srv.URL+"/push", "markdown", "**hi**"); err != nil {
		t.Fatalf("PushMessage: %v", err)
	}
	if got["msgtype"] != "markdown" {
		t.Fatalf("payload = %v", got)
	}
	if _, ok := got["markdown"]; !ok {
		t.Fatalf("缺 markdown 载荷: %v", got)
	}
}

// TestPushMessage_RejectsNonPublicURL 审计 S054-02：webhook_url 是租户可控字段，
// 推送前的闸门必须拒绝非 https、非官方域名与内网地址，而不是只检查非空。
func TestPushMessage_RejectsNonPublicURL(t *testing.T) {
	c := NewClient()
	cases := []string{
		"http://127.0.0.1:8080/push",
		"https://127.0.0.1/push",
		"https://169.254.169.254/latest/meta-data/",
		"https://internal.example.com/push",
		"ftp://qyapi.weixin.qq.com/push",
	}
	for _, raw := range cases {
		if err := c.PushMessage(context.Background(), raw, "text", "x"); err == nil {
			t.Errorf("PushMessage(%q) 应被 SSRF 闸门拒绝", raw)
		}
	}
}

// TestPushMessage_RejectsRedirect 推送过程中的重定向等于绕过配置期校验，
// 必须直接失败而不是跟随。
func TestPushMessage_RejectsRedirect(t *testing.T) {
	prevValidator, prevTransport := pushURLValidator, pushTransportFactory
	pushURLValidator = func(string) error { return nil }
	pushTransportFactory = func() http.RoundTripper { return http.DefaultTransport }
	t.Cleanup(func() { pushURLValidator, pushTransportFactory = prevValidator, prevTransport })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()
	if err := NewClient().PushMessage(context.Background(), srv.URL+"/push", "text", "x"); err == nil {
		t.Fatal("重定向必须按失败处理（不得跟随）")
	}
}

func decode(r *http.Request, v any) error {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
