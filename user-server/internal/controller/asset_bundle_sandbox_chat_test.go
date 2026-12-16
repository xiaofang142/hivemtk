package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestAssetBundleControllerSandboxChatValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := NewAssetBundleController(service.NewAssetBundleService(nil, nil))
	engine := gin.New()
	engine.POST("/api/asset-bundle/sandbox-chat", controller.SandboxChat)

	cases := []struct {
		name string
		body string
	}{
		{name: "missing model", body: `{"messages":[{"role":"user","content":"你好"}]}`},
		{name: "blank model", body: `{"model":"   ","messages":[{"role":"user","content":"你好"}]}`},
		{name: "missing messages", body: `{"model":"deepseek-chat"}`},
		{name: "empty content", body: `{"model":"deepseek-chat","messages":[{"role":"user","content":""}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/asset-bundle/sandbox-chat", bytes.NewBufferString(tc.body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest && recorder.Code != http.StatusOK {
				t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
			}
			if recorder.Code != http.StatusBadRequest {
				var envelope map[string]any
				if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if code, _ := envelope["code"].(float64); code == 0 {
					t.Fatalf("validation should fail, got success envelope: %s", recorder.Body.String())
				}
			}
		})
	}
}
