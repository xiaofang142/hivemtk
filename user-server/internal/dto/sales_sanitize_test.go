package dto

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 上下文可能来自 service 缓存，出参必须返回副本且带上真实 key 与配置标志。
func TestSanitizeAgentContextForResponse_NilAndCopy(t *testing.T) {
	if got := SanitizeAgentContextForResponse(nil); got != nil {
		t.Fatal("nil 执行上下文必须返回 nil")
	}
	for _, key := range []string{"", "context-response-test-key"} {
		t.Run(key, func(t *testing.T) {
			original := &AgentContext{AgentID: 3, AgentCode: "response-test", Version: 5,
				LLMProviderConfig: LLMProviderConfig{APIKey: key, APIKeySet: key == "", Model: "test-model"},
			}
			before := *original
			got := SanitizeAgentContextForResponse(original)
			want := before
			want.LLMProviderConfig.APIKeySet = key != ""
			if got == original || !reflect.DeepEqual(got, &want) || !reflect.DeepEqual(original, &before) {
				t.Fatal("出参必须在副本上标注配置标志，原对象保持不变")
			}
			data, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			var provider map[string]any
			if err := json.Unmarshal(fields["llm_provider_config"], &provider); err != nil {
				t.Fatal(err)
			}
			if provider["api_key"] != key || provider["api_key_set"] != (key != "") {
				t.Fatal("上下文 JSON 必须输出真实 key 和准确的 api_key_set")
			}
		})
	}
}
