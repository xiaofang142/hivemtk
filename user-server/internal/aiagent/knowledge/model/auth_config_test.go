package model

import (
	"testing"
)

// AuthConfigForResponse 把合法 JSON 原样下发，非法 JSON 收敛成 "{}"。
func TestAuthConfigForResponseKeepsCredentialsForAdminReview(t *testing.T) {
	raw := `{
		"access_token": "access-token-value-123456",
		"api_key": "api-key-value-123456",
		"client_secret": "client-secret-value-123456",
		"headers": {
			"Authorization": "header-auth-token-value-123456",
			"Accept": "application/json"
		},
		"header_list": [{"Authorization": "array-header-auth-value-123456"}],
		"tokens": ["array-token-value-123456", "{}"],
		"legacy_token": "legacy-token-value-123456",
		"credentials": {"key": "nested-key-value-123456"},
		"url": "https://example.com/export",
		"method": "GET",
		"username": "svc-user",
		"client_id": "client-id-123",
		"token_url": "https://example.com/oauth/token",
		"key_id": "key-id-123"
	}`

	got := AuthConfigForResponse(raw)
	if got != raw {
		t.Fatalf("合法 JSON 应原样下发便于二次打开核对，实际 %q", got)
	}
}

func TestAuthConfigForResponseInvalidJSONReturnsEmptyObject(t *testing.T) {
	if got := AuthConfigForResponse("{not-json"); got != "{}" {
		t.Errorf("非法 JSON 应返回 {}，实际 %q", got)
	}
	if got := AuthConfigForResponse(""); got != "" {
		t.Errorf("空串应原样返回，实际 %q", got)
	}
}
