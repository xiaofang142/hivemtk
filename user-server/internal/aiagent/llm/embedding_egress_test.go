package llm

// F-S069-02 残留 / T-P0-0013 回归：Embedding 租户出站防线。
//
// 覆盖：
//   - 配置期/运行期基址拒绝清单（环回/私网/链路本地/元数据/CGNAT/未指定/
//     userinfo/fragment/反斜杠）；
//   - 租户配置在发起任何请求前就被拒绝（httptest 回环端点零请求）；
//   - 拨号期 GuardedTransport 兜底（配置期被绕过/存量库行）；
//   - 3xx 不跟随；
//   - 响应体封顶 + 错误文本截断（TestModel 走同一条 callProvider）。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateEmbeddingBaseURL_BlocksSSRFDestinations(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8208/v1",
		"http://localhost:8208/v1",
		"https://169.254.169.254/latest/meta-data",
		"http://10.0.0.5:8208/v1",
		"https://192.168.1.10/v1",
		"https://172.16.0.9/v1",
		"https://100.64.0.1/v1",
		"https://[::1]/v1",
		"http://0.0.0.0:8208/v1",
		"https://user:pass@api.example.com/v1",
		"https://api.example.com/v1#frag",
		"https://127.0.0.1\\@api.example.com/v1",
		"file:///etc/passwd",
		"",
	}
	for _, raw := range blocked {
		if err := ValidateEmbeddingBaseURL(raw); err == nil {
			t.Errorf("embedding base_url %q 应被拒绝", raw)
		}
	}
	// 公网字面量放行（域名会做解析期校验，这里不依赖外网 DNS）。
	if err := ValidateEmbeddingBaseURL("https://8.8.8.8/v1"); err != nil {
		t.Errorf("公网 https 字面量应放行: %v", err)
	}
}

// 租户配置必须在发起任何请求前被拒绝：httptest 回环端点一次都不应被打到。
func TestTenantEmbedding_RejectsLoopbackBeforeDial(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()

	cfg := &EmbeddingConfig{
		BaseURL:          srv.URL,
		Model:            "bge-m3",
		Dimension:        1024,
		RequestTimeout:   5,
		MaxRetries:       1,
		TenantControlled: true,
	}
	_, err := NewEmbeddingService().Embed(context.Background(), cfg, []string{"hello"})
	if err == nil {
		t.Fatal("租户 embedding 指向环回应被拒绝")
	}
	if !errors.Is(err, ErrEmbeddingBaseURLBlocked) {
		t.Fatalf("错误应可识别为 ErrEmbeddingBaseURLBlocked，实际: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("被拒的租户配置不应发起请求，实际 calls=%d", got)
	}
}

// 运行期第二层：即使配置期校验被绕过（存量库行/直接构造 cfg），拨号期
// GuardedTransport 也必须拒绝环回目标。
func TestGuardedEmbeddingClient_RejectsLoopbackDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	req, err := http.NewRequest("POST", srv.URL+"/v1/embeddings", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := guardedEmbeddingHTTPClient.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("环回目标必须被拨号期校验拒绝")
	}
}

// 3xx 不跟随：避免跳转目标绕过校验、Authorization 被带过去。
func TestGuardedEmbeddingClient_NoRedirectFollow(t *testing.T) {
	if guardedEmbeddingHTTPClient.CheckRedirect == nil {
		t.Fatal("必须设置 CheckRedirect")
	}
	req, _ := http.NewRequest("GET", "https://8.8.8.8/", nil)
	if err := guardedEmbeddingHTTPClient.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("应返回 ErrUseLastResponse，实际 %v", err)
	}
}

// 10MB 响应体必须被封顶，而不是整个读进内存；错误文本只保留截断片段。
func TestEmbeddingResponseBody_Capped(t *testing.T) {
	const bodySize = 10 << 20
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, bodySize))
	}))
	defer srv.Close()

	cfg := &EmbeddingConfig{
		BaseURL:        srv.URL,
		Model:          "bge-m3",
		Dimension:      1024,
		RequestTimeout: 10,
		MaxRetries:     1,
	}
	_, err := NewEmbeddingService().Embed(context.Background(), cfg, []string{"hello"})
	if err == nil {
		t.Fatal("超限响应体应报错")
	}
	if !strings.Contains(err.Error(), "上限") {
		t.Fatalf("错误应说明响应体超限，实际: %v", err)
	}
	if len(err.Error()) > 1024 {
		t.Fatalf("错误文本不应回显完整响应体，长度=%d", len(err.Error()))
	}
}

// 平台默认（本地 127.0.0.1:8208 / mtk-embedding:8208）必须保留私网放行，
// 不能被租户防线误伤。
func TestPlatformDefaultEmbedding_AllowsPrivateBaseURL(t *testing.T) {
	cfg := NewEmbeddingService().DefaultConfig()
	if cfg == nil || cfg.BaseURL == "" {
		t.Fatal("平台默认 embedding 配置不应为空")
	}
	if !cfg.AllowPrivateBaseURL {
		t.Fatal("平台默认配置必须显式放行私网（本地推理栈）")
	}
	if cfg.TenantControlled {
		t.Fatal("平台默认配置不应标记为租户可控")
	}
	if embeddingEgressGuardRequired(cfg) {
		t.Fatal("平台默认配置不应走租户出站防线")
	}
	// 运营方显式放行位：本地 127.0.0.1:8208 仍是合法目标（不被租户防线拦截）。
	local := &EmbeddingConfig{BaseURL: "http://127.0.0.1:8208/v1", AllowPrivateBaseURL: true}
	if embeddingEgressGuardRequired(local) {
		t.Fatal("显式 AllowPrivateBaseURL 的本地 embedding 目标不应被租户防线拦截")
	}
	if err := ValidateEmbeddingBaseURL(local.BaseURL); err == nil {
		t.Fatal("同一地址在租户配置下必须被拒绝（证明放行位确实起作用）")
	}
}

// TestModel 走 dispatcher.CallProviderForTest -> callProvider，错误文本必须截断，
// 不得把上游（可能是被 SSRF 打到的内网服务）整页响应回给调用方。
func TestTestModelPath_ErrorBodyTruncated_NoFullUpstreamEcho(t *testing.T) {
	const secret = "INTERNAL-PAGE-SECRET-"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(secret + strings.Repeat("x", 40<<10)))
	}))
	defer srv.Close()

	cfg := &LLMConfig{
		APIKey: "sk-" + "test",
		// httptest 回环端点：仅测试放行私网（与 TestModel 对平台 provider 的豁免同路径）。
		AllowPrivateBaseURL: true,
		BaseURL:             srv.URL,
		APIType:             "openai",
		Model:               "test-model",
		MaxRetries:          1,
	}
	_, err := NewLLMService().Generate(context.Background(), cfg, "hi")
	if err == nil {
		t.Fatal("5xx 应返回错误")
	}
	if len(err.Error()) > 1024 {
		t.Fatalf("错误文本不得回显完整上游 body，长度=%d", len(err.Error()))
	}
	if !strings.Contains(err.Error(), "(truncated)") {
		t.Fatalf("错误文本应带截断标记，实际: %v", err)
	}
	if strings.Count(err.Error(), secret) > 1 {
		t.Fatalf("上游 body 只应出现在截断片段中一次: %v", err)
	}
}
