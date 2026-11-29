package kbconnector

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/pkg/urlguard"
)

// withWebhttpTestSeams 替换包级出站接缝：httptest 监听 127.0.0.1，而生产口径
// （urlguard）按设计拒绝环回地址。validate 为 nil 时保留真实校验器。
func withWebhttpTestSeams(t *testing.T, validate func(string) error) {
	t.Helper()
	origValidate, origTransport := webhttpValidateURL, webhttpTransport
	if validate != nil {
		webhttpValidateURL = validate
	}
	webhttpTransport = func() http.RoundTripper {
		// 显式不带 Proxy：测试请求只应打到本机 httptest，避免环境代理变量干扰。
		return &http.Transport{Proxy: nil}
	}
	t.Cleanup(func() {
		webhttpValidateURL, webhttpTransport = origValidate, origTransport
	})
}

// allowLoopbackForTest 放行本机 httptest 服务器，用于验证守卫之外的业务分支。
func allowLoopbackForTest(t *testing.T) {
	t.Helper()
	withWebhttpTestSeams(t, func(string) error { return nil })
}

// 租户配置的 manifest_url 指向本机时必须被 urlguard 拒绝，且请求根本不能发出。
func TestWebhttpManifestRejectsLoopback(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"docs":[]}`))
	}))
	defer srv.Close()

	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{"manifest_url": srv.URL})
	if err == nil {
		t.Fatal("环回地址必须被拒绝，实际成功")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
	}
	if hits != 0 {
		t.Fatalf("出站校验应在建连前拦截，实际请求到达测试服务器 %d 次", hits)
	}
}

// 云元数据地址（169.254.169.254）必须被拒绝（链路本地段）。
func TestWebhttpManifestRejectsCloudMetadata(t *testing.T) {
	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{
		"manifest_url": "http://169.254.169.254/latest/meta-data/",
	})
	if err == nil {
		t.Fatal("云元数据地址必须被拒绝，实际成功")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "169.254.169.254") {
		t.Fatalf("错误文案应点名被拒地址: %v", err)
	}
}

// 非 http(s) scheme（file:// 等）必须被拒绝。
func TestWebhttpManifestRejectsNonHTTPScheme(t *testing.T) {
	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{"manifest_url": "file:///etc/passwd"})
	if err == nil {
		t.Fatal("file:// 必须被拒绝，实际成功")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "http/https") {
		t.Fatalf("错误文案应说明仅支持 http/https: %v", err)
	}
}

// 清单来自合法 host，但 docs[].url 指向内网：List 正常返回，Fetch 必须拒绝且不建连。
func TestWebhttpDocURLRejectsLoopback(t *testing.T) {
	var docHits int32
	docSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&docHits, 1)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4"))
	}))
	defer docSrv.Close()

	payload := fmt.Sprintf(`{"docs":[{"title":"a.pdf","url":%q}]}`, docSrv.URL+"/a.pdf")
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer manifestSrv.Close()

	// 只放行测试清单地址；文档地址走真实 urlguard 校验。
	withWebhttpTestSeams(t, func(raw string) error {
		if raw == manifestSrv.URL {
			return nil
		}
		return urlguard.ValidatePublicHTTPURL(raw)
	})

	p, _ := LookupProvider("webhttp")
	docs, err := p.List(context.Background(), map[string]any{"manifest_url": manifestSrv.URL})
	if err != nil {
		t.Fatalf("清单本身合法，List 不应失败: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("期望 1 个文档，实际 %d", len(docs))
	}
	fetchErr := func() error {
		_, err := docs[0].Fetch(context.Background())
		return err
	}()
	if fetchErr == nil {
		t.Fatal("内网文档 URL 必须被拒绝")
	}
	if !strings.Contains(fetchErr.Error(), "出站校验") {
		t.Fatalf("错误文案应说明出站校验失败: %v", fetchErr)
	}
	if docHits != 0 {
		t.Fatalf("出站校验应在建连前拦截，实际文档请求到达 %d 次", docHits)
	}
}

// 同 host 重定向到内网/元数据地址必须终止（初始 host 已过公网校验，换 host 即换信任边界）。
func TestWebhttpManifestCrossHostRedirectRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()

	allowLoopbackForTest(t)
	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{"manifest_url": srv.URL})
	if err == nil {
		t.Fatal("跨 host 重定向必须被终止")
	}
	if !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("错误文案应说明重定向被终止: %v", err)
	}
}

// 同 host 重定向循环必须被跳数上限截断，不能无限跟随。
func TestWebhttpManifestRedirectLoopBounded(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()

	allowLoopbackForTest(t)
	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{"manifest_url": srv.URL + "/loop"})
	if err == nil {
		t.Fatal("重定向循环必须报错")
	}
	if !strings.Contains(err.Error(), "重定向次数过多") {
		t.Fatalf("错误文案应说明重定向次数超限: %v", err)
	}
}

// 文档下载返回 HTML（内网页面/登录页）时必须拒绝入库。
func TestWebhttpDocRejectsHTMLContentType(t *testing.T) {
	docSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>internal admin page</body></html>"))
	}))
	defer docSrv.Close()

	payload := fmt.Sprintf(`{"docs":[{"title":"a.txt","url":%q}]}`, docSrv.URL+"/a.txt")
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer manifestSrv.Close()

	allowLoopbackForTest(t)
	p, _ := LookupProvider("webhttp")
	docs, err := p.List(context.Background(), map[string]any{"manifest_url": manifestSrv.URL})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("期望 1 个文档，实际 %d", len(docs))
	}
	_, ferr := docs[0].Fetch(context.Background())
	if ferr == nil {
		t.Fatal("HTML 文档必须被拒绝")
	}
	if !strings.Contains(ferr.Error(), "HTML") {
		t.Fatalf("错误文案应说明 HTML 被拒绝: %v", ferr)
	}
}

// 合法文档类型（application/pdf）不应被 Content-Type 白名单误伤。
func TestWebhttpDocAcceptsPDF(t *testing.T) {
	want := []byte("%PDF-1.4 fake body")
	docSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(want)
	}))
	defer docSrv.Close()

	payload := fmt.Sprintf(`{"docs":[{"title":"a.pdf","url":%q}]}`, docSrv.URL+"/a.pdf")
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer manifestSrv.Close()

	allowLoopbackForTest(t)
	p, _ := LookupProvider("webhttp")
	docs, err := p.List(context.Background(), map[string]any{"manifest_url": manifestSrv.URL})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("期望 1 个文档，实际 %d", len(docs))
	}
	got, err := docs[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

// 清单返回非 JSON 的二进制类型时按配置错误拒绝（带 Content-Type 提示）。
func TestWebhttpManifestRejectsBinaryContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4"))
	}))
	defer srv.Close()

	allowLoopbackForTest(t)
	p, _ := LookupProvider("webhttp")
	_, err := p.List(context.Background(), map[string]any{"manifest_url": srv.URL})
	if err == nil {
		t.Fatal("二进制清单必须被拒绝")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "Content-Type") {
		t.Fatalf("错误文案应包含 Content-Type: %v", err)
	}
}

// 响应体上限：超过 limit 必须报错，不能把截断内容当成功返回。
func TestReadCappedBodyRejectsOverLimit(t *testing.T) {
	if _, err := readCappedBody(strings.NewReader("0123456789"), 4, "文档"); err == nil {
		t.Fatal("超限响应体必须报错")
	}
	got, err := readCappedBody(strings.NewReader("0123"), 4, "文档")
	if err != nil {
		t.Fatalf("等长响应体不应报错: %v", err)
	}
	if string(got) != "0123" {
		t.Fatalf("body = %q, want 0123", got)
	}
}
