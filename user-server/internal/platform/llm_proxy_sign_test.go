// llm_proxy_sign_test.go `/llm-api/v1` 请求签名的跨端口径锁（SaaS 审计 A19）。
//
// # 为什么这组用例要用"硬编码向量"而不只是自己算一遍
//
// 签名口径是**跨仓契约**：平台端 `internal/middleware/merchant_llm_auth.go` 算一遍，
// 租户端 `internal/platform/llm_proxy_client.go` 算一遍。如果两侧都"按自己的公式算、
// 再拿自己的公式验"，任何一次口径改动都会同改同绿 —— 那种用例证明的是自洽，不是一致。
//
// 所以这里钉一个**固定的期望十六进制**（下面的 vectorSig）：它是一次性手算出来的常量。
// 任何一端的公式漂移（少签 query、把 body 直接拼进去、换掉域前缀）都会让它红，
// 而红线会同时出现在两侧的仓里。
//
// 平台端 counterpart：platform-server/internal/middleware/merchant_llm_auth_test.go
// 的 TestLLMProxySignatureContractVector（同一组输入、同一个期望值）。
package platform

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/config"
)

// 契约向量（两侧逐字一致；改这里必须同时改平台端同名字面量）
const (
	vectorSecret = "merchant-secret-vector"
	vectorMethod = "POST"
	vectorURI    = "/llm-api/v1/chat/completions?provider=openai&tenant_code=t1"
	vectorTS     = "1700000000"
	vectorNonce  = "0123456789abcdef0123456789abcdef"
	vectorSig    = "3ff32cbdab7edb30d1535c5f451c9191e5d55eee1e28976f312850437c50a676"
	// v2（T-P0-0021）固定向量：一次性手算的常量，任一端公式漂移都会红。
	vectorV2Key        = "MK-VECTOR-A"
	vectorV2Sig        = "b11dfeeb491fb225f42ce4af22063f1296044e8fa482b1d0a1a0445a971b652d"
	vectorV2ContextSig = "067223dd96f087a4bbf7878daf03cd5e5d4366e9daefa83e4cbf2783bec8a3b3"
)

var vectorBody = []byte(`{"model":"gpt-x","messages":[{"role":"user","content":"hi"}]}`)

// TestLLMProxySignatureMatchesPlatformContract 钉住跨端签名公式。
func TestLLMProxySignatureMatchesPlatformContract(t *testing.T) {
	got := LLMProxySignature(vectorSecret, vectorMethod, vectorURI, vectorTS, vectorNonce, vectorBody)
	if got != vectorSig {
		t.Fatalf("签名口径与平台端契约不一致：\n  期望 %s\n  实际 %s\n"+
			"常见漂移：签了 path 没签 query、把 body 原文拼进载荷而不是 sha256、域前缀不是 llm-proxy-v1",
			vectorSig, got)
	}
}

// TestLLMProxySignatureKeyV2MatchesPlatformContract 钉住 v2（商户身份绑定）公式。
// 平台端 counterpart：middleware/merchant_llm_auth_v2_test.go 的同一组字面量。
func TestLLMProxySignatureKeyV2MatchesPlatformContract(t *testing.T) {
	got := LLMProxySignatureKeyV2(vectorSecret, vectorV2Key, vectorMethod, vectorURI, vectorTS, vectorNonce, vectorBody)
	if got != vectorV2Sig {
		t.Fatalf("v2 签名口径与平台端契约不一致：\n  期望 %s\n  实际 %s\n"+
			"常见漂移：merchantKey 没进载荷、字段顺序/域前缀不是 llm-proxy-v2", vectorV2Sig, got)
	}

	headers := map[string]string{
		"X-Llm-Contract-Version": "llm-context-v2",
		"X-Llm-Session-Key":      strings.Repeat("a", 64),
	}
	gotCtx := LLMProxySignatureContextKeyV2(vectorSecret, vectorV2Key, vectorMethod, vectorURI, vectorTS,
		vectorNonce, vectorBody, headers)
	if gotCtx != vectorV2ContextSig {
		t.Fatalf("v2×context-v2 签名口径与平台端契约不一致：\n  期望 %s\n  实际 %s", vectorV2ContextSig, gotCtx)
	}
}

// TestSignLLMProxyRequestAddsVerifiableHeaders 证明真正发出去的请求带上了可验的签名头。
func TestSignLLMProxyRequestAddsVerifiableHeaders(t *testing.T) {
	t.Setenv("MERCHANT_API_SECRET", "env-fallback-secret")
	// 空的状态目录 ⇒ 文件那一档不存在，这条腿测的是 env 档
	t.Setenv("MERCHANT_STATE_DIR", t.TempDir())

	body := []byte(`{"model":"gpt-x"}`)
	req := httptest.NewRequest(http.MethodPost, "/llm-api/v1/chat/completions?provider=openai", nil)
	if err := signLLMProxyRequest(req, "mk-sign-test", body); err != nil {
		t.Fatalf("签名失败: %v", err)
	}

	ts, nonce, sig := req.Header.Get("X-Timestamp"), req.Header.Get("X-Nonce"), req.Header.Get("X-Signature")
	if ts == "" || nonce == "" || sig == "" {
		t.Fatalf("签名头缺失：ts=%q nonce=%q sig=%q", ts, nonce, sig)
	}
	if got := req.Header.Get("X-Sign-Version"); got != "2" {
		t.Fatalf("签名请求必须声明 X-Sign-Version: 2（实际 %q）", got)
	}
	if len(nonce) != 32 {
		t.Errorf("nonce 应是 16 字节 hex（32 字符），实际 %q", nonce)
	}
	// 用**平台侧 v2 口径**重算一遍并比对（请求 URI 必须含 query —— 这正是 tenant_code 不被换掉的前提；
	// merchantKey 必须进入签名材料 —— 这正是改 key 不重签失效的前提）
	want := LLMProxySignatureKeyV2("env-fallback-secret", "mk-sign-test", http.MethodPost,
		req.URL.RequestURI(), ts, nonce, body)
	if sig != want {
		t.Fatalf("签名与请求实际发出的 URI/商户身份不一致：\n  期望 %s\n  实际 %s", want, sig)
	}
}

// TestSignLLMProxyRequestBindsMerchantKey 钉住 T-P0-0021：v2 签名把
// X-Merchant-Key 绑进签名材料。两个商户共用同一把 secret 时，改 key 不重签
// 必须算出不同签名（平台按新 key 重算必然不匹配）。
func TestSignLLMProxyRequestBindsMerchantKey(t *testing.T) {
	t.Setenv("MERCHANT_API_SECRET", "shared-global-secret")
	t.Setenv("MERCHANT_STATE_DIR", t.TempDir())

	body := []byte(`{"model":"gpt-x"}`)
	req := httptest.NewRequest(http.MethodPost, "/llm-api/v1/chat/completions?provider=openai", nil)
	if err := signLLMProxyRequest(req, "mk-owner", body); err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	ts, nonce, sig := req.Header.Get("X-Timestamp"), req.Header.Get("X-Nonce"), req.Header.Get("X-Signature")
	uri := req.URL.RequestURI()

	// 同一 secret、同一请求、仅把 key 换成另一个共用 secret 的商户：
	impostor := LLMProxySignatureKeyV2("shared-global-secret", "mk-impostor", http.MethodPost, uri, ts, nonce, body)
	if sig == impostor {
		t.Fatal("v2 签名未绑定商户 key：共用 secret 时改 key 仍可复用签名（跨商户冒名）")
	}
	// 正对照：key 不变时公式确实一致（否则上面的不等式可能只是"恒不相等"）。
	owner := LLMProxySignatureKeyV2("shared-global-secret", "mk-owner", http.MethodPost, uri, ts, nonce, body)
	if sig != owner {
		t.Fatal("v2 契约向量自检失败：key 未变却与平台口径不一致")
	}
}

// TestSignLLMProxyRequestUsesPerMerchantSecretFirst 证明解析链的第一档（平台开户时下发、
// 注册时落盘的 per-merchant 文件密钥）优先于 env 回退 —— 否则平台换发密钥后本机仍用
// 旧的全局值签名，症状是"注册成功了但 LLM 代理恒 401"。
func TestSignLLMProxyRequestUsesPerMerchantSecretFirst(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MERCHANT_API_SECRET", "global-fallback")
	t.Setenv("MERCHANT_STATE_DIR", dir)
	if err := saveMerchantSecret("per-merchant-value"); err != nil {
		t.Fatalf("写 per-merchant secret 文件失败: %v", err)
	}

	if got := GetMerchantSecret(); got != "per-merchant-value" {
		t.Fatalf("解析链第一档（文件）应命中 per-merchant secret，实际 %q", got)
	}

	body := []byte(`{}`)
	req := httptest.NewRequest(http.MethodPost, "/llm-api/v1/chat/completions?provider=x", nil)
	if err := signLLMProxyRequest(req, "mk-per-merchant", body); err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	want := LLMProxySignatureKeyV2("per-merchant-value", "mk-per-merchant", http.MethodPost, req.URL.RequestURI(),
		req.Header.Get("X-Timestamp"), req.Header.Get("X-Nonce"), body)
	if got := req.Header.Get("X-Signature"); got != want {
		t.Fatalf("应使用 per-merchant secret 签名，实际签名不是它算出来的")
	}
}

// TestSignLLMProxyRequestWithoutSecretStillSends 无密钥时照发未签名请求（兼容窗口期），不阻断。
//
// 这条**不是**"允许不安全"：平台侧默认要求签名，未签名会被 401；这里只保证
// "没有密钥"不会变成"本地抛错"，否则排查方向会被引到本机代码而不是平台配置上。
func TestSignLLMProxyRequestWithoutSecretStillSends(t *testing.T) {
	t.Setenv("MERCHANT_API_SECRET", "")
	t.Setenv("MERCHANT_STATE_DIR", t.TempDir())
	// config.PlatformCfg 若被别的用例装配过，这里显式清空到"无密钥"态（用完还原）
	prevCfg := config.PlatformCfg
	config.PlatformCfg = nil
	t.Cleanup(func() { config.PlatformCfg = prevCfg })

	if got := GetMerchantSecret(); got != "" {
		t.Fatalf("前置条件不成立：期望无密钥可签，实际解析出 %q", got)
	}
	req := httptest.NewRequest(http.MethodPost, "/llm-api/v1/chat/completions?provider=x", nil)
	if err := signLLMProxyRequest(req, "mk-no-secret", []byte(`{}`)); err != nil {
		t.Fatalf("无密钥时不该让请求失败（会诱导排查本机而不是平台配置）: %v", err)
	}
	if sig := req.Header.Get("X-Signature"); sig != "" {
		t.Fatalf("无密钥却发了签名头 %q —— 那会让平台按错密钥验签并回 401", sig)
	}
	if v := req.Header.Get("X-Sign-Version"); v != "" {
		t.Fatalf("无密钥时不应声明签名版本（实际 %q）", v)
	}
}
