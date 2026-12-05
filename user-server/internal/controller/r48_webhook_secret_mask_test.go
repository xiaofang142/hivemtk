package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
)

func newWebhookMaskRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	ctrl := NewGrowthController()
	r.GET("/api/webhook-subscriptions", ctrl.ListWebhookSubs)
	r.POST("/api/webhook-subscriptions", ctrl.CreateWebhookSub)
	return r
}

func TestListWebhookSubsMasksSecret(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WebhookSubscription{})
	if database == nil {
		t.Fatal("测试库不可达：脱敏结论无法判定")
	}
	db.SetTestDB(database)

	secret := "whsec_real_secret_value_2026"
	if err := database.Create(&model.WebhookSubscription{
		URL: "http://example.com/hook", Events: "customer.created", Secret: secret, Enabled: true,
	}).Error; err != nil {
		t.Fatalf("种子订阅落库失败：%v", err)
	}

	router := newWebhookMaskRouter(t)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/webhook-subscriptions", nil))

	body := w.Body.String()
	if strings.Contains(body, secret) {
		t.Errorf("列表响应里仍含明文 secret：%s", body)
	}
	if !strings.Contains(body, "****") {
		t.Errorf("列表响应里应出现掩码，实际：%s", body)
	}
}

func TestCreateWebhookSubStillReturnsSecret(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WebhookSubscription{})
	if database == nil {
		t.Fatal("测试库不可达")
	}
	db.SetTestDB(database)

	router := newWebhookMaskRouter(t)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/webhook-subscriptions",
		strings.NewReader(`{"url":"http://8.8.8.8/hook2","events":"customer.created"}`)))

	if w.Code != http.StatusOK {
		t.Fatalf("创建订阅响应异常：status=%d body=%s", w.Code, w.Body.String())
	}
	var createdResponse struct {
		Code int                       `json:"code"`
		Data model.WebhookSubscription `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createdResponse); err != nil {
		t.Fatalf("解析创建订阅响应失败：%v", err)
	}
	if createdResponse.Code != 0 {
		t.Fatalf("创建订阅业务响应异常：code=%d body=%s", createdResponse.Code, w.Body.String())
	}
	if !strings.HasPrefix(createdResponse.Data.Secret, "whsec_") || strings.Contains(createdResponse.Data.Secret, "****") {
		t.Fatalf("创建订阅响应应含未脱敏 secret，实际：%q", createdResponse.Data.Secret)
	}
	var got model.WebhookSubscription
	if err := database.First(&got).Error; err != nil {
		t.Fatalf("读回订阅失败：%v", err)
	}
	if got.Secret != createdResponse.Data.Secret {
		t.Errorf("创建响应与落库 secret 不一致：响应=%q 落库=%q", createdResponse.Data.Secret, got.Secret)
	}
}
