package service

// F-S066-01 回归：OpenAPI 数据源 test/sync 不得成为 SSRF 出口。
//
// 锁四条腿：
//  1. 回环/私网/链路本地/云元数据地址在配置期即被拒，且请求从未发出；
//  2. 出站客户端不跟随重定向（302 到内网不生效）、不设 Proxy；
//  3. 响应体按 5MB 截断，测试接口不回显上游正文；
//  4. auth_config 中的凭据加密落库、出参掩码（F-S066-03）。

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/secrets"
)

type openAPIRoundTripFunc func(*http.Request) (*http.Response, error)

func (f openAPIRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestOpenAPITestConnectionRejectsPrivateEndpoints 私网目标必须在拨号前被拒。
func TestOpenAPITestConnectionRejectsPrivateEndpoints(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = io.WriteString(w, "internal-secret")
	}))
	defer srv.Close()

	svc := &OpenAPIService{client: newGuardedOpenAPIClient()}
	res, err := svc.TestConnection(context.Background(), &model.KnowledgeOpenAPISource{
		Endpoint: srv.URL, Method: "GET",
	})
	if err != nil {
		t.Fatalf("TestConnection 不应返回 error（结果走 success 字段）: %v", err)
	}
	if res["success"] != false {
		t.Errorf("回环地址必须判失败，实际 %v", res)
	}
	if hits != 0 {
		t.Errorf("私网地址不应产生任何出站请求，实际命中 %d 次", hits)
	}

	for _, endpoint := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"http://100.64.0.1/",
		"http://[::1]/",
		"ftp://203.0.113.10/x",
	} {
		res, err := svc.TestConnection(context.Background(), &model.KnowledgeOpenAPISource{
			Endpoint: endpoint, Method: "GET",
		})
		if err != nil {
			t.Fatalf("%s: 不应返回 error: %v", endpoint, err)
		}
		if res["success"] != false {
			t.Errorf("%s 必须被拒绝，实际 %v", endpoint, res)
		}
	}
}

// TestOpenAPIGuardedClientDoesNotFollowRedirects 302 不跟随，避免跳转绕过校验。
func TestOpenAPIGuardedClientDoesNotFollowRedirects(t *testing.T) {
	client := newGuardedOpenAPIClient()
	req := httptest.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data/", nil)
	if err := client.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Errorf("CheckRedirect 必须返回 http.ErrUseLastResponse，实际 %v", err)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport 应为 *http.Transport，实际 %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Error("出站 Transport 不得配置 Proxy（环境代理会成为 SSRF 跳板）")
	}
	if tr.DialContext == nil {
		t.Error("Transport 必须带 DialControl 复校（DialContext 为空）")
	}
}

// TestOpenAPITestConnectionPublicEndpointSucceeds 公网字面量地址正常返回状态与大小。
func TestOpenAPITestConnectionPublicEndpointSucceeds(t *testing.T) {
	svc := &OpenAPIService{client: &http.Client{
		Transport: openAPIRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"items":[]}`)),
			}, nil
		}),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}
	res, err := svc.TestConnection(context.Background(), &model.KnowledgeOpenAPISource{
		Endpoint: "http://198.51.100.7/export", Method: "GET",
	})
	if err != nil {
		t.Fatalf("TestConnection 不应返回 error: %v", err)
	}
	if res["success"] != true {
		t.Errorf("公网地址 200 应判成功，实际 %v", res)
	}
	if res["status_code"] != http.StatusOK {
		t.Errorf("status_code 期望 200，实际 %v", res["status_code"])
	}
	if _, hasSample := res["body_sample"]; hasSample {
		t.Errorf("测试连接不得回显上游正文: %v", res)
	}
}

// TestOpenAPITestConnectionCapsBodyAndNeverEchoesIt 响应体截断且不回显。
func TestOpenAPITestConnectionCapsBodyAndNeverEchoesIt(t *testing.T) {
	secret := "INTERNAL-ONLY-CONTENT"
	body := secret + strings.Repeat("a", int(maxOpenAPIResponseBytes))
	svc := &OpenAPIService{client: &http.Client{
		Transport: openAPIRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader([]byte(body))),
			}, nil
		}),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}

	res, err := svc.TestConnection(context.Background(), &model.KnowledgeOpenAPISource{
		// 文档网段字面量：urlguard 只按 IP 段判定，不需要真实 DNS 解析。
		Endpoint: "http://203.0.113.10/export", Method: "GET",
	})
	if err != nil {
		t.Fatalf("TestConnection 不应返回 error: %v", err)
	}
	if _, hasSample := res["body_sample"]; hasSample {
		t.Fatalf("测试连接不得回显上游正文: %v", res)
	}
	size, _ := res["body_size"].(int)
	if int64(size) > maxOpenAPIResponseBytes {
		t.Errorf("body_size 应被截断到 %d，实际 %d", maxOpenAPIResponseBytes, size)
	}
	if res["truncated"] != true {
		t.Errorf("超限响应必须标记 truncated，实际 %v", res)
	}
	for _, v := range res {
		if s, ok := v.(string); ok && strings.Contains(s, secret) {
			t.Fatalf("结果字段泄露了上游正文: %v", res)
		}
	}
}

// TestOpenAPIAuthConfigEncryptedAndMasked 凭据加密落库、解密仅内部使用、出参掩码。
func TestOpenAPIAuthConfigEncryptedAndMasked(t *testing.T) {
	secrets.ResetForTest()
	t.Cleanup(secrets.ResetForTest)
	t.Setenv("MASTER_KEY", strings.Repeat("k", 32))
	if err := secrets.InitFromEnv(); err != nil {
		t.Fatalf("初始化测试主密钥失败: %v", err)
	}

	const token = "super-secret-token-value"
	svc := &OpenAPIService{}
	src := &model.KnowledgeOpenAPISource{
		AuthType:   "bearer",
		AuthConfig: `{"token":"` + token + `"}`,
	}
	if err := svc.encryptAuthConfig(context.Background(), src); err != nil {
		t.Fatalf("加密 auth_config 失败: %v", err)
	}
	if strings.Contains(src.AuthConfig, token) {
		t.Fatalf("落库值仍含明文 token: %s", src.AuthConfig)
	}
	cfg := parseJSONField(src.AuthConfig)
	if v, _ := cfg["token"].(string); !secrets.IsCiphertextFormat(v) {
		t.Fatalf("token 字段应为 enc:v1 密文，实际 %q", v)
	}

	plain := decryptAuthConfig(src.AuthConfig)
	if !strings.Contains(plain, token) {
		t.Errorf("内部解密后应能取回明文 token，实际 %q", plain)
	}
	masked := model.MaskAuthConfig(plain)
	if strings.Contains(masked, token) {
		t.Errorf("响应掩码不得含完整 token: %s", masked)
	}
	if !strings.Contains(masked, "****") {
		t.Errorf("响应掩码应带 **** 前缀: %s", masked)
	}
}
