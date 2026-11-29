package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// F-S029-03 回归：Create/Update 与 GET 必须返回同一套掩码出参。
//
// 旧缺陷：GET/List 把 api_key/api_secret/access_token/refresh_token/config 打码，
// 但 Create/Update 原样回传 model.IntegrationAccount —— 每次保存凭据都把明文重新
// 送进浏览器内存、访问日志与 APM。断言口径是"响应 JSON 不含明文"，而不是只看
// 某个字段，因为漏掉任何一个字段（例如 refresh_token）都会重开这个洞。

func assertNoPlaintextSecret(t *testing.T, body, field, plaintext string) {
	t.Helper()
	if strings.Contains(body, plaintext) {
		t.Errorf("响应仍含明文 %s=%q：%s", field, plaintext, body)
	}
}

func TestIntegrationController_CreateAccount_MasksSecrets(t *testing.T) {
	database := setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts", ctrl.CreateAccount)

	const (
		apiKey    = "ak-live-0123456789abcdef"
		apiSecret = "sk-live-0123456789abcdef"
		serverKey = "erp-server-signing-key"
	)

	payload := map[string]any{
		"platform":     "taobao",
		"account_name": "masked-create",
		"api_key":      apiKey,
		"api_secret":   apiSecret,
		"config":       map[string]any{"server_key": serverKey, "shop_id": "1001"},
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, "/integration/accounts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("创建应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	respBody := w.Body.String()
	assertNoPlaintextSecret(t, respBody, "api_key", apiKey)
	assertNoPlaintextSecret(t, respBody, "api_secret", apiSecret)
	assertNoPlaintextSecret(t, respBody, "config.server_key", serverKey)
	if !strings.Contains(respBody, "****") {
		t.Errorf("创建响应应带掩码值：%s", respBody)
	}

	// 服务端仍必须保留真值：掩码只作用于出参。
	var stored model.IntegrationAccount
	if err := database.Where("account_name = ?", "masked-create").First(&stored).Error; err != nil {
		t.Fatalf("查询落库账号失败：%v", err)
	}
	if stored.APISecret != apiSecret || stored.APIKey != apiKey {
		t.Errorf("落库凭据被掩码污染：key=%q secret=%q", stored.APIKey, stored.APISecret)
	}
	if !strings.Contains(stored.Config, serverKey) {
		t.Errorf("落库 config 丢失真值：%s", stored.Config)
	}
}

func TestIntegrationController_UpdateAccount_MasksSecrets(t *testing.T) {
	database := setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.PUT("/integration/accounts/:id", ctrl.UpdateAccount)

	const (
		apiKey       = "ak-existing-0123456789abcdef"
		apiSecret    = "sk-existing-0123456789abcdef"
		accessToken  = "access-token-existing-value"
		refreshToken = "refresh-token-existing-value"
		serverKey    = "existing-server-signing-key"
	)
	account := &model.IntegrationAccount{
		Platform:     "taobao",
		AccountName:  "before-rename",
		APIKey:       apiKey,
		APISecret:    apiSecret,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Config:       `{"server_key":"` + serverKey + `"}`,
		Status:       1,
	}
	if err := database.Create(account).Error; err != nil {
		t.Fatalf("种入账号失败：%v", err)
	}

	// 只改名字：响应仍会带回整行，曾经因此把服务端保存的所有凭据明文吐回。
	body := []byte(`{"account_name":"after-rename"}`)
	req, _ := http.NewRequest(http.MethodPut, "/integration/accounts/"+strconv.FormatUint(uint64(account.ID), 10), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("更新应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	respBody := w.Body.String()
	assertNoPlaintextSecret(t, respBody, "api_key", apiKey)
	assertNoPlaintextSecret(t, respBody, "api_secret", apiSecret)
	assertNoPlaintextSecret(t, respBody, "access_token", accessToken)
	assertNoPlaintextSecret(t, respBody, "refresh_token", refreshToken)
	assertNoPlaintextSecret(t, respBody, "config.server_key", serverKey)

	var stored model.IntegrationAccount
	if err := database.First(&stored, account.ID).Error; err != nil {
		t.Fatalf("复查账号失败：%v", err)
	}
	if stored.AccountName != "after-rename" {
		t.Errorf("更新未生效：%q", stored.AccountName)
	}
	if stored.APISecret != apiSecret || stored.AccessToken != accessToken {
		t.Errorf("更新把落库凭据写坏：secret=%q access=%q", stored.APISecret, stored.AccessToken)
	}
}
