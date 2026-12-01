package model

import (
	"encoding/json"
	"strings"
	"testing"
)

// F-S166-01 回归：MaskAuthConfig 必须识别常见凭据拼写，并递归处理嵌套 map/数组。
func TestMaskAuthConfigCoversCommonCredentialSpellings(t *testing.T) {
	secrets := map[string]string{
		"access_token":                 "access-token-value-123456",
		"api_key":                      "api-key-value-123456",
		"client_secret":                "client-secret-value-123456",
		"headers.Authorization":        "header-auth-token-value-123456",
		"headers.X-Api-Key":            "x-api-key-value-123456",
		"header_list[0].Authorization": "array-header-auth-value-123456",
		"tokens[0]":                    "array-token-value-123456",
		"legacy_token":                 "legacy-token-value-123456",
		"nested.credentials.key":       "nested-key-value-123456",
	}
	raw := `{
		"access_token": "` + secrets["access_token"] + `",
		"api_key": "` + secrets["api_key"] + `",
		"client_secret": "` + secrets["client_secret"] + `",
		"headers": {
			"Authorization": "` + secrets["headers.Authorization"] + `",
			"X-Api-Key": "` + secrets["headers.X-Api-Key"] + `",
			"Accept": "application/json"
		},
		"header_list": [{"Authorization": "` + secrets["header_list[0].Authorization"] + `"}],
		"tokens": ["` + secrets["tokens[0]"] + `", "{}"],
		"legacy_token": "` + secrets["legacy_token"] + `",
		"credentials": {"key": "` + secrets["nested.credentials.key"] + `"},
		"url": "https://example.com/export",
		"method": "GET",
		"username": "svc-user",
		"client_id": "client-id-123",
		"token_url": "https://example.com/oauth/token",
		"key_id": "key-id-123"
	}`

	masked := MaskAuthConfig(raw)
	for name, secret := range secrets {
		if strings.Contains(masked, secret) {
			t.Errorf("%s 的明文出现在掩码结果中: %s", name, masked)
		}
	}
	if !strings.Contains(masked, "****") {
		t.Errorf("掩码结果应带 **** 提示: %s", masked)
	}

	var cfg map[string]any
	if err := json.Unmarshal([]byte(masked), &cfg); err != nil {
		t.Fatalf("掩码结果必须是合法 JSON: %v (%s)", err, masked)
	}
	// 非凭据键不得误伤：url/method/username/client_id/token_url/key_id 原样保留。
	preserved := map[string]string{
		"url":       "https://example.com/export",
		"method":    "GET",
		"username":  "svc-user",
		"client_id": "client-id-123",
		"token_url": "https://example.com/oauth/token",
		"key_id":    "key-id-123",
	}
	for k, want := range preserved {
		if got, _ := cfg[k].(string); got != want {
			t.Errorf("非凭据键 %s 被误改: got %q want %q", k, got, want)
		}
	}
	headers, _ := cfg["headers"].(map[string]any)
	if got, _ := headers["Accept"].(string); got != "application/json" {
		t.Errorf("headers.Accept 非凭据键被误改: %q", got)
	}
	headerList, _ := cfg["header_list"].([]any)
	if len(headerList) != 1 {
		t.Fatalf("header_list 数组长度异常: %v", cfg["header_list"])
	}
	headerEntry, _ := headerList[0].(map[string]any)
	if got, _ := headerEntry["Authorization"].(string); !strings.HasPrefix(got, "****") {
		t.Errorf("header_list[0].Authorization 未被掩码: %q", got)
	}
}

// 历史四键（token/key/secret/password）必须继续被掩码，不能因扩大判定而回退。
func TestMaskAuthConfigKeepsLegacyKeysMasked(t *testing.T) {
	raw := `{
		"token": "legacy-token-value-123456",
		"key": "legacy-key-value-123456",
		"secret": "legacy-secret-value-123456",
		"password": "legacy-password-value-123456",
		"url": "https://example.com/export"
	}`
	masked := MaskAuthConfig(raw)
	for _, secret := range []string{
		"legacy-token-value-123456",
		"legacy-key-value-123456",
		"legacy-secret-value-123456",
		"legacy-password-value-123456",
	} {
		if strings.Contains(masked, secret) {
			t.Errorf("历史凭据键明文出现在掩码结果中: %s", masked)
		}
	}
	if !strings.Contains(masked, `"url":"https://example.com/export"`) {
		t.Errorf("非凭据键 url 不应被改动: %s", masked)
	}
}

// 非法 JSON 仍按历史契约返回 "{}"，不能把脏值回显给客户端。
func TestMaskAuthConfigInvalidJSONReturnsEmptyObject(t *testing.T) {
	if got := MaskAuthConfig("{not-json"); got != "{}" {
		t.Errorf("非法 JSON 应返回 {}，实际 %q", got)
	}
	if got := MaskAuthConfig(""); got != "" {
		t.Errorf("空串应原样返回，实际 %q", got)
	}
}
