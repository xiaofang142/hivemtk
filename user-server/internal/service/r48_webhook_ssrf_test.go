package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/urlguard"
)

// strictWebhookGuard 把写口与投递口两道校验切回生产严格档，并在用例结束时恢复
// TestMain 注入的测试档（service 包大量用例依赖 httptest 127.0.0.1）。
func strictWebhookGuard(t *testing.T) {
	t.Helper()
	origV, origC := validateWebhookTargetURL, webhookOutClient
	validateWebhookTargetURL = urlguard.ValidateEgressHTTPURL
	webhookOutClient = newWebhookOutClient()
	t.Cleanup(func() { validateWebhookTargetURL, webhookOutClient = origV, origC })
}

// TestWebhookSubCreateRejectsPrivateURL 写口负例：私网/环回/元数据地址、userinfo、
// fragment 伪装的 URL 必须在访问仓储前被拒绝（无 DB 依赖）。
func TestWebhookSubCreateRejectsPrivateURL(t *testing.T) {
	strictWebhookGuard(t)
	cases := []string{
		"http://127.0.0.1:9/",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/",
		"https://user@evil.example/",
		"http://public.example#@127.0.0.1",
	}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			sub, err := NewWebhookSubService().Create(context.Background(), raw, "all")
			if err == nil {
				t.Fatalf("私网/伪装 URL 必须被拒: %q", raw)
			}
			if sub != nil {
				t.Fatalf("被拒时不得返回订阅: %q -> %+v", raw, sub)
			}
		})
	}
}

// TestWebhookDeliveryRejectsPrivateTarget 投递口负例：存量坏行（私网订阅）即使越过写口，
// 也必须在发起请求前被拦下，目标服务计数保持 0。
func TestWebhookDeliveryRejectsPrivateTarget(t *testing.T) {
	strictWebhookGuard(t)
	// 刻意换成不带拨号复校的普通客户端：本用例只锁定 deliverWebhookOnce 的运行期 URL
	// 校验这道闸；传输层防线由 TestWebhookOutProductionClientStrict 单独锁定。
	// 一旦移掉运行期校验，请求就会真的打到 httptest，hits 变 1，用例立刻红。
	webhookOutClient = &http.Client{Timeout: 5 * time.Second}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sub := model.WebhookSubscription{TenantID: 1, URL: srv.URL, Events: "all", Secret: "whsec-test"}
	status, _, _, err := deliverWebhookOnce(sub, "evt", []byte("{}"))
	if status != "dead_letter" {
		t.Fatalf("私网目标应直接死信，实际 status=%s", status)
	}
	if err == nil {
		t.Fatal("私网目标必须返回错误")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("私网目标不得被实际投递，计数=%d", got)
	}
}

// TestWebhookOutProductionClientStrict 锁定生产客户端形态：禁止自动跟随重定向、
// 禁止隐式代理跳板；公共校验函数对环回地址必须报错。
func TestWebhookOutProductionClientStrict(t *testing.T) {
	client := newWebhookOutClient()
	if client.CheckRedirect == nil {
		t.Fatal("生产客户端必须显式禁用重定向")
	}
	if err := client.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Fatalf("CheckRedirect 必须返回 http.ErrUseLastResponse，实际 %v", err)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport 类型不符: %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("GuardedTransport 不得设置 Proxy（避免拨号期复校被代理绕过）")
	}
	if err := urlguard.ValidateEgressHTTPURL("http://127.0.0.1"); err == nil {
		t.Fatal("公共校验必须拒绝 127.0.0.1")
	}
}
