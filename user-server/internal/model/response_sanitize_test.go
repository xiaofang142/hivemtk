package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 脱敏必须返回副本，按原 key 是否存在输出标志，不能破坏运行时持有的凭据。
func TestSanitizeAIAgentForResponse_NilAndCopy(t *testing.T) {
	if got := SanitizeAIAgentForResponse(nil); got != nil {
		t.Fatal("nil 智能体必须返回 nil")
	}
	for _, key := range []string{"", "agent-response-test-key"} {
		t.Run(key, func(t *testing.T) {
			original := &AIAgent{ID: 7, Name: "脱敏测试", LLMProviderConfig: LLMProviderConfig{
				APIKey: key, APIKeySet: key == "", BaseURL: "https://llm.example.test", Model: "test-model",
			}}
			before := *original
			got := SanitizeAIAgentForResponse(original)
			want := before
			want.LLMProviderConfig.APIKey = ""
			want.LLMProviderConfig.APIKeySet = key != ""
			if got == original || !reflect.DeepEqual(got, &want) || !reflect.DeepEqual(original, &before) {
				t.Fatal("脱敏必须只修改副本的 key 与配置标志，原对象保持不变")
			}
			assertProviderResponseKeys(t, got, map[string]bool{"llm_provider_config": key != ""})
		})
	}
}

// RAG 三组 provider 均须脱敏，不能只保护一个控制器或某一种供应商配置。
func TestSanitizeRagProductForResponse_NilAndAllProviderCopies(t *testing.T) {
	if got := SanitizeRagProductForResponse(nil); got != nil {
		t.Fatal("nil RAG 产品必须返回 nil")
	}
	for _, tc := range []struct {
		name             string
		llm, emb, rerank string
	}{
		{name: "all_set", llm: "llm-test-key", emb: "embedding-test-key", rerank: "rerank-test-key"},
		{name: "all_empty"},
		{name: "mixed", emb: "embedding-test-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := &RagProduct{ID: "product-response-test", Name: "脱敏产品",
				LLMProviderConfig:       LLMProviderConfig{APIKey: tc.llm, APIKeySet: tc.llm == "", Model: "llm-model"},
				EmbeddingProviderConfig: EmbeddingProviderConfig{APIKey: tc.emb, APIKeySet: tc.emb == "", Dimension: 128},
				RerankProviderConfig:    RerankProviderConfig{APIKey: tc.rerank, APIKeySet: tc.rerank == "", Protocol: "openai"},
			}
			before := *original
			got := SanitizeRagProductForResponse(original)
			want := before
			want.LLMProviderConfig.APIKey, want.EmbeddingProviderConfig.APIKey, want.RerankProviderConfig.APIKey = "", "", ""
			want.LLMProviderConfig.APIKeySet = tc.llm != ""
			want.EmbeddingProviderConfig.APIKeySet = tc.emb != ""
			want.RerankProviderConfig.APIKeySet = tc.rerank != ""
			if got == original || !reflect.DeepEqual(got, &want) || !reflect.DeepEqual(original, &before) {
				t.Fatal("三组 provider 必须在副本上完整脱敏，原 key 和其他字段保持不变")
			}
			assertProviderResponseKeys(t, got, map[string]bool{
				"llm_provider_config": tc.llm != "", "embedding_provider_config": tc.emb != "", "rerank_provider_config": tc.rerank != "",
			})
		})
	}
}

// 列表保留顺序与 nil 项，不能回传原对象或改变空列表的既有 JSON 形状。
func TestSanitizeAIAgentsForResponse_NilAndCopies(t *testing.T) {
	if got := SanitizeAIAgentsForResponse(nil); got == nil || len(got) != 0 {
		t.Fatal("nil 入参列表须继续返回非 nil 空列表")
	}
	agent := &AIAgent{ID: 9, LLMProviderConfig: LLMProviderConfig{APIKey: "list-test-key"}}
	list := []*AIAgent{nil, agent}
	got := SanitizeAIAgentsForResponse(list)
	if len(got) != 2 || got[0] != nil || got[1] == nil || got[1] == agent || got[1].ID != agent.ID ||
		got[1].LLMProviderConfig.APIKey != "" || !got[1].LLMProviderConfig.APIKeySet ||
		list[1] != agent || agent.LLMProviderConfig.APIKey != "list-test-key" || agent.LLMProviderConfig.APIKeySet {
		t.Fatal("列表脱敏必须保留结构，且不能修改原元素或密钥")
	}
}

func assertProviderResponseKeys(t *testing.T, value any, expected map[string]bool) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	// 顶层还有标量字段，只投影 provider 配置，避免把字段类型混入断言。
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for field, wantSet := range expected {
		var provider map[string]any
		if err := json.Unmarshal(fields[field], &provider); err != nil {
			t.Fatalf("%s 必须输出 provider 配置: %v", field, err)
		}
		if provider["api_key"] != "" || provider["api_key_set"] != wantSet {
			t.Fatalf("%s 必须只输出空 key 和准确的 api_key_set", field)
		}
	}
}
