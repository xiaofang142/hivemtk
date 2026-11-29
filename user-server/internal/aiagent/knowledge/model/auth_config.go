package model

import (
	"encoding/json"
	"strings"
)

// authConfigSensitiveKeys 是 OpenAPI 数据源 auth_config 中按凭据对待的字段。
// 这些字段落库前必须经 secrets.EncryptString 加密，出参必须掩码。
var authConfigSensitiveKeys = []string{"token", "key", "secret", "password"}

// SensitiveAuthConfigKeys 返回需要加密/掩码的 auth_config 字段名（只读副本）。
func SensitiveAuthConfigKeys() []string {
	out := make([]string, len(authConfigSensitiveKeys))
	copy(out, authConfigSensitiveKeys)
	return out
}

// IsMaskedSecret 判断值是否为响应掩码（"****"+尾 4 位）。
func IsMaskedSecret(v string) bool {
	return strings.HasPrefix(v, "****")
}

// MaskAuthConfig 返回可下发给客户端的 auth_config：敏感字段只保留尾 4 位。
//
// 解析失败时返回 "{}" 而不是原文，避免把非 JSON 的历史脏值原样回显。
func MaskAuthConfig(raw string) string {
	if raw == "" {
		return ""
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return "{}"
	}
	for _, k := range authConfigSensitiveKeys {
		v, ok := cfg[k].(string)
		if !ok || v == "" {
			continue
		}
		cfg[k] = maskSecret(v)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		return "{}"
	}
	return string(out)
}

func maskSecret(v string) string {
	runes := []rune(v)
	tail := 4
	if len(runes) < tail {
		tail = len(runes)
	}
	return "****" + string(runes[len(runes)-tail:])
}
