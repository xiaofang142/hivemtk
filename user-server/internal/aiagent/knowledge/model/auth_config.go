package model

import (
	"encoding/json"
	"strings"
)

// auth_config 是租户可自由填写的 JSON，凭据字段名没有 schema 约束。
// 只认 token/key/secret/password 四个精确键会漏掉 access_token、api_key、
// client_secret、headers.Authorization 等常见拼写（F-S166-01），因此这里按
// 「疑似凭据键」统一判定，加密、解密、掩码、掩码回填全部复用同一函数。

// 精确匹配的凭据键（归一化后：小写，_ - . 空白均视为分隔符）。
var authConfigSensitiveExactKeys = map[string]struct{}{
	"token":         {},
	"tokens":        {},
	"key":           {},
	"keys":          {},
	"secret":        {},
	"secrets":       {},
	"password":      {},
	"passwords":     {},
	"passwd":        {},
	"pwd":           {},
	"passphrase":    {},
	"authorization": {},
	"cookie":        {},
	"bearer":        {},
	"signature":     {},
	"credential":    {},
	"credentials":   {},
	// 驼峰/无分隔符的常见复合词。
	"apikey":       {},
	"accesskey":    {},
	"secretkey":    {},
	"privatekey":   {},
	"signingkey":   {},
	"masterkey":    {},
	"authkey":      {},
	"appkey":       {},
	"clientkey":    {},
	"clientsecret": {},
}

// 带分隔符的后缀：access_token / client-secret / x-api-key / headers.Authorization 等。
var authConfigSensitiveSeparatedSuffixes = []string{
	"_token", "_secret", "_password", "_passwd", "_pwd", "_passphrase",
	"_key", "_authorization", "_cookie", "_signature", "_credential", "_credentials",
}

// 无分隔符的后缀：accessToken / botToken / privateKey 等驼峰形态。
// 刻意不收录裸 "key" 后缀，避免 monkey/hockey/keyword 之类误伤。
var authConfigSensitiveCompactSuffixes = []string{
	"token", "secret", "password", "passwd", "passphrase",
	"apikey", "accesskey", "secretkey", "privatekey", "signingkey",
	"masterkey", "authkey", "appkey", "clientkey", "clientsecret",
	"cookie", "credential", "credentials",
}

// IsSensitiveAuthConfigKey 判断 auth_config 字段名是否应按凭据处理。
//
// 大小写不敏感；下划线、连字符、点号、空白都视为分隔符，因此
// access_token / Access-Token / accessToken / headers.Authorization 都能命中；
// url、method、endpoint、username、client_id、token_url 等非凭据键不会命中。
func IsSensitiveAuthConfigKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	separated := strings.NewReplacer("-", "_", ".", "_", " ", "_").Replace(k)
	compact := strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(k)
	if _, ok := authConfigSensitiveExactKeys[separated]; ok {
		return true
	}
	if _, ok := authConfigSensitiveExactKeys[compact]; ok {
		return true
	}
	for _, suffix := range authConfigSensitiveSeparatedSuffixes {
		if strings.HasSuffix(separated, suffix) {
			return true
		}
	}
	for _, suffix := range authConfigSensitiveCompactSuffixes {
		if strings.HasSuffix(compact, suffix) {
			return true
		}
	}
	return false
}

// TransformAuthConfigSecrets 递归遍历 auth_config，对疑似凭据键下的字符串值调用 fn。
//
// 遍历规则：
//   - 每个对象层按字段名独立判定，嵌套 headers 里的 Authorization 同样命中；
//   - 疑似凭据键下的数组元素继承敏感上下文，数组内的字符串逐项处理；
//   - 疑似凭据键下的嵌套对象仍按对象自身字段名判定，避免把整个容器误当凭据。
//
// fn 返回（替换值，是否发生修改）。返回（序列化结果，是否有修改，error）；
// 空串直接返回；非法 JSON 或顶层不是对象时返回 error，由调用方决定兼容策略。
func TransformAuthConfigSecrets(raw string, fn func(value string) (string, bool)) (string, bool, error) {
	if raw == "" {
		return raw, false, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return raw, false, err
	}
	_, changed := transformAuthConfigNode(root, false, fn)
	out, err := json.Marshal(root)
	if err != nil {
		return raw, false, err
	}
	return string(out), changed, nil
}

func transformAuthConfigNode(node any, sensitive bool, fn func(string) (string, bool)) (any, bool) {
	switch v := node.(type) {
	case map[string]any:
		changed := false
		for k, val := range v {
			nv, ok := transformAuthConfigNode(val, IsSensitiveAuthConfigKey(k), fn)
			if ok {
				v[k] = nv
				changed = true
			}
		}
		return v, changed
	case []any:
		changed := false
		for i, val := range v {
			nv, ok := transformAuthConfigNode(val, sensitive, fn)
			if ok {
				v[i] = nv
				changed = true
			}
		}
		return v, changed
	case string:
		if sensitive {
			return fn(v)
		}
	}
	return node, false
}

// AuthConfigForResponse 返回可下发给客户端的 auth_config（已是解密后的明文 JSON）。
//
// 解析失败时返回 "{}" 而不是原文，避免把非 JSON 的历史脏值原样回显。
func AuthConfigForResponse(raw string) string {
	if raw == "" {
		return ""
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return "{}"
	}
	return raw
}

