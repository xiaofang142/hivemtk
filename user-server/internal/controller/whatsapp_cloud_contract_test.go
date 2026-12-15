package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type mockWhatsAppResponse string

func (body mockWhatsAppResponse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

func TestWhatsAppCloudManagementContract(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WhatsAppCloudAccount{}, &model.MessageHub{}, &model.InboxConversation{})
	account := &model.WhatsAppCloudAccount{AccountName: "mock", PhoneNumberID: "1234", WhatsAppBusinessID: "5678", AccessToken: "mock-access", AppSecret: "mock-app", VerifyToken: "mock-verify", Status: 1, WebhookEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewWhatsAppCloudAccountRepositoryWithDB(database)
	controller := NewWhatsAppCloudAccountController(service.NewWhatsAppCloudService(repo), service.NewWhatsAppCloudIntegrationService(repo))
	router := gin.New()
	controller.RegisterRoutes(router.Group("/api"))
	path := fmt.Sprintf("/api/whatsapp-cloud/accounts/%d", account.ID)
	request := func(method, url, payload string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, url, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, req)
		return recorder
	}
	updated := request(http.MethodPut, path, `{"account_name":"changed","ai_agent_enabled":true}`)
	var result struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &result); err != nil || result.Data["account_name"] != "changed" {
		t.Fatalf("update failed status=%d err=%v", updated.Code, err)
	}
	for _, field := range []string{"access_token", "app_secret", "verify_token"} {
		if result.Data[field] != nil && result.Data[field] != "" {
			t.Errorf("unexpected credential in response field %s", field)
		}
	}
	var saved model.WhatsAppCloudAccount
	if err := database.First(&saved, account.ID).Error; err != nil || saved.AccessToken != account.AccessToken || saved.AppSecret != account.AppSecret || saved.VerifyToken != account.VerifyToken || !saved.WebhookEnabled || !saved.AIAgentEnabled {
		t.Fatalf("update did not preserve omitted account fields: %v", err)
	}
	previous := httpclient.Client
	t.Cleanup(func() { httpclient.Client = previous })
	httpclient.Client = &http.Client{Transport: mockWhatsAppResponse(`{"messages":[]}`)}
	const testPayload = `{"to_phone":"15550001001","content":"合成文本"}`
	unknown := request(http.MethodPost, path+"/test-send", testPayload)
	if unknown.Code != http.StatusBadGateway || !strings.Contains(unknown.Body.String(), "结果未知") {
		t.Errorf("missing receipt status=%d, expected unknown outcome", unknown.Code)
	}
	httpclient.Client = &http.Client{Transport: mockWhatsAppResponse(`{"messages":[{"id":"wamid.mock"}]}`)}
	accepted := request(http.MethodPost, path+"/test-send", testPayload)
	if accepted.Code != http.StatusOK || !strings.Contains(accepted.Body.String(), "已受理") {
		t.Errorf("valid receipt status=%d, expected provider acceptance", accepted.Code)
	}
}
