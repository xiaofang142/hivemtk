package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"

	"github.com/gin-gonic/gin"
)

func validateTestInferenceURL(raw string) error {
	if !strings.HasPrefix(raw, "https://") {
		return errors.New("base_url must use https")
	}
	return nil
}

func postEmbeddingUpdate(t *testing.T, body map[string]any, cur *llm.GlobalEmbeddingOverride) (int, *llm.GlobalEmbeddingOverride) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	router := gin.New()
	var saved *llm.GlobalEmbeddingOverride
	router.POST("/config", func(ctx *gin.Context) {
		updateEmbeddingConfigWith(ctx, cur, nil, func(override *llm.GlobalEmbeddingOverride, actorID uint) error {
			saved = override
			return nil
		}, validateTestInferenceURL)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec.Code, saved
}

func postRerankUpdate(t *testing.T, body map[string]any, cur *llm.GlobalRerankOverride) (int, *llm.GlobalRerankOverride) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	router := gin.New()
	var saved *llm.GlobalRerankOverride
	router.POST("/config", func(ctx *gin.Context) {
		updateRerankConfigWith(ctx, cur, nil, func(override *llm.GlobalRerankOverride, actorID uint) error {
			saved = override
			return nil
		}, validateTestInferenceURL)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec.Code, saved
}

func currentEmbeddingOverride() *llm.GlobalEmbeddingOverride {
	return &llm.GlobalEmbeddingOverride{
		Enabled:    true,
		BaseURL:    "https://old.example/v1",
		APIKey:     "top-old",
		Model:      "m-old",
		Protocol:   "openai",
		Dimensions: 1024,
		Accounts: []llm.EmbeddingProviderAccount{{
			BaseURL:    "https://old.example/v1",
			APIKey:     "account-old",
			Model:      "m-old",
			Protocol:   "openai",
			Dimensions: 1024,
			QPS:        3,
		}},
	}
}

func currentRerankOverride() *llm.GlobalRerankOverride {
	return &llm.GlobalRerankOverride{
		Enabled:  true,
		BaseURL:  "https://old.example/v1",
		APIKey:   "top-old",
		Model:    "m-old",
		Protocol: "openai",
		Accounts: []llm.RerankProviderAccount{{
			BaseURL:  "https://old.example/v1",
			APIKey:   "account-old",
			Model:    "m-old",
			Protocol: "openai",
			QPS:      3,
		}},
	}
}

func TestEmbeddingUpdateKeyInheritance(t *testing.T) {
	t.Run("same endpoint preserves top and account key", func(t *testing.T) {
		code, saved := postEmbeddingUpdate(t, map[string]any{
			"enabled":    true,
			"base_url":   "https://old.example/v1",
			"model":      "m-old",
			"protocol":   "openai",
			"dimensions": 1024,
			"accounts":   []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "openai", "dimensions": 1024, "qps": 2}},
		}, currentEmbeddingOverride())
		if code != http.StatusOK || saved == nil {
			t.Fatalf("code=%d saved=%v", code, saved)
		}
		if saved.APIKey != "top-old" || len(saved.Accounts) != 1 || saved.Accounts[0].APIKey != "account-old" || saved.Accounts[0].QPS != 2 {
			t.Fatalf("unexpected saved override: %+v", saved)
		}
	})

	t.Run("changed endpoint clears omitted key", func(t *testing.T) {
		code, saved := postEmbeddingUpdate(t, map[string]any{
			"enabled":    true,
			"base_url":   "https://new.example/v1",
			"model":      "m-new",
			"protocol":   "openai",
			"dimensions": 1024,
			"accounts":   []map[string]any{{"base_url": "https://new.example/v1", "model": "m-new", "protocol": "openai", "dimensions": 1024}},
		}, currentEmbeddingOverride())
		if code != http.StatusOK || saved == nil {
			t.Fatalf("code=%d saved=%v", code, saved)
		}
		if saved.APIKey != "" || len(saved.Accounts) != 1 || saved.Accounts[0].APIKey != "" {
			t.Fatalf("old key leaked to new endpoint: %+v", saved)
		}
	})

	t.Run("new account does not inherit old top key", func(t *testing.T) {
		code, saved := postEmbeddingUpdate(t, map[string]any{
			"enabled":    true,
			"base_url":   "https://new.example/v1",
			"model":      "m-new",
			"protocol":   "openai",
			"dimensions": 1024,
			"accounts": []map[string]any{
				{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "openai", "dimensions": 1024},
				{"base_url": "https://new.example/v1", "model": "m-new", "protocol": "openai", "dimensions": 1024},
			},
		}, currentEmbeddingOverride())
		if code != http.StatusOK || saved == nil || len(saved.Accounts) != 2 {
			t.Fatalf("code=%d saved=%v", code, saved)
		}
		if saved.Accounts[0].APIKey != "account-old" || saved.Accounts[1].APIKey != "" || saved.APIKey != "" {
			t.Fatalf("unexpected key merge: %+v", saved)
		}
	})

	t.Run("explicit account key overrides and is not duplicated", func(t *testing.T) {
		code, saved := postEmbeddingUpdate(t, map[string]any{
			"enabled":    true,
			"base_url":   "https://old.example/v1",
			"model":      "m-old",
			"protocol":   "openai",
			"dimensions": 1024,
			"accounts": []map[string]any{
				{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "openai", "dimensions": 1024, "api_key": "explicit-key"},
				{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "openai", "dimensions": 1024},
			},
		}, currentEmbeddingOverride())
		if code != http.StatusOK || saved == nil || len(saved.Accounts) != 2 {
			t.Fatalf("code=%d saved=%v", code, saved)
		}
		if saved.Accounts[0].APIKey != "explicit-key" || saved.Accounts[1].APIKey != "account-old" {
			t.Fatalf("unexpected key merge: %+v", saved.Accounts)
		}
	})
}

func TestEmbeddingUpdateValidation(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
	}{
		{
			name: "account missing base_url",
			body: map[string]any{"enabled": true, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"model": "m-old"}}},
		},
		{
			name: "account invalid protocol",
			body: map[string]any{"enabled": true, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "anthropic"}}},
		},
		{
			name: "account invalid dimensions",
			body: map[string]any{"enabled": true, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "dimensions": 512}}},
		},
		{
			name: "account invalid url",
			body: map[string]any{"enabled": true, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "http://old.example/v1", "model": "m-old"}}},
		},
		{
			name: "disabled still validates account",
			body: map[string]any{"enabled": false, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "anthropic"}}},
		},
		{
			name: "platform requires provider and model even disabled",
			body: map[string]any{"enabled": false, "source": "platform"},
		},
		{
			name: "platform rejects unknown catalog entry",
			body: map[string]any{"enabled": true, "source": "platform", "provider_name": "not-in-catalog", "model": "not-in-catalog"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, saved := postEmbeddingUpdate(t, tc.body, currentEmbeddingOverride())
			if code != http.StatusBadRequest || saved != nil {
				t.Fatalf("code=%d saved=%v", code, saved)
			}
		})
	}
}

func TestEmbeddingUpdateAcceptsValidPlatformCatalog(t *testing.T) {
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, []llm.PlatformInferenceProviderInfo{{
		ProviderName: "platform-embed",
		Model:        "platform-embed-model",
		Protocol:     "openai",
	}})
	t.Cleanup(func() {
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, nil)
	})
	code, saved := postEmbeddingUpdate(t, map[string]any{
		"enabled":       false,
		"source":        "platform",
		"provider_name": "platform-embed",
		"model":         "platform-embed-model",
	}, currentEmbeddingOverride())
	if code != http.StatusOK || saved == nil {
		t.Fatalf("code=%d saved=%v", code, saved)
	}
	if saved.Source != "platform" || saved.ProviderName != "platform-embed" || saved.APIKey != "" || saved.Accounts != nil || saved.BaseURL != "" {
		t.Fatalf("unexpected platform override: %+v", saved)
	}
}

func TestRerankUpdateKeyInheritanceAndValidation(t *testing.T) {
	code, saved := postRerankUpdate(t, map[string]any{
		"enabled":  true,
		"base_url": "https://old.example/v1",
		"model":    "m-old",
		"protocol": "openai",
		"accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "openai", "qps": 2}},
	}, currentRerankOverride())
	if code != http.StatusOK || saved == nil {
		t.Fatalf("code=%d saved=%v", code, saved)
	}
	if saved.APIKey != "top-old" || len(saved.Accounts) != 1 || saved.Accounts[0].APIKey != "account-old" || saved.Accounts[0].QPS != 2 {
		t.Fatalf("unexpected saved override: %+v", saved)
	}

	code, saved = postRerankUpdate(t, map[string]any{
		"enabled":  true,
		"base_url": "https://new.example/v1",
		"model":    "m-new",
		"protocol": "openai",
		"accounts": []map[string]any{{"base_url": "https://new.example/v1", "model": "m-new", "protocol": "openai"}},
	}, currentRerankOverride())
	if code != http.StatusOK || saved == nil {
		t.Fatalf("code=%d saved=%v", code, saved)
	}
	if saved.APIKey != "" || saved.Accounts[0].APIKey != "" {
		t.Fatalf("old key leaked to new endpoint: %+v", saved)
	}

	invalidBodies := []map[string]any{
		{"enabled": true, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "https://old.example/v1"}}},
		{"enabled": false, "base_url": "https://old.example/v1", "model": "m-old", "accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "protocol": "unknown"}}},
		{"enabled": false, "source": "platform"},
	}
	for _, body := range invalidBodies {
		code, saved := postRerankUpdate(t, body, currentRerankOverride())
		if code != http.StatusBadRequest || saved != nil {
			t.Fatalf("body=%v code=%d saved=%v", body, code, saved)
		}
	}
}

func TestRerankUpdateAcceptsValidPlatformCatalog(t *testing.T) {
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, []llm.PlatformInferenceProviderInfo{{
		ProviderName: "platform-rerank",
		Model:        "platform-rerank-model",
		Protocol:     "openai",
	}})
	t.Cleanup(func() {
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	})
	code, saved := postRerankUpdate(t, map[string]any{
		"enabled":       true,
		"source":        "platform",
		"provider_name": "platform-rerank",
		"model":         "platform-rerank-model",
	}, currentRerankOverride())
	if code != http.StatusOK || saved == nil {
		t.Fatalf("code=%d saved=%v", code, saved)
	}
	if saved.Source != "platform" || saved.ProviderName != "platform-rerank" || saved.APIKey != "" || saved.Accounts != nil || saved.BaseURL != "" {
		t.Fatalf("unexpected platform override: %+v", saved)
	}
}

func postLLMConfigUpdate(t *testing.T, cur *llm.GlobalLLMOverride, body map[string]any) (int, *llm.GlobalLLMOverride) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	curRaw, err := json.Marshal(cur)
	if err != nil {
		t.Fatalf("marshal current: %v", err)
	}
	stored := string(curRaw)
	llm.SetLLMOverrideProvider(func(context.Context) string { return stored })
	llm.SetLLMOverrideWriter(func(_ context.Context, raw string, actorID uint) error {
		stored = raw
		return nil
	})
	t.Cleanup(func() {
		llm.SetLLMOverrideProvider(nil)
		llm.SetLLMOverrideWriter(nil)
	})
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	router := gin.New()
	router.POST("/config", UpdateLLMConfig)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}
	return rec.Code, llm.GetGlobalLLMOverride()
}

func TestLLMConfigUpdateKeyInheritance(t *testing.T) {
	cur := &llm.GlobalLLMOverride{
		Enabled:  true,
		BaseURL:  "https://old.example/v1",
		APIKey:   "top-old",
		Model:    "m-old",
		APIType:  "openai",
		Accounts: []llm.LLMProviderAccount{{BaseURL: "https://old.example/v1", APIKey: "account-old", Model: "m-old", APIType: "openai"}},
	}
	code, updated := postLLMConfigUpdate(t, cur, map[string]any{
		"enabled":  true,
		"base_url": "https://new.example/v1",
		"model":    "m-new",
		"api_type": "openai",
		"accounts": []map[string]any{{"base_url": "https://new.example/v1", "model": "m-new", "api_type": "openai"}},
	})
	if code != http.StatusOK || updated == nil {
		t.Fatalf("code=%d updated=%v", code, updated)
	}
	if updated.APIKey != "" || len(updated.Accounts) != 1 || updated.Accounts[0].APIKey != "" {
		t.Fatalf("old key leaked to new endpoint: %+v", updated)
	}

	code, updated = postLLMConfigUpdate(t, cur, map[string]any{
		"enabled":  true,
		"base_url": "https://old.example/v1",
		"model":    "m-old",
		"api_type": "openai",
		"accounts": []map[string]any{{"base_url": "https://old.example/v1", "model": "m-old", "api_type": "openai"}},
	})
	if code != http.StatusOK || updated == nil {
		t.Fatalf("code=%d updated=%v", code, updated)
	}
	if updated.APIKey != "top-old" || len(updated.Accounts) != 1 || updated.Accounts[0].APIKey != "account-old" {
		t.Fatalf("same endpoint should preserve keys: %+v", updated)
	}
}

func TestInferenceKeyHelperUnit(t *testing.T) {
	if got := inheritTopLevelInferenceKey("", "", "", "https://old.example/v1", "m-old", "top-old"); got != "top-old" {
		t.Fatalf("toggle-only update should preserve key, got %q", got)
	}
	if got := inheritTopLevelInferenceKey("", "https://new.example/v1", "m-new", "https://old.example/v1", "m-old", "top-old"); got != "" {
		t.Fatalf("changed endpoint should not inherit key, got %q", got)
	}
	keys := preserveInferenceAccountKeys(
		[]string{"https://api.example/v1", "https://api.example/v1", "https://api2.example/v1"},
		[]string{"m1", "m1", "m2"},
		[]string{"", "", ""},
		[]inferenceEndpointAccount{{baseURL: "https://api.example/v1", model: "m1", apiKey: "old-key"}},
	)
	if keys[0] != "old-key" || keys[1] != "" || keys[2] != "" {
		t.Fatalf("unexpected keys: %+v", keys)
	}
}
