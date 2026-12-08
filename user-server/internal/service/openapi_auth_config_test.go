package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/secrets"
)

func TestOpenAPIAuthConfigEncryptsCommonCredentialSpellings(t *testing.T) {
	secrets.ResetForTest()
	t.Cleanup(secrets.ResetForTest)
	t.Setenv("MASTER_KEY", strings.Repeat("k", 32))
	if err := secrets.InitFromEnv(); err != nil {
		t.Fatalf("初始化测试主密钥失败: %v", err)
	}

	plain := map[string]string{
		"access_token":                  "access-token-value-123456",
		"api_key":                       "api-key-value-123456",
		"client_secret":                 "client-secret-value-123456",
		"headers.Authorization":         "Bearer header-auth-token-value-123456",
		"headers.X-Api-Key":             "x-api-key-value-123456",
		"headers_list[0].Authorization": "Bearer array-header-auth-value-123456",
		"tokens[0]":                     "array-token-value-123456",
		"token":                         "legacy-token-value-123456",
	}
	src := &model.KnowledgeOpenAPISource{
		AuthType: "bearer",
		AuthConfig: `{
			"access_token": "` + plain["access_token"] + `",
			"api_key": "` + plain["api_key"] + `",
			"client_secret": "` + plain["client_secret"] + `",
			"headers": {
				"Authorization": "` + plain["headers.Authorization"] + `",
				"X-Api-Key": "` + plain["headers.X-Api-Key"] + `",
				"Accept": "application/json"
			},
			"headers_list": [{"Authorization": "` + plain["headers_list[0].Authorization"] + `"}],
			"tokens": ["` + plain["tokens[0]"] + `"],
			"token": "` + plain["token"] + `",
			"url": "https://example.com/export",
			"method": "GET",
			"username": "svc-user",
			"client_id": "client-id-123",
			"token_url": "https://example.com/oauth/token"
		}`,
	}
	svc := &OpenAPIService{}
	if err := svc.encryptAuthConfig(context.Background(), src); err != nil {
		t.Fatalf("加密 auth_config 失败: %v", err)
	}
	for name, secret := range plain {
		if strings.Contains(src.AuthConfig, secret) {
			t.Fatalf("%s 的明文仍落在库值中: %s", name, src.AuthConfig)
		}
	}

	cfg := parseJSONField(src.AuthConfig)
	assertCipher := func(name, got string) {
		t.Helper()
		if !secrets.IsCiphertextFormat(got) {
			t.Errorf("%s 应为 enc:v1 密文，实际 %q", name, got)
		}
	}
	assertCipher("access_token", nestedString(t, cfg, "access_token"))
	assertCipher("api_key", nestedString(t, cfg, "api_key"))
	assertCipher("client_secret", nestedString(t, cfg, "client_secret"))
	assertCipher("headers.Authorization", nestedString(t, cfg, "headers", "Authorization"))
	assertCipher("headers.X-Api-Key", nestedString(t, cfg, "headers", "X-Api-Key"))
	assertCipher("token", nestedString(t, cfg, "token"))
	tokens, _ := cfg["tokens"].([]any)
	if len(tokens) != 1 {
		t.Fatalf("tokens 数组长度异常: %v", cfg["tokens"])
	}
	arrayToken, _ := tokens[0].(string)
	assertCipher("tokens[0]", arrayToken)
	headerList, _ := cfg["headers_list"].([]any)
	if len(headerList) != 1 {
		t.Fatalf("headers_list 数组长度异常: %v", cfg["headers_list"])
	}
	headerEntry, _ := headerList[0].(map[string]any)
	assertCipher("headers_list[0].Authorization", nestedString(t, headerEntry, "Authorization"))

	if got := nestedString(t, cfg, "url"); got != "https://example.com/export" {
		t.Errorf("url 被误改: %q", got)
	}
	if got := nestedString(t, cfg, "method"); got != "GET" {
		t.Errorf("method 被误改: %q", got)
	}
	if got := nestedString(t, cfg, "username"); got != "svc-user" {
		t.Errorf("username 被误改: %q", got)
	}
	if got := nestedString(t, cfg, "client_id"); got != "client-id-123" {
		t.Errorf("client_id 被误改: %q", got)
	}
	if got := nestedString(t, cfg, "token_url"); got != "https://example.com/oauth/token" {
		t.Errorf("token_url 被误改: %q", got)
	}
	if got := nestedString(t, cfg, "headers", "Accept"); got != "application/json" {
		t.Errorf("headers.Accept 被误改: %q", got)
	}

	if err := svc.encryptAuthConfig(context.Background(), src); err != nil {
		t.Fatalf("二次加密失败: %v", err)
	}
	if got := nestedString(t, parseJSONField(src.AuthConfig), "access_token"); got != nestedString(t, cfg, "access_token") {
		t.Errorf("二次加密改变了 access_token 密文: %q", got)
	}

	decrypted := decryptAuthConfig(src.AuthConfig)
	for name, secret := range plain {
		if !strings.Contains(decrypted, secret) {
			t.Errorf("%s 解密后未恢复明文: %s", name, decrypted)
		}
	}

	responseBody := model.AuthConfigForResponse(decrypted)
	for name, secret := range plain {
		if !strings.Contains(responseBody, secret) {
			t.Errorf("%s 出参应回明文便于核对: %s", name, responseBody)
		}
	}
}

func nestedString(t *testing.T, root map[string]any, path ...string) string {
	t.Helper()
	var cur any = root
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("路径 %v 在 %q 处不是对象: %v", path, p, cur)
		}
		cur, ok = m[p]
		if !ok {
			t.Fatalf("路径 %v 缺少字段 %q", path, p)
		}
	}
	s, ok := cur.(string)
	if !ok {
		t.Fatalf("路径 %v 不是字符串: %v", path, cur)
	}
	return s
}
