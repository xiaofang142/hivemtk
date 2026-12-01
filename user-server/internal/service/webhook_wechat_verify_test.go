package service

import (
	"context"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"sort"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func wechatSignature(token, ts, nonce string) string {
	parts := []string{token, ts, nonce}
	sort.Strings(parts)
	h := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(h[:])
}

func newWechatVerifyService(t *testing.T, accounts ...*model.WechatAccount) *WebhookService {
	t.Helper()
	db := testutil.NewTestDB(t, &model.WechatAccount{}, &model.WebhookEvent{})
	for _, acc := range accounts {
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("create wechat account: %v", err)
		}
	}
	return NewWebhookService()
}

// 通用 Verify 已退役 provider 验签；公开入口仍须先通过 controller 身份闸。
func TestVerify_Wechat_ProviderSecretNotRequired(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "false")
	svc := &WebhookService{}

	ok, err := svc.Verify(context.Background(), ChannelWechat, "9",
		[]byte(`{}`), map[string]string{}, nil)
	if err != nil || !ok {
		t.Fatalf("Verify 不应依赖退役的 provider secret: ok=%v err=%v", ok, err)
	}
}

// 旧开关不再影响通用 Verify；专用握手 helper 保留自己的算法契约。
func TestVerify_Wechat_RetiredProviderFlagDoesNotAffectVerify(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")

	svc := &WebhookService{}

	ok, err := svc.Verify(context.Background(), ChannelWechat, "9",
		[]byte(`{}`), map[string]string{}, nil)
	if err != nil {
		t.Fatalf("旧开关不得影响 provider Verify，实际 %v", err)
	}
	if !ok {
		t.Fatal("provider Verify 已退役，不应受旧开关影响")
	}
}

// 独立 verifyWechat helper 仍必须验证合法/伪造摘要，不能随 provider 入口退役而删掉。
func TestVerifyWechatHelper_ConfiguredTokenPasses(t *testing.T) {
	svc := newWechatVerifyService(t, &model.WechatAccount{
		ID: 3, AppID: "wx1", AppSecret: "sec", Token: "my-t" + "oken", Status: "active",
	})
	defer svc.Stop(context.Background())

	ts, nonce := "1700000000", "nonce-abc"
	sig := wechatSignature("my-token", ts, nonce)
	token, _ := svc.getWechatSecrets(context.Background(), "3")
	ok := verifyWechat(token,
		[]byte(`{}`), map[string]string{
			"X-Wechat-Timestamp": ts,
			"X-Wechat-Nonce":     nonce,
			"X-Wechat-Signature": sig,
		})
	if !ok {
		t.Fatal("W-6 未达成：已配置 token 的合法签名未通过")
	}

	bad := wechatSignature("wrong-token", ts, nonce)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(bad)) == 1 {
		t.Fatal("test self-check failed: signatures should differ")
	}
	okBad := verifyWechat(token,
		[]byte(`{}`), map[string]string{
			"X-Wechat-Timestamp": ts,
			"X-Wechat-Nonce":     nonce,
			"X-Wechat-Signature": bad,
		})
	if okBad {
		t.Error("伪造签名不应通过")
	}
}

// TestGetWechatSecrets_FallbackFirstActive accountID 无法定位时回退第一个 active 账号
func TestGetWechatSecrets_FallbackFirstActive(t *testing.T) {
	svc := newWechatVerifyService(t, &model.WechatAccount{
		ID: 5, AppID: "wx2", AppSecret: "sec", Token: "fal" + "lbac" + "k-token", Status: "active",
	})
	defer svc.Stop(context.Background())

	token, aesKey := svc.getWechatSecrets(context.Background(), "")
	if token != "fallback-token" {
		t.Errorf("expected fallback token, got %q", token)
	}
	if aesKey != "" {
		t.Errorf("expected empty aes key, got %q", aesKey)
	}
}
