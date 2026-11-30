// client_sign_v2_test.go 钉住商户面 HMAC 的 v2 身份绑定口径（T-P0-0021 / S151 F-S151-01）。
//
// 平台端 counterpart：platform-server/internal/middleware/merchant_auth_v2_test.go
// 的 TestMerchantSignatureV2ContractVector（同一组字面量、同一个期望值）。
package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// v2 契约向量：期望值是手算常量（不是用本端函数算一遍再比对），两侧公式漂移都会红。
func TestClientSignV2ContractVector(t *testing.T) {
	const (
		secret = "merchant-secret-vector"
		key    = "MK-VECTOR-A"
		method = "POST"
		uri    = "/merchant-api/x?tenant_code=t1"
		ts     = "1700000000"
		body   = `{}`
		want   = "d2a4c1417d1bfebdb886c408ae85d3f05721714476eb1ca8bfb2a7796adccdcd"
	)
	payload := "merchant-api-v2\n" + key + "\n" + method + "\n" + uri + "\n" + ts + "\n" + body
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	got := hex.EncodeToString(mac.Sum(nil))
	// 先自检向量本身（防止上面 want 是随手写的占位值）。
	if got != want {
		t.Fatalf("v2 契约向量不成立：payload=%q\n  期望 %s\n  实际 %s", payload, want, got)
	}
}

// TestClientSignBindsMerchantKey c.sign 必须把 c.merchantKey 放进 v2 载荷：
// 同一 secret、同一请求、仅换 key，签名必须不同。
func TestClientSignBindsMerchantKey(t *testing.T) {
	const secret = "shared-global-secret"
	c := &Client{merchantKey: "MK-OWNER", merchantSecret: secret}
	cOther := &Client{merchantKey: "MK-IMPOSTOR", merchantSecret: secret}

	// 取同一秒内的两次签名，排除时间戳差异造成的假阳性。
	var sigA, sigB, tsA, tsB string
	var errA, errB error
	for i := 0; i < 50; i++ {
		sigA, tsA, errA = c.sign("POST", "/merchant-api/x", []byte(`{}`))
		sigB, tsB, errB = cOther.sign("POST", "/merchant-api/x", []byte(`{}`))
		if errA != nil || errB != nil {
			t.Fatalf("sign: %v / %v", errA, errB)
		}
		if tsA == tsB {
			break
		}
	}
	if tsA != tsB {
		t.Fatal("重试 50 次仍未取到同一秒内的两次签名")
	}
	if sigA == sigB {
		t.Fatal("v2 签名未绑定 merchantKey：共用 secret 时改 key 仍可复用签名")
	}

	// 正对照：按平台 v2 公式复算 owner 的签名必须一致。
	payload := "merchant-api-v2\n" + c.merchantKey + "\nPOST\n/merchant-api/x\n" + tsA + "\n" + `{}`
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	if want := hex.EncodeToString(mac.Sum(nil)); sigA != want {
		t.Fatalf("签名材料与平台 v2 口径不一致：got %q want %q", sigA, want)
	}
}
