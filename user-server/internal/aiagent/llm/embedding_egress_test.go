package llm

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
	if err := ValidateEmbeddingBaseURL("https://8.8.8.8/v1"); err != nil {
		t.Errorf("公网 https 字面量应放行: %v", err)
	}
}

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

func TestGuardedEmbeddingClient_NoRedirectFollow(t *testing.T) {
	if guardedEmbeddingHTTPClient.CheckRedirect == nil {
		t.Fatal("必须设置 CheckRedirect")
	}
	req, _ := http.NewRequest("GET", "https://8.8.8.8/", nil)
	if err := guardedEmbeddingHTTPClient.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("应返回 ErrUseLastResponse，实际 %v", err)
	}
}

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
	local := &EmbeddingConfig{BaseURL: "http://127.0.0.1:8208/v1", AllowPrivateBaseURL: true}
	if embeddingEgressGuardRequired(local) {
		t.Fatal("显式 AllowPrivateBaseURL 的本地 embedding 目标不应被租户防线拦截")
	}
	if err := ValidateEmbeddingBaseURL(local.BaseURL); err == nil {
		t.Fatal("同一地址在租户配置下必须被拒绝（证明放行位确实起作用）")
	}
}

func TestTestModelPath_ErrorBodyTruncated_NoFullUpstreamEcho(t *testing.T) {
	const secret = "INTERNAL-PAGE-SECRET-"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(secret + strings.Repeat("x", 40<<10)))
	}))
	defer srv.Close()

	cfg := &LLMConfig{
		APIKey:              "sk-" + "test",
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
	expected := ModelFailureEvidence{Category: "http_status_error", Source: "upstream_http", Stage: "http_response", HTTPStatus: http.StatusInternalServerError}
	var classified *modelDispatchError
	cause := errors.Unwrap(err)
	if err.Error() != "llm dispatch failed: http_status_error" || DispatchFailureEvidence(err) != expected || ModelDispatchFailure(err) != "call_failed" || !errors.As(err, &classified) || cause == nil || !errors.Is(err, cause) || DispatchFailureEvidence(cause) != expected {
		t.Fatalf("HTTP 失败必须保留状态来源阶段与原因链，实际 %v %+v", err, DispatchFailureEvidence(err))
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), strings.Repeat("x", 16)) {
		t.Fatalf("上游 body 任何片段均不得回显: %v", err)
	}
}
