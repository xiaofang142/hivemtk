package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/aiagent/llm"

	"github.com/gin-gonic/gin"
)

func TestEmbeddingConfigKeyRevealRequiresExplicitQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &llm.GlobalEmbeddingOverride{
		Enabled: true,
		BaseURL: "https://embed.example.com/v1",
		APIKey:  "sk-embed-top",
		Model:   "bge-large",
		Accounts: []llm.EmbeddingProviderAccount{{
			BaseURL: "https://embed.example.com/v1",
			APIKey:  "sk-embed-account",
			Model:   "bge-large",
		}},
	}
	router := gin.New()
	router.GET("/config", func(ctx *gin.Context) { respondEmbeddingConfig(ctx, cfg) })

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var sanitized struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sanitized); err != nil {
		t.Fatalf("decode sanitized: %v", err)
	}
	if _, ok := sanitized.Data["api_key"]; ok {
		t.Fatalf("default response leaked top-level api_key: %s", rec.Body.String())
	}
	var accounts []map[string]json.RawMessage
	if err := json.Unmarshal(sanitized.Data["accounts"], &accounts); err != nil {
		t.Fatalf("decode accounts: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("accounts=%d", len(accounts))
	}
	if _, ok := accounts[0]["api_key"]; ok {
		t.Fatalf("default response leaked account api_key: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config?include_api_key=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var revealed struct {
		Data struct {
			APIKey   string `json:"api_key"`
			Accounts []struct {
				APIKey string `json:"api_key"`
			} `json:"accounts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &revealed); err != nil {
		t.Fatalf("decode revealed: %v", err)
	}
	if revealed.Data.APIKey != "sk-embed-top" || len(revealed.Data.Accounts) != 1 || revealed.Data.Accounts[0].APIKey != "sk-embed-account" {
		t.Fatalf("revealed key mismatch: %+v", revealed.Data)
	}
}

func TestRerankConfigKeyRevealRequiresExplicitQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &llm.GlobalRerankOverride{
		Enabled: true,
		BaseURL: "https://rerank.example.com/v1",
		APIKey:  "sk-rerank-top",
		Model:   "bge-reranker",
		Accounts: []llm.RerankProviderAccount{{
			BaseURL: "https://rerank.example.com/v1",
			APIKey:  "sk-rerank-account",
			Model:   "bge-reranker",
		}},
	}
	router := gin.New()
	router.GET("/config", func(ctx *gin.Context) { respondRerankConfig(ctx, cfg) })

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var sanitized struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sanitized); err != nil {
		t.Fatalf("decode sanitized: %v", err)
	}
	if _, ok := sanitized.Data["api_key"]; ok {
		t.Fatalf("default response leaked top-level api_key: %s", rec.Body.String())
	}
	var accounts []map[string]json.RawMessage
	if err := json.Unmarshal(sanitized.Data["accounts"], &accounts); err != nil {
		t.Fatalf("decode accounts: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("accounts=%d", len(accounts))
	}
	if _, ok := accounts[0]["api_key"]; ok {
		t.Fatalf("default response leaked account api_key: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config?include_api_key=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var revealed struct {
		Data struct {
			APIKey   string `json:"api_key"`
			Accounts []struct {
				APIKey string `json:"api_key"`
			} `json:"accounts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &revealed); err != nil {
		t.Fatalf("decode revealed: %v", err)
	}
	if revealed.Data.APIKey != "sk-rerank-top" || len(revealed.Data.Accounts) != 1 || revealed.Data.Accounts[0].APIKey != "sk-rerank-account" {
		t.Fatalf("revealed key mismatch: %+v", revealed.Data)
	}
}
