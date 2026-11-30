package ragretrieval

// F-S069-02 残留 / T-P0-0013 回归：租户 per-KB rerank 出站防线。
//
// 覆盖：基址拒绝清单、发起请求前拒绝（httptest 回环零请求）、拨号期兜底、
// 3xx 不跟随、响应体封顶。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateRerankBaseURL_BlocksSSRFDestinations(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8209/v1",
		"http://localhost:8209/v1",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5/v1",
		"https://192.168.1.10/v1",
		"https://100.64.0.1/v1",
		"https://[::1]/v1",
		"http://0.0.0.0:8209/v1",
		"https://user:pass@api.example.com/v1",
		"https://api.example.com/v1#frag",
		"https://127.0.0.1\\@api.example.com/v1",
	}
	for _, raw := range blocked {
		if err := ValidateRerankBaseURL(raw); err == nil {
			t.Errorf("rerank base_url %q 应被拒绝", raw)
		}
	}
	if err := ValidateRerankBaseURL("https://8.8.8.8/v1"); err != nil {
		t.Errorf("公网 https 字面量应放行: %v", err)
	}
}

func TestTenantRerank_RejectsLoopbackBeforeDial(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()

	r := NewLocalRerankerWithConfig(&RerankConfig{
		BaseURL:          srv.URL,
		Model:            "bge-reranker-v2-m3",
		Enabled:          true,
		MaxRetries:       1,
		TenantControlled: true,
	})
	_, err := r.Rerank(context.Background(), "q", []RerankDoc{{ID: "1", Content: "doc"}})
	if err == nil {
		t.Fatal("租户 rerank 指向环回应被拒绝")
	}
	if !errors.Is(err, ErrRerankBaseURLBlocked) {
		t.Fatalf("错误应可识别为 ErrRerankBaseURLBlocked，实际: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("被拒的租户配置不应发起请求，实际 calls=%d", got)
	}
}

func TestGuardedRerankClient_RejectsLoopbackDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newGuardedRerankHTTPClient(30)
	req, _ := http.NewRequest("POST", srv.URL+"/v1/rerank", strings.NewReader("{}"))
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("环回目标必须被拨号期校验拒绝")
	}
}

func TestGuardedRerankClient_NoRedirectFollow(t *testing.T) {
	client := newGuardedRerankHTTPClient(30)
	if client.CheckRedirect == nil {
		t.Fatal("必须设置 CheckRedirect")
	}
	req, _ := http.NewRequest("GET", "https://8.8.8.8/", nil)
	if err := client.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("应返回 ErrUseLastResponse，实际 %v", err)
	}
}

func TestRerankResponseBody_Capped(t *testing.T) {
	const bodySize = 10 << 20
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, bodySize))
	}))
	defer srv.Close()

	// 平台配置（TenantControlled=false）也必须有内存上限。
	r := NewLocalRerankerWithConfig(&RerankConfig{
		BaseURL:    srv.URL,
		Model:      "bge-reranker-v2-m3",
		Enabled:    true,
		MaxRetries: 1,
	})
	_, err := r.Rerank(context.Background(), "q", []RerankDoc{{ID: "1", Content: "doc"}})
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
