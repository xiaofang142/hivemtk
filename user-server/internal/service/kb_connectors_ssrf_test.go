package service

// kb_connectors_ssrf_test.go — T-P1-0186 / F-S088-02
// CRM 连接器 webhook_url 是租户可写字段：配置期必须拒绝私网/元数据地址，
// 运行期客户端必须禁代理、禁跳转，避免公网 302 把带 Authorization 的请求引到内网。
// 全部用 httptest + IP 字面量，离线可跑，不依赖 DB。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestKBConnectorProbeRejectsPrivateWebhook(t *testing.T) {
	// 环回 httptest：若配置期防线失守，请求才会发出去 ⇒ 用计数证明根本没发。
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := NewKBConnectorService()
	cfg := map[string]any{"webhook_url": srv.URL + "/", "api_key": "secret"}
	res := svc.probe(context.Background(), "crm", cfg)
	if res.OK {
		t.Fatal("环回 webhook_url 不应探测成功")
	}
	if !strings.Contains(res.Message, "非法") && !strings.Contains(res.Message, "公网") {
		t.Fatalf("应报配置期校验错误，实际 message=%q", res.Message)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("配置期应挡住请求，httptest 却收到 %d 次", got)
	}

	// 其余经典绕过形态：全部在配置期被拒（均为字面量或结构性校验，离线可判）。
	cases := []struct {
		name string
		raw  string
	}{
		{"云元数据", "http://169.254.169.254/latest/meta-data"},
		{"私网 A 10/8", "http://10.0.0.1"},
		{"userinfo 凭据", "https://user@evil.example"},
		{"fragment 伪装", "http://public.example#@127.0.0.1"},
		{"反斜杠绕过", `http://a.example\@127.0.0.1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := svc.probe(context.Background(), "crm", map[string]any{"webhook_url": tc.raw})
			if r.OK {
				t.Fatalf("%s 不应探测成功, message=%q", tc.raw, r.Message)
			}
		})
	}
}

func TestKBConnectorProbeDoesNotFollowRedirect(t *testing.T) {
	var bHits atomic.Int32
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		bHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer b.Close()

	var aHits atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aHits.Add(1)
		w.Header().Set("Location", b.URL) // 302 指向内网目标
		w.WriteHeader(http.StatusFound)
	}))
	defer a.Close()

	// 临时放宽配置期缝，单独验证运行期第二层（禁跳转）防线。
	orig := validateKBConnectorURL
	validateKBConnectorURL = func(string) error { return nil }
	t.Cleanup(func() { validateKBConnectorURL = orig })

	svc := NewKBConnectorService()
	// 生产 client 的 GuardedTransport 拨号期会拒绝环回 A；测试换成普通 transport，
	// 但保留生产 CheckRedirect（禁跳转）策略，确保验证的正是生产策略。
	checkRedirect := svc.httpCli.CheckRedirect
	svc.httpCli = &http.Client{Transport: &http.Transport{}, CheckRedirect: checkRedirect}
	defer svc.httpCli.CloseIdleConnections()

	res := svc.probe(context.Background(), "crm", map[string]any{"webhook_url": a.URL})
	if got := bHits.Load(); got != 0 {
		t.Fatalf("302 被跟随，内网目标收到 %d 次请求", got)
	}
	if got := aHits.Load(); got != 1 {
		t.Fatalf("A 应收到且只收到 1 次请求，实际 %d", got)
	}
	if !res.OK {
		t.Fatalf("302 作为末次响应应被接受，实际 res=%+v", res)
	}
}

func TestKBConnectorProductionSeamsAreStrict(t *testing.T) {
	if err := validateKBConnectorURL("http://127.0.0.1"); err == nil {
		t.Fatal("生产 validateKBConnectorURL 必须拒绝环回地址")
	}

	cli := newKBConnectorHTTPClient()
	tr, ok := cli.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("生产 Transport 应为 *http.Transport，实际 %T", cli.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("生产 Transport 不得设置 Proxy")
	}
	if err := cli.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Fatalf("CheckRedirect 应返回 http.ErrUseLastResponse，实际 %v", err)
	}
}
