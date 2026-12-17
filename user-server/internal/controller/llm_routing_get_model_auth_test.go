package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestGetModelIncludeAPIKeyRequiresAdminRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	const providerName = "merchant-test"
	const modelName = "merchant-model"
	const secret = "sk-test-" + "get-model-secret"
	dispatcher.AddProvider(llm.ProviderConfig{
		Name:    providerName,
		Model:   modelName,
		BaseURL: "https://api.example.com/v1",
		APIKey:  secret,
		Enabled: true,
		Source:  "self",
	})
	routingService := service.NewLLMRoutingService(dispatcher, nil)
	routingController := NewLLMRoutingController(routingService)
	router := gin.New()
	router.GET("/models/:name", func(ctx *gin.Context) {
		ctx.Set("role", ctx.GetHeader("X-Test-Role"))
		routingController.GetModel(ctx)
	})

	request := func(role, target string) (int, string) {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("X-Test-Role", role)
		router.ServeHTTP(recorder, req)
		return recorder.Code, recorder.Body.String()
	}

	status, body := request("staff", "/models/"+providerName+"?include_api_key=1")
	if status != http.StatusForbidden {
		t.Fatalf("staff include_api_key status=%d body=%s", status, body)
	}
	if strings.Contains(body, secret) {
		t.Fatalf("staff include_api_key response leaked secret")
	}

	status, body = request("staff", "/models/"+providerName)
	if status != http.StatusOK {
		t.Fatalf("staff default status=%d body=%s", status, body)
	}
	if strings.Contains(body, secret) {
		t.Fatalf("staff default response leaked secret")
	}
	var sanitized struct {
		Data service.LLMProviderInfo `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &sanitized); err != nil {
		t.Fatalf("decode sanitized response: %v", err)
	}
	if sanitized.Data.Name != providerName {
		t.Fatalf("sanitized name=%q", sanitized.Data.Name)
	}
	if sanitized.Data.APIKey != "" {
		t.Fatalf("sanitized response returned api_key")
	}
	if !sanitized.Data.APIKeySet {
		t.Fatalf("sanitized response should report api_key_set")
	}

	status, body = request("admin", "/models/"+providerName+"?include_api_key=1")
	if status != http.StatusOK {
		t.Fatalf("admin include_api_key status=%d body=%s", status, body)
	}
	var revealed struct {
		Data service.LLMProviderInfo `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &revealed); err != nil {
		t.Fatalf("decode revealed response: %v", err)
	}
	if revealed.Data.APIKey != secret {
		t.Fatalf("admin include_api_key did not return saved key")
	}

	status, body = request("admin", "/models/"+providerName)
	if status != http.StatusOK {
		t.Fatalf("admin default status=%d body=%s", status, body)
	}
	if strings.Contains(body, secret) {
		t.Fatalf("admin default response leaked secret")
	}
}
