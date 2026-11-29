package llm

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// F-S090-02 回归：provider base_url 出站策略。
//
// 租户 admin 可写 provider.base_url，随后服务端会主动向该地址发起请求并把
// 响应/错误文本回给调用方（认证后 SSRF）。本用例钉住配置期拒绝清单与拨号期
// 复校；不依赖外网 DNS：被拒用例全是 IP 字面量或非法 scheme。
func TestValidateProviderBaseURL_BlocksSSRFDestinations(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8217/v1",
		"https://127.0.0.1/v1",
		"http://localhost:11434/v1",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5/v1",
		"https://192.168.1.10/v1",
		"https://172.16.0.9/v1",
		"https://100.64.0.1/v1",
		"https://[::1]/v1",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/_INFO",
		"https://user:pass@api.example.com/v1",
		"http://api.example.com/v1", // 明文 http：暴露 API Key
		"",
	}
	for _, raw := range blocked {
		if err := ValidateProviderBaseURL(raw); err == nil {
			t.Errorf("base_url %q 应被拒绝", raw)
		}
	}
	if err := ValidateProviderBaseURL("https://8.8.8.8/v1"); err != nil {
		t.Errorf("公网 https 字面量应放行: %v", err)
	}
	// 域名解析失败时不硬拒（拨号期 GuardedTransport 仍生效）。
	if err := ValidateProviderBaseURL("https://provider.invalid/v1"); err != nil {
		t.Errorf("解析失败的域名不应在配置期硬拒（拨号期复校）: %v", err)
	}
}

// F-S090-02 运行期第二层：GuardedTransport 必须在拨号期拒绝环回目标，
// 即使配置期被绕过（存量库行/参数中心覆盖）也打不到内网。
func TestGuardedLLMClient_RejectsLoopbackDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()

	client := guardedLLMHTTPClient()
	req, err := http.NewRequest("POST", srv.URL+"/chat/completions", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("环回目标必须被拨号期校验拒绝")
	}
}

// F-S090-02：3xx 不跟随（避免跳转目标绕过校验、Authorization 被带过去）。
func TestGuardedLLMClient_NoRedirectFollow(t *testing.T) {
	client := guardedLLMHTTPClient()
	req, _ := http.NewRequest("GET", "https://8.8.8.8/", nil)
	if client.CheckRedirect == nil {
		t.Fatal("必须设置 CheckRedirect")
	}
	if err := client.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("应返回 ErrUseLastResponse，实际 %v", err)
	}
}

// F-S090-02：响应体封顶，超限报错而不是把无界 body 读进内存。
func TestReadBoundedLLMBody_RejectsOversize(t *testing.T) {
	big := strings.NewReader(strings.Repeat("x", int(maxLLMResponseBytes)+1))
	if _, err := readBoundedLLMBody(big); err == nil {
		t.Fatal("超限响应体应报错")
	}
	ok := strings.NewReader(`{"ok":true}`)
	if b, err := readBoundedLLMBody(ok); err != nil || string(b) != `{"ok":true}` {
		t.Fatalf("正常响应体应原样返回: %q, %v", b, err)
	}
}

// F-S069-04：anthropic Messages 协议未适配，配置期拒绝；azure 放行（鉴权头已补齐）。
func TestValidateProviderAPIType(t *testing.T) {
	for _, ok := range []string{"", "openai", "azure", "OPENAI"} {
		if err := ValidateProviderAPIType(ok); err != nil {
			t.Errorf("api_type %q 应放行: %v", ok, err)
		}
	}
	for _, bad := range []string{"anthropic", "gemini", "custom"} {
		if err := ValidateProviderAPIType(bad); err == nil {
			t.Errorf("api_type %q 应被拒绝", bad)
		}
	}
}

// F-S090-01：租户可见性矩阵——平台 provider 对所有租户可见，
// 租户私有 provider 只对归属租户可见。
func TestProviderVisibleToTenant(t *testing.T) {
	// 单租户模式下不做过滤（既有语义）。
	if !ProviderVisibleToTenant(99, 7) {
		t.Error("单租户模式应全放行")
	}
}
