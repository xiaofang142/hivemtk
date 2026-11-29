package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/config"
)

// F-S007-06 回归：base 带 path 前缀/尾斜杠时，客户端必须按**实际发出的
// RequestURI** 签名（平台端验签读的就是 URL.RequestURI()）。修复前签的是
// 调用方传入的相对 path，前缀部署下整条商户通道 401。
func TestClientSignsActualRequestURI(t *testing.T) {
	const secret = "test-merchant-secret-0123456789abcdef"

	var gotURI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		payload := r.Method + "\n" + r.RequestURI + "\n" + r.Header.Get("X-Timestamp") + "\n" + string(body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(payload))
		want := hex.EncodeToString(mac.Sum(nil))
		gotURI = r.RequestURI
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Signature") != want {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"signature mismatch"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer srv.Close()

	withPlatformConfig(t, &config.PlatformConfig{APIURL: srv.URL + "/prefix/"})
	c := NewPlatformClient("merchant-1")
	c.SetMerchantSecret(secret)

	if err := c.Do(http.MethodPost, "/api/merchant/heartbeat", map[string]any{"x": 1}, nil); err != nil {
		t.Fatalf("signed call failed: %v", err)
	}
	if gotURI != "/prefix/api/merchant/heartbeat" {
		t.Fatalf("server saw RequestURI %q, want /prefix/api/merchant/heartbeat", gotURI)
	}
}
