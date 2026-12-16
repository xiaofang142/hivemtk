package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/aiagent/llm"

	"github.com/gin-gonic/gin"
)

func TestPlatformProviderCatalogEndpointsReturnMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, []llm.PlatformInferenceProviderInfo{{
		ProviderName: "platform-embed",
		DisplayName:  "Platform Embed",
		Model:        "bge-large-zh-v1.5",
		Protocol:     "openai",
		Vendor:       "sensenova",
		Source:       "platform",
	}})
	llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	defer func() {
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, nil)
		llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, nil)
	}()

	router := gin.New()
	router.GET("/embedding-providers", GetEmbeddingPlatformProviders)
	router.GET("/rerank-providers", GetRerankPlatformProviders)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/embedding-providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("embedding status=%d body=%s", rec.Code, rec.Body.String())
	}
	var embeddingPayload struct {
		Code int                          `json:"code"`
		Data []map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &embeddingPayload); err != nil {
		t.Fatalf("decode embedding: %v", err)
	}
	if embeddingPayload.Code != 0 || len(embeddingPayload.Data) != 1 {
		t.Fatalf("embedding payload=%+v", embeddingPayload)
	}
	for _, key := range []string{"provider_name", "display_name", "model", "protocol", "vendor", "source"} {
		if _, ok := embeddingPayload.Data[0][key]; !ok {
			t.Fatalf("embedding metadata missing %s: %s", key, rec.Body.String())
		}
	}
	for _, forbidden := range []string{"api_key", "base_url"} {
		if _, ok := embeddingPayload.Data[0][forbidden]; ok {
			t.Fatalf("embedding metadata must not expose %s", forbidden)
		}
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rerank-providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("rerank status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rerankPayload struct {
		Code int               `json:"code"`
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rerankPayload); err != nil {
		t.Fatalf("decode rerank: %v", err)
	}
	if rerankPayload.Code != 0 || rerankPayload.Data == nil || len(rerankPayload.Data) != 0 {
		t.Fatalf("rerank payload=%+v body=%s", rerankPayload, rec.Body.String())
	}
}
