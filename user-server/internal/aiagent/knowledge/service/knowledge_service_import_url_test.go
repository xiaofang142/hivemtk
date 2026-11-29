package service

// F-S064-01 回归：`knowledge.add_doc` / URL 导入的出站防线。
//
// 修前形态：`importFromURL` 只校验初始 host，随后用裸 `http.Client{}` 发起请求
// （默认跟最多 10 跳重定向），响应体 `io.ReadAll` 不设上限。于是 LLM 可控的
// source_ref 可以 302 到 169.254.169.254 / 127.0.0.1:<admin>，把云元数据或内网
// 响应落成知识库文档，再经 rag.search 回读到模型。
//
// 判据：
//  1. 内网/非 http(s) 目标在请求前即被拒（urlguard 单一事实源，含 CGNAT）；
//  2. 跨 host 重定向终止，且内网目标从未被建连；
//  3. 同 host 重定向仍可用（不改变合法用法）；
//  4. 超出 MaxUploadFileSize 的响应体（含 chunked、无 Content-Length）被拒；
//  5. 非文本 Content-Type（含缺头时嗅探出的二进制）被拒；
//  6. 生产客户端结构性地挂着拨号期复校传输且不设代理。

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// withLocalFetchSeam 仅测试用：httptest 监听 127.0.0.1，而生产守卫按设计拒绝环回，
// 这里替换校验器与传输以放行本地上游；用例结束恢复生产守卫。
func withLocalFetchSeam(t *testing.T) {
	t.Helper()
	prevValidate, prevTransport := validateFetchURL, urlFetchTransport
	validateFetchURL = func(string) error { return nil }
	urlFetchTransport = func() http.RoundTripper { return &http.Transport{} }
	t.Cleanup(func() {
		validateFetchURL = prevValidate
		urlFetchTransport = prevTransport
	})
}

// TestFetchURLText_RejectsInternalAndNonHTTPSchemes 第一层：请求前校验。
func TestFetchURLText_RejectsInternalAndNonHTTPSchemes(t *testing.T) {
	targets := []string{
		"http://127.0.0.1:8080/",
		"http://localhost:8080/",
		"http://[::1]:8080/",
		"http://169.254.169.254/latest/meta-data/iam/security-credentials/",
		"http://10.0.0.5/",
		"http://192.168.1.10/",
		"http://172.16.0.9/",
		"http://100.64.0.7/", // CGNAT：旧 ValidateURL 漏拒段
		"http://0.0.0.0/",
		"file:///etc/passwd",
		"ftp://example.com/a.txt",
		"gopher://127.0.0.1:6379/_INFO",
	}
	for _, target := range targets {
		if _, err := fetchURLText(context.Background(), target); err == nil {
			t.Errorf("fetchURLText(%q) 应被拒绝，实际放行", target)
		}
	}
}

// TestFetchURLText_FetchesTextDirect 合法直连仍可用（不改变正常用法）。
func TestFetchURLText_FetchesTextDirect(t *testing.T) {
	withLocalFetchSeam(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>hello knowledge</body></html>"))
	}))
	defer srv.Close()

	body, err := fetchURLText(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("合法文本 URL 抓取失败: %v", err)
	}
	if !strings.Contains(body, "hello knowledge") {
		t.Fatalf("正文缺失，实际 %q", body)
	}
}

// TestFetchURLText_RefusesCrossHostRedirect 核心回归：公网 URL 302 到内网，
// 内网目标一次都不能被访问。
func TestFetchURLText_RefusesCrossHostRedirect(t *testing.T) {
	withLocalFetchSeam(t)

	var hits int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("cloud-metadata"))
	}))
	defer internal.Close()

	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/latest/meta-data/", http.StatusFound)
	}))
	defer external.Close()

	_, err := fetchURLText(context.Background(), external.URL)
	if err == nil {
		t.Fatal("跨 host 重定向到内网必须被拒绝，实际放行")
	}
	if !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("拒绝原因应来自重定向策略，实际: %v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("内网目标被访问了 %d 次（SSRF 未拦住）", n)
	}
}

// TestFetchURLText_AllowsSameHostRedirect 同 host 跳转不应被误伤。
func TestFetchURLText_AllowsSameHostRedirect(t *testing.T) {
	withLocalFetchSeam(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("final-body"))
			return
		}
		http.Redirect(w, r, "/final", http.StatusFound)
	}))
	defer srv.Close()

	body, err := fetchURLText(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("同 host 重定向应放行，实际: %v", err)
	}
	if body != "final-body" {
		t.Fatalf("重定向后的正文 = %q，期望 final-body", body)
	}
}

// TestFetchURLText_StopsRedirectLoop 重定向上限生效（不无限跟随）。
func TestFetchURLText_StopsRedirectLoop(t *testing.T) {
	withLocalFetchSeam(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := fetchURLText(context.Background(), srv.URL); err == nil {
		t.Fatal("自环重定向应在达到上限后报错")
	}
}

// TestFetchURLText_RejectsOversizedBody chunked 响应没有 Content-Length，
// 必须由 LimitReader 兜底；超过 MaxUploadFileSize 即拒绝。
func TestFetchURLText_RejectsOversizedBody(t *testing.T) {
	withLocalFetchSeam(t)
	prev := maxUploadFileSizeProvider
	maxUploadFileSizeProvider = func() int64 { return 64 }
	t.Cleanup(func() { maxUploadFileSizeProvider = prev })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		flusher := w.(http.Flusher)
		// 逐字节写 + Flush，强制 chunked 编码（无 Content-Length 预检）。
		for i := 0; i < 65; i++ {
			_, _ = w.Write([]byte("a"))
			flusher.Flush()
		}
	}))
	defer srv.Close()

	_, err := fetchURLText(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("超过上限的响应体必须被拒绝，实际放行")
	}
	if !strings.Contains(err.Error(), "上限") {
		t.Fatalf("拒绝原因应为大小上限，实际: %v", err)
	}
}

// TestFetchURLText_RejectsNonTextContentType 非文本类型不进知识库。
func TestFetchURLText_RejectsNonTextContentType(t *testing.T) {
	withLocalFetchSeam(t)

	for _, contentType := range []string{"application/octet-stream", "application/pdf", "image/png"} {
		t.Run(contentType, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				_, _ = w.Write(bytes.Repeat([]byte{0x00, 0x01, 0x02, 0x03}, 8))
			}))
			defer srv.Close()

			_, err := fetchURLText(context.Background(), srv.URL)
			if err == nil {
				t.Fatalf("Content-Type=%s 必须被拒绝", contentType)
			}
			if !strings.Contains(err.Error(), "内容类型") {
				t.Fatalf("拒绝原因应为内容类型，实际: %v", err)
			}
		})
	}
}

// TestFetchURLText_RejectsBinaryWithMissingContentType 服务端不声明类型时
// 按正文嗅探复校，二进制仍被拒（不能靠省略头绕过类型检查）。
func TestFetchURLText_RejectsBinaryWithMissingContentType(t *testing.T) {
	withLocalFetchSeam(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Content-Type"] = nil // 抑制 net/http 自动嗅探
		_, _ = w.Write(bytes.Repeat([]byte{0x00, 0x01, 0x02, 0x03}, 64))
	}))
	defer srv.Close()

	_, err := fetchURLText(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("缺 Content-Type 的二进制响应必须被嗅探拒掉")
	}
	if !strings.Contains(err.Error(), "内容类型") {
		t.Fatalf("拒绝原因应为内容类型，实际: %v", err)
	}
}

// TestNewURLFetchClient_GuardedByDefault 结构性断言（红转绿锚点）：生产客户端
// 挂的是带拨号期复校的 Transport，且不设 Proxy（不接受环境变量代理跳板）。
func TestNewURLFetchClient_GuardedByDefault(t *testing.T) {
	client := newURLFetchClient()
	if client.CheckRedirect == nil {
		t.Fatal("生产客户端必须设置 CheckRedirect 策略")
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr.DialContext == nil {
		t.Fatalf("Transport 应为带 DialContext 的守卫传输，实际 %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("URL 导入客户端不得设置 Proxy（出站目标必须是被校验的 endpoint 本身）")
	}
}
