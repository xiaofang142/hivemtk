package controller

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type adapterTestEnv struct {
	db      *gorm.DB
	router  *gin.Engine
	cleanup func()
}

func setupAdapterAccountControllerTest(t *testing.T) *adapterTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database := testutil.NewTestDB(t,
		&model.AdapterAccount{},
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
		&model.TenantNotifySender{},
		&model.EmployeeNotifyPreference{},
	)
	for _, group := range []*model.ChannelGroup{
		{Code: "feishu", Name: "飞书", Enabled: true},
		{Code: "wecom", Name: "企业微信", Enabled: true},
		{Code: "wecomcs", Name: "微信客服", Enabled: true},
		{Code: "telegram", Name: "Telegram", Enabled: true},
	} {
		if err := database.Create(group).Error; err != nil {
			t.Fatalf("seed channel group: %v", err)
		}
	}
	db.SetTestDB(database)
	previousEdition := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	svc := service.NewAdapterAccountServiceWithRepositories(
		map[string]*repository.AdapterAccountRepository{
			"feishu":   repository.NewAdapterAccountRepositoryWithDB("feishu", database),
			"wecom":    repository.NewAdapterAccountRepositoryWithDB("wecom", database),
			"wecomcs":  repository.NewAdapterAccountRepositoryWithDB("wecomcs", database),
			"telegram": repository.NewAdapterAccountRepositoryWithDB("telegram", database),
		},
		service.NewPlatformAccountLinkerWithDeps(
			repository.NewChannelAccountRepositoryWithDB(database),
			repository.NewPlatformChannelAccountRepositoryWithDB(database),
			service.NewChannelIdentifyServiceWithRepos(repository.NewChannelAccountRepositoryWithDB(database)),
		),
		service.NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(database), nil),
	)
	ctrl := NewAdapterAccountController(svc)
	engine := gin.New()
	api := engine.Group("/api", func(ctx *gin.Context) {
		role := ctx.GetHeader("X-Test-Role")
		if role == "" {
			role = "admin"
		}
		ctx.Set("role", role)
		ctx.Set("user_id", uint(99))
		tenantID := uint(7)
		if raw := ctx.GetHeader("X-Test-Tenant"); raw != "" {
			fmt.Sscanf(raw, "%d", &tenantID)
		}
		requestCtx := tenant.WithTenantID(ctx.Request.Context(), tenantID)
		if tenantID == 0 {
			requestCtx = ctx.Request.Context()
		}
		requestCtx = edition.WithContext(requestCtx, edition.TypeCustom)
		ctx.Request = ctx.Request.WithContext(requestCtx)
		ctx.Next()
	}, middleware.AdminAuthMiddleware())
	ctrl.RegisterRoutes(api)
	cleanup := func() {
		edition.SetCurrent(previousEdition)
		db.SetTestDB(nil)
	}
	return &adapterTestEnv{db: database, router: engine, cleanup: cleanup}
}

func (e *adapterTestEnv) call(t *testing.T, method, path, body, tenantID, role string) (int, string) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("X-Test-Tenant", tenantID)
	request.Header.Set("X-Test-Role", role)
	recorder := httptest.NewRecorder()
	e.router.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

func decodeAdapterData(t *testing.T, body string) map[string]any {
	t.Helper()
	var response struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatalf("invalid response json: %v body=%s", err, body)
	}
	return response.Data
}

func decodeAdapterList(t *testing.T, body string) ([]any, float64) {
	t.Helper()
	var response struct {
		Data struct {
			List  []any   `json:"list"`
			Total float64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatalf("invalid list json: %v body=%s", err, body)
	}
	return response.Data.List, response.Data.Total
}

func TestAdapterAccountControllerFeishuLifecycleAndIsolation(t *testing.T) {
	env := setupAdapterAccountControllerTest(t)
	defer env.cleanup()

	create := `{"group_code":"feishu","account_name":"飞书应用","app_id":"cli_app_1","app_secret":"feishu-secret","verification_token":"verify-token","encrypt_key":"encrypt-key","webhook_enabled":true,"ai_agent_enabled":true}`
	code, body := env.call(t, http.MethodPost, "/api/adapter-accounts", create, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("create feishu status=%d body=%s", code, body)
	}
	for _, secret := range []string{"feishu-secret", "verify-token", "encrypt-key"} {
		if strings.Contains(body, secret) {
			t.Fatalf("create response leaked secret %q body=%s", secret, body)
		}
	}
	data := decodeAdapterData(t, body)
	id := uint(data["id"].(float64))
	if id == 0 || data["group_code"] != "feishu" || data["app_id"] != "cli_app_1" || data["app_secret_masked"] != "****cret" || data["channel_account_id"].(float64) == 0 || data["identify_code"] == "" {
		t.Fatalf("unexpected create response: %v", data)
	}
	callbackPath, _ := data["callback_path"].(string)
	if !strings.Contains(callbackPath, fmt.Sprintf("/api/webhook/feishu/%d?identify_code=", id)) {
		t.Fatalf("callback_path missing identify code: %v", data)
	}
	var stored model.AdapterAccount
	if err := env.db.Where("group_code = ? AND id = ?", "feishu", id).First(&stored).Error; err != nil || stored.TenantID != 7 || stored.AppSecret != "feishu-secret" || stored.VerificationToken != "verify-token" {
		t.Fatalf("stored feishu account wrong: %+v err=%v", stored, err)
	}
	var mapping model.PlatformChannelAccount
	if err := env.db.Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", 7, "feishu", id).First(&mapping).Error; err != nil || mapping.ChannelAccountID == 0 {
		t.Fatalf("missing platform mapping: %+v err=%v", mapping, err)
	}
	var linked model.ChannelAccount
	if err := env.db.First(&linked, mapping.ChannelAccountID).Error; err != nil || linked.TenantID != 7 || linked.IdentifyCode == "" {
		t.Fatalf("linked channel account wrong: %+v err=%v", linked, err)
	}

	code, body = env.call(t, http.MethodGet, "/api/adapter-accounts?group_code=feishu&keyword=cli_app_1", "", "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	list, total := decodeAdapterList(t, body)
	if total != 1 || len(list) != 1 || strings.Contains(body, "feishu-secret") {
		t.Fatalf("list response wrong total=%v list=%v body=%s", total, list, body)
	}
	code, body = env.call(t, http.MethodGet, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), "", "7", "admin")
	if code != http.StatusOK || !strings.Contains(body, linked.IdentifyCode) || strings.Contains(body, "feishu-secret") {
		t.Fatalf("detail status=%d body=%s", code, body)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), `{"account_name":"飞书应用改名","app_id":"cli_app_1","app_secret":"","verification_token":"","encrypt_key":"****-key","webhook_enabled":false,"ai_agent_enabled":false,"status":0}`, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", code, body)
	}
	stored = model.AdapterAccount{}
	if err := env.db.Where("group_code = ? AND id = ?", "feishu", id).First(&stored).Error; err != nil || stored.AccountName != "飞书应用改名" || stored.AppSecret != "feishu-secret" || stored.VerificationToken != "verify-token" || stored.EncryptKey != "encrypt-key" || stored.Status != 0 {
		t.Fatalf("blank credentials should be preserved: %+v err=%v", stored, err)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), `{"app_id":"different","app_secret":"new-secret","status":1}`, "7", "admin")
	if code != http.StatusBadRequest {
		t.Fatalf("changing app_id should fail status=%d body=%s", code, body)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), `{"app_secret":"new-secret","status":1}`, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("update secret status=%d body=%s", code, body)
	}
	stored = model.AdapterAccount{}
	if err := env.db.Where("group_code = ? AND id = ?", "feishu", id).First(&stored).Error; err != nil || stored.AppSecret != "new-secret" || stored.Status != 1 {
		t.Fatalf("new secret not stored: %+v err=%v", stored, err)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d/status", id), `{"status":0}`, "7", "admin")
	if code != http.StatusOK || decodeAdapterData(t, body)["status"].(float64) != 0 {
		t.Fatalf("set status failed status=%d body=%s", code, body)
	}
	code, _ = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d/status", id), `{"status":2}`, "7", "admin")
	if code != http.StatusBadRequest {
		t.Fatalf("invalid status should be 400 got %d", code)
	}

	code, body = env.call(t, http.MethodGet, "/api/adapter-accounts?group_code=feishu", "", "8", "admin")
	if code != http.StatusOK || func() float64 { _, total := decodeAdapterList(t, body); return total }() != 0 {
		t.Fatalf("tenant 8 should not see tenant 7 accounts: %d %s", code, body)
	}
	if code, _ = env.call(t, http.MethodGet, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), "", "8", "admin"); code != http.StatusNotFound {
		t.Fatalf("tenant 8 get should 404 got %d", code)
	}
	if code, _ = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), `{"account_name":"越权"}`, "8", "admin"); code != http.StatusNotFound {
		t.Fatalf("tenant 8 update should 404 got %d", code)
	}
	if code, _ = env.call(t, http.MethodDelete, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), "", "8", "admin"); code != http.StatusNotFound {
		t.Fatalf("tenant 8 delete should 404 got %d", code)
	}

	if code, _ = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/feishu/%d/test-send", id), `{}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("test send without params should 400 got %d", code)
	}
	if code, body = env.call(t, http.MethodDelete, fmt.Sprintf("/api/adapter-accounts/feishu/%d", id), "", "7", "admin"); code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", code, body)
	}
	var count int64
	if err := env.db.Model(&model.AdapterAccount{}).Where("group_code = ? AND id = ?", "feishu", id).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("account should be deleted count=%d err=%v", count, err)
	}
	if err := env.db.Model(&model.PlatformChannelAccount{}).Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", 7, "feishu", id).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("mapping should be removed count=%d err=%v", count, err)
	}
	linked = model.ChannelAccount{}
	if err := env.db.First(&linked, mapping.ChannelAccountID).Error; err != nil || linked.Status != 0 {
		t.Fatalf("linked channel account should be disabled after delete: %+v err=%v", linked, err)
	}
}

func TestAdapterAccountControllerWeComLifecycleAndRefresh(t *testing.T) {
	env := setupAdapterAccountControllerTest(t)
	defer env.cleanup()
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("w", 32)))
	create := fmt.Sprintf(`{"group_code":"wecom","account_name":"企微应用","corp_id":"ww-corp","agent_id":1000002,"corp_secret":"corp-secret","agent_secret":"agent-secret","callback_token":"callback-token","encoding_aes_key":%q,"webhook_enabled":true,"ai_agent_enabled":true}`, key)
	if code, body := env.call(t, http.MethodPost, "/api/adapter-accounts", `{"group_code":"wecom","account_name":"缺字段","corp_id":"ww"}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid wecom create should 400 got %d body=%s", code, body)
	}
	if code, body := env.call(t, http.MethodPost, "/api/adapter-accounts", strings.Replace(create, key, "bad-key", 1), "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid aes key should 400 got %d body=%s", code, body)
	}
	code, body := env.call(t, http.MethodPost, "/api/adapter-accounts", create, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("create wecom status=%d body=%s", code, body)
	}
	for _, secret := range []string{"corp-secret", "agent-secret", "callback-token", key} {
		if strings.Contains(body, secret) {
			t.Fatalf("wecom response leaked %q body=%s", secret, body)
		}
	}
	data := decodeAdapterData(t, body)
	id := uint(data["id"].(float64))
	if data["group_code"] != "wecom" || data["account_name"] != "企微应用" || data["corp_id"] != "ww-corp" || data["channel_account_id"].(float64) == 0 || data["corp_secret_masked"] == "" || data["encoding_aes_key_masked"] == "" {
		t.Fatalf("unexpected wecom create response: %v", data)
	}
	update := fmt.Sprintf(`{"account_name":"企微应用改名","corp_id":"ww-corp","agent_id":1000002,"corp_secret":"","agent_secret":"****cret","callback_token":"","encoding_aes_key":%q,"webhook_enabled":true,"ai_agent_enabled":false,"status":1}`, "****")
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/wecom/%d", id), update, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("update wecom status=%d body=%s", code, body)
	}
	var stored model.AdapterAccount
	if err := env.db.Where("group_code = ? AND id = ?", "wecom", id).First(&stored).Error; err != nil || stored.AccountName != "企微应用改名" || stored.CorpSecret != "corp-secret" || stored.AgentSecret != "agent-secret" || stored.CallbackToken != "callback-token" || stored.EncodingAESKey != key {
		t.Fatalf("wecom blank/masked update changed secrets: %+v err=%v", stored, err)
	}
	if code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/wecom/%d", id), fmt.Sprintf(`{"corp_id":"ww-other","agent_id":1000002,"agent_secret":"agent-secret","webhook_enabled":true,"encoding_aes_key":%q,"callback_token":"callback-token"}`, key), "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("changing linked corp_id should 400 got %d body=%s", code, body)
	}
	if err := env.db.Model(&model.AdapterAccount{}).Where("group_code = ? AND id = ?", "wecom", id).Update("token_expires", time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	previousClient := httpclient.Client
	httpclient.Client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "qyapi.weixin.qq.com" || request.URL.Path != "/cgi-bin/gettoken" {
			return nil, fmt.Errorf("unexpected request %s%s", request.URL.Host, request.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0,"access_token":"wecom-new-access","expires_in":7200}`))}, nil
	})}
	t.Cleanup(func() { httpclient.Client = previousClient })
	code, body = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/wecom/%d/refresh-token", id), `{}`, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("refresh wecom status=%d body=%s", code, body)
	}
	if strings.Contains(body, "wecom-new-access") {
		t.Fatalf("refresh response leaked access token: %s", body)
	}
	if err := env.db.Where("group_code = ? AND id = ?", "wecom", id).First(&stored).Error; err != nil || stored.AccessToken != "wecom-new-access" {
		t.Fatalf("wecom token not refreshed: %+v err=%v", stored, err)
	}
	if code, _ = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/wecom/%d/test-send", id), `{}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("wecom test-send missing params should 400 got %d", code)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func TestAdapterAccountControllerWeComCSLifecycle(t *testing.T) {
	env := setupAdapterAccountControllerTest(t)
	defer env.cleanup()
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"cs-token","expires_in":7200}`)
		case "/cgi-bin/kf/account/list":
			fmt.Fprint(w, `{"errcode":0,"account_list":[{"open_kfid":"wk-1","name":"售后"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	service.SetWeComCSAccountClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	t.Cleanup(func() { service.SetWeComCSAccountClientFactoryForTest(nil) })
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("c", 32)))
	create := fmt.Sprintf(`{"group_code":"wecomcs","account_name":"客服应用","corp_id":"ww-cs","secret":"cs-secret","open_kfid":"wk-1","token":"cs-callback","aes_key":%q,"ai_agent_enabled":true}`, key)
	if code, _ := env.call(t, http.MethodPost, "/api/adapter-accounts", `{"group_code":"wecomcs","account_name":"客服应用"}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid wecomcs create should 400 got %d", code)
	}
	code, body := env.call(t, http.MethodPost, "/api/adapter-accounts", create, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("create wecomcs status=%d body=%s", code, body)
	}
	for _, secret := range []string{"cs-secret", "cs-callback", key} {
		if strings.Contains(body, secret) {
			t.Fatalf("wecomcs response leaked %q body=%s", secret, body)
		}
	}
	data := decodeAdapterData(t, body)
	id := uint(data["id"].(float64))
	if data["group_code"] != "wecomcs" || data["open_kfid"] != "wk-1" || data["channel_account_id"].(float64) == 0 || data["secret_masked"] == "" || data["token_masked"] == "" || data["aes_key_masked"] == "" {
		t.Fatalf("unexpected wecomcs create response: %v", data)
	}
	if code, body = env.call(t, http.MethodPost, "/api/adapter-accounts", create, "7", "admin"); code != http.StatusConflict {
		t.Fatalf("duplicate wecomcs should 409 got %d body=%s", code, body)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/wecomcs/%d", id), `{"account_name":"客服改名","secret":"","token":"","aes_key":"","ai_agent_enabled":false,"status":0}`, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("update wecomcs status=%d body=%s", code, body)
	}
	var stored model.AdapterAccount
	if err := env.db.Where("group_code = ? AND id = ?", "wecomcs", id).First(&stored).Error; err != nil || stored.AccountName != "客服改名" || stored.Secret != "cs-secret" || stored.Token != "cs-callback" || stored.AESKey != key || stored.Status != 0 || stored.AIAgentEnabled {
		t.Fatalf("wecomcs update wrong: %+v err=%v", stored, err)
	}
	if code, body = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/wecomcs/%d/test-send", id), `{}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("wecomcs test-send unsupported should 400 got %d body=%s", code, body)
	}
	if code, body = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/wecomcs/%d/refresh-token", id), `{}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("wecomcs refresh unsupported should 400 got %d body=%s", code, body)
	}
	code, body = env.call(t, http.MethodGet, "/api/adapter-accounts?group_code=wecomcs", "", "7", "admin")
	if list, total := decodeAdapterList(t, body); code != http.StatusOK || total != 1 || strings.Contains(body, "cs-secret") || len(list) != 1 {
		t.Fatalf("wecomcs list wrong code=%d body=%s", code, body)
	}
	if code, body = env.call(t, http.MethodDelete, fmt.Sprintf("/api/adapter-accounts/wecomcs/%d", id), "", "7", "admin"); code != http.StatusOK {
		t.Fatalf("delete wecomcs status=%d body=%s", code, body)
	}
}

func TestAdapterAccountControllerTelegramSeedLifecycleAndPermissions(t *testing.T) {
	env := setupAdapterAccountControllerTest(t)
	defer env.cleanup()
	account := model.AdapterAccount{
		TenantID: 7, GroupCode: "telegram", AccountName: "TG 机器人", Status: 1,
		BotToken: "123456789:abcdefghijklmnopqrstuvwxyz123456789", BotUsername: "tg_bot",
		WebhookURL: "https://example.com/api/webhook/telegram/1", WebhookSecret: "tg-webhook-secret",
	}
	if err := env.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	channelAccount := model.ChannelAccount{TenantID: 7, GroupCode: "telegram", Name: "TG 机器人", Type: "group", Status: 1, IdentifyCode: "cid_tg_test", DataScope: "{}"}
	if err := env.db.Create(&channelAccount).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Create(&model.PlatformChannelAccount{TenantID: 7, GroupCode: "telegram", PlatformAccountID: account.ID, ChannelAccountID: channelAccount.ID}).Error; err != nil {
		t.Fatal(err)
	}

	if code, _ := env.call(t, http.MethodGet, "/api/adapter-accounts", "", "7", "staff"); code != http.StatusForbidden {
		t.Fatalf("staff list should be 403 got %d", code)
	}
	if code, _ := env.call(t, http.MethodGet, fmt.Sprintf("/api/adapter-accounts/telegram/%d", account.ID), "", "7", "staff"); code != http.StatusForbidden {
		t.Fatalf("staff get should be 403 got %d", code)
	}
	if code, _ := env.call(t, http.MethodGet, "/api/adapter-accounts", "", "0", "admin"); code != http.StatusForbidden {
		t.Fatalf("missing tenant should be 403 got %d", code)
	}
	code, body := env.call(t, http.MethodGet, "/api/adapter-accounts?group_code=telegram", "", "7", "admin")
	if code != http.StatusOK || strings.Contains(body, account.BotToken) || strings.Contains(body, "tg-webhook-secret") {
		t.Fatalf("telegram list leaked secrets or failed: %d %s", code, body)
	}
	list, total := decodeAdapterList(t, body)
	if total != 1 || len(list) != 1 {
		t.Fatalf("telegram list wrong: %v %v", total, list)
	}
	code, body = env.call(t, http.MethodGet, fmt.Sprintf("/api/adapter-accounts/telegram/%d", account.ID), "", "7", "admin")
	if code != http.StatusOK || !strings.Contains(body, "cid_tg_test") || !strings.Contains(body, "identify_code=cid_tg_test") || strings.Contains(body, account.BotToken) {
		t.Fatalf("telegram detail wrong: %d %s", code, body)
	}
	code, body = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/telegram/%d", account.ID), `{"account_name":"TG 改名","bot_token":"","webhook_secret":"","webhook_enabled":false,"ai_agent_enabled":true,"status":0}`, "7", "admin")
	if code != http.StatusOK {
		t.Fatalf("telegram update status=%d body=%s", code, body)
	}
	var stored model.AdapterAccount
	if err := env.db.Where("group_code = ? AND id = ?", "telegram", account.ID).First(&stored).Error; err != nil || stored.AccountName != "TG 改名" || stored.BotToken != account.BotToken || stored.WebhookSecret != "tg-webhook-secret" || stored.Status != 0 || !stored.AIAgentEnabled {
		t.Fatalf("telegram blank update changed credentials: %+v err=%v", stored, err)
	}
	if code, _ = env.call(t, http.MethodPut, fmt.Sprintf("/api/adapter-accounts/telegram/%d", account.ID), `{"bot_token":"bad-token"}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid bot token update should 400 got %d", code)
	}
	if code, body = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/telegram/%d/test-send", account.ID), `{}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("telegram test-send missing params should 400 got %d body=%s", code, body)
	}
	if code, body = env.call(t, http.MethodPost, fmt.Sprintf("/api/adapter-accounts/telegram/%d/register-webhook", account.ID), `{"webhook_url":"http://not-https"}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid telegram webhook url should 400 got %d body=%s", code, body)
	}
	if code, _ = env.call(t, http.MethodPost, "/api/adapter-accounts", `{"group_code":"telegram","account_name":"坏 Bot","bot_token":"bad"}`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid telegram create should 400 got %d", code)
	}
	if code, _ = env.call(t, http.MethodGet, "/api/adapter-accounts/unknown/1", "", "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("unsupported group should 400 got %d", code)
	}
	if code, _ = env.call(t, http.MethodGet, "/api/adapter-accounts/telegram/abc", "", "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid id should 400 got %d", code)
	}
	if code, _ = env.call(t, http.MethodPost, "/api/adapter-accounts", `{bad json`, "7", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid json should 400 got %d", code)
	}
	if code, body = env.call(t, http.MethodDelete, fmt.Sprintf("/api/adapter-accounts/telegram/%d", account.ID), "", "7", "admin"); code != http.StatusOK {
		t.Fatalf("telegram delete status=%d body=%s", code, body)
	}
	if err := env.db.Where("group_code = ? AND id = ?", "telegram", account.ID).First(&stored).Error; err == nil {
		t.Fatalf("telegram account should be deleted: %+v", stored)
	}
	if err := env.db.First(&channelAccount, channelAccount.ID).Error; err != nil || channelAccount.Status != 0 {
		t.Fatalf("telegram linked channel account should be disabled: %+v err=%v", channelAccount, err)
	}
}
