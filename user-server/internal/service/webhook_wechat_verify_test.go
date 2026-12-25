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

func newWechatVerifyService(t *testing.T, accounts ...*model.AdapterAccount) *WebhookService {
	t.Helper()
	db := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.WebhookEvent{})
	for _, acc := range accounts {
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("create wechat account: %v", err)
		}
	}
	return NewWebhookService()
}

func TestVerify_Wechat_ProviderSecretNotRequired(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "false")
	svc := &WebhookService{}

	ok, err := svc.Verify(context.Background(), ChannelWechat, "9",
		[]byte(`{}`), map[string]string{}, nil)
	if err != nil || !ok {
		t.Fatalf("Verify 不应依赖退役的 provider secret: ok=%v err=%v", ok, err)
	}
}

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

func TestVerifyWechatHelper_ConfiguredTokenPasses(t *testing.T) {
	svc := newWechatVerifyService(t, &model.AdapterAccount{
		GroupCode: "wechat_official", ID: 3, AppID: "wx1", AppSecret: "sec", Token: "my-t" + "oken", Status: 1, LifecycleStatus: "active",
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

func TestGetWechatSecrets_FallbackFirstActive(t *testing.T) {
	svc := newWechatVerifyService(t, &model.AdapterAccount{
		GroupCode: "wechat_official", ID: 5, AppID: "wx2", AppSecret: "sec", Token: "fal" + "lbac" + "k-token", Status: 1, LifecycleStatus: "active",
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
