package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/secrets"
)

// F-S166-01 回归：常见凭据拼写与嵌套 headers/数组必须一并加密、解密、掩码。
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

	// 非凭据键不得误伤。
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

	// 再加密一次必须幂等：已是密文的字段不得被二次加密。
	if err := svc.encryptAuthConfig(context.Background(), src); err != nil {
		t.Fatalf("二次加密失败: %v", err)
	}
	if got := nestedString(t, parseJSONField(src.AuthConfig), "access_token"); got != nestedString(t, cfg, "access_token") {
		t.Errorf("二次加密改变了 access_token 密文: %q", got)
	}

	// 内部解密：所有疑似凭据字段都要还原成明文，否则请求会带密文发出去。
	decrypted := decryptAuthConfig(src.AuthConfig)
	for name, secret := range plain {
		if !strings.Contains(decrypted, secret) {
			t.Errorf("%s 解密后未恢复明文: %s", name, decrypted)
		}
	}

	// 出参掩码：解密后的明文不得回显。
	masked := model.MaskAuthConfig(decrypted)
	for name, secret := range plain {
		if strings.Contains(masked, secret) {
			t.Errorf("%s 明文出现在掩码结果中: %s", name, masked)
		}
	}
	if !strings.Contains(masked, "****") {
		t.Errorf("掩码结果应带 **** 提示: %s", masked)
	}
}

// 前端把 GET 到的嵌套掩码串原样 PUT 回来时，必须从库中同一路径恢复密文。
func TestOpenAPIMergeMaskedAuthConfigRestoresNestedCredentials(t *testing.T) {
	existing := `{
		"access_token": "enc:v1:old-access-cipher",
		"client_secret": "enc:v1:old-client-cipher",
		"headers": {"Authorization": "enc:v1:old-header-cipher"},
		"tokens": ["enc:v1:old-array-cipher"],
		"url": "https://old.example/export",
		"method": "GET"
	}`
	incoming := `{
		"access_token": "****cess",
		"client_secret": "****ient",
		"headers": {"Authorization": "****ader"},
		"tokens": ["****rray"],
		"url": "https://new.example/export",
		"method": "POST"
	}`
	out := mergeMaskedAuthConfig(existing, incoming)
	cfg := parseJSONField(out)
	if got := nestedString(t, cfg, "access_token"); got != "enc:v1:old-access-cipher" {
		t.Errorf("access_token 未恢复库中密文: %q", got)
	}
	if got := nestedString(t, cfg, "client_secret"); got != "enc:v1:old-client-cipher" {
		t.Errorf("client_secret 未恢复库中密文: %q", got)
	}
	if got := nestedString(t, cfg, "headers", "Authorization"); got != "enc:v1:old-header-cipher" {
		t.Errorf("headers.Authorization 未恢复库中密文: %q", got)
	}
	tokens, _ := cfg["tokens"].([]any)
	if len(tokens) != 1 || tokens[0] != "enc:v1:old-array-cipher" {
		t.Errorf("tokens[0] 未恢复库中密文: %v", cfg["tokens"])
	}
	if got := nestedString(t, cfg, "url"); got != "https://new.example/export" {
		t.Errorf("非凭据键应允许覆盖，实际 %q", got)
	}
	if got := nestedString(t, cfg, "method"); got != "POST" {
		t.Errorf("非凭据键应允许覆盖，实际 %q", got)
	}

	// 显式传入的新明文凭据不能被旧密文覆盖。
	out = mergeMaskedAuthConfig(existing, `{"api_key": "brand-new-api-key-value"}`)
	if got := nestedString(t, parseJSONField(out), "api_key"); got != "brand-new-api-key-value" {
		t.Errorf("新凭据应覆盖旧值，实际 %q", got)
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
