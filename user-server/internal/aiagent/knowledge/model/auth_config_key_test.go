package model

import "testing"

// F-S166-01：疑似凭据键判定必须覆盖常见拼写，同时不把非凭据键误判。
func TestIsSensitiveAuthConfigKey(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		// 历史四键。
		{"token", true},
		{"TOKEN", true},
		{"key", true},
		{"secret", true},
		{"password", true},

		// 下划线/连字符/驼峰/复数形态。
		{"access_token", true},
		{"Access-Token", true},
		{"accessToken", true},
		{"refresh_token", true},
		{"bot_token", true},
		{"tenant-access-token", true},
		{"tokens", true},
		{"api_key", true},
		{"API-KEY", true},
		{"apiKey", true},
		{"x-api-key", true},
		{"X-Api-Key", true},
		{"client_secret", true},
		{"clientSecret", true},
		{"secret_key", true},
		{"private_key", true},
		{"privateKey", true},
		{"signing_key", true},
		{"passphrase", true},
		{"authorization", true},
		{"Authorization", true},
		{"headers.Authorization", true},
		{"proxy_authorization", true},
		{"cookie", true},
		{"session-cookie", true},
		{"credentials", true},
		{"user_credentials", true},
		{"signature", true},

		// 非凭据键不得误伤。
		{"", false},
		{"url", false},
		{"URL", false},
		{"method", false},
		{"endpoint", false},
		{"auth_type", false},
		{"header", false},
		{"username", false},
		{"user", false},
		{"client_id", false},
		{"token_url", false},
		{"access_token_url", false},
		{"name", false},
		{"schedule", false},
		{"content_type", false},
		{"key_id", false},
		{"monkey", false},
		{"keyword", false},
		{"max_tokens", false},
		{"token_count", false},
	}
	for _, c := range cases {
		if got := IsSensitiveAuthConfigKey(c.key); got != c.want {
			t.Errorf("IsSensitiveAuthConfigKey(%q)=%v，期望 %v", c.key, got, c.want)
		}
	}
}
