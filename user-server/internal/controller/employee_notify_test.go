package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func employeeNotifyControllerTestDB(t *testing.T) (*EmployeeNotifyController, *gin.Engine) {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.TenantNotifySender{},
		&model.AdapterAccount{}, &model.AdapterAccount{}, &model.AdapterAccount{},
		&model.GroupGatePolicy{}, &model.GroupGateMember{},
	)
	_db.SetTestDB(database)
	t.Cleanup(func() { _db.SetTestDB(nil) })
	svc := service.NewEmployeeNotifyServiceWithRepos(
		repository.NewEmployeeNotifyRepositoryWithDB(database),
		repository.NewSystemUserRepository(),
	)
	ctrl := NewEmployeeNotifyControllerWithService(svc)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 71))
		ctx.Next()
	})
	engine.GET("/notify-settings/identity-options", ctrl.GetIdentityOptions)
	engine.GET("/users/:id/notify-settings", ctrl.GetUserSettings)
	engine.PUT("/auth/notify-settings", func(ctx *gin.Context) {
		ctx.Set("user_id", uint(81))
		ctx.Next()
	}, ctrl.UpdateSelfSettings)
	return ctrl, engine
}

func TestEmployeeNotifyIdentityOptionsAcceptGenericQueryAndIgnoreLegacyParams(t *testing.T) {
	_, engine := employeeNotifyControllerTestDB(t)
	path := `/notify-settings/identity-options?sender_bindings=%7B%22wecom%22%3A12%7D`
	request := httptest.NewRequest(http.MethodGet, path, nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s status=%d body=%s", path, recorder.Code, recorder.Body.String())
	}
	var response struct {
		Code int `json:"code"`
		Data struct {
			Channels map[string]service.NotifyIdentityChannelOptions `json:"channels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"wecom", "feishu", "telegram"} {
		if _, ok := response.Data.Channels[code]; !ok {
			t.Fatalf("%s missing channel %s in %s", path, code, recorder.Body.String())
		}
	}
	request = httptest.NewRequest(http.MethodGet, `/notify-settings/identity-options?sender_bindings=not-json`, nil)
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid generic sender query status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	for _, legacyPath := range []string{
		`/notify-settings/identity-options?wecom_sender_id=12&feishu_sender_id=13`,
		`/notify-settings/identity-options?feishu_sender_id=bad`,
	} {
		request = httptest.NewRequest(http.MethodGet, legacyPath, nil)
		recorder = httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("legacy sender query %s must be ignored, status=%d body=%s", legacyPath, recorder.Code, recorder.Body.String())
		}
	}
}

func TestEmployeeNotifySettingsExposeGenericIdentityAndSenderFields(t *testing.T) {
	_, engine := employeeNotifyControllerTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	user := &model.SystemUser{TenantID: 71, Username: "notify-controller-user", Password: "x", Role: "staff", Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "zhangsan"}}
	if err := _db.GetDB().WithContext(ctx).Create(user).Error; err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/users/"+uintString(user.ID)+"/notify-settings", nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("get settings status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"wecom_user_id", "feishu_open_id", "telegram_chat_id", "wecom_sender_id", "feishu_sender_id", "telegram_sender_id"} {
		if _, exists := response.Data[key]; exists {
			t.Fatalf("response must not expose brand field %s: %s", key, recorder.Body.String())
		}
	}
	identities, ok := response.Data["notify_identities"].(map[string]any)
	if !ok || identities["wecom"] != "zhangsan" {
		t.Fatalf("generic identity missing: %s", recorder.Body.String())
	}
	if _, ok := response.Data["sender_bindings"].(map[string]any); !ok {
		t.Fatalf("generic sender bindings missing: %s", recorder.Body.String())
	}
	if _, ok := response.Data["channel_ready"].(map[string]any); !ok {
		t.Fatalf("generic channel readiness missing: %s", recorder.Body.String())
	}
}

func TestEmployeeNotifySelfUpdateRejectsGenericSenderBindings(t *testing.T) {
	_, engine := employeeNotifyControllerTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	user := &model.SystemUser{TenantID: 71, Username: "notify-self-user", Password: "x", Role: "staff", Status: 1, Enabled: true}
	if err := _db.GetDB().WithContext(ctx).Create(user).Error; err != nil {
		t.Fatal(err)
	}
	body := bytes.NewBufferString(`{"channels":["in_app"],"event_types":["lead_discovery"],"sender_bindings":{"wecom":9}}`)
	request := httptest.NewRequest(http.MethodPut, "/auth/notify-settings", body)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("self sender binding update status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestEmployeeNotifySelfUpdateIgnoresLegacyIdentityAndSenderFields(t *testing.T) {
	_, engine := employeeNotifyControllerTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	user := &model.SystemUser{TenantID: 71, ID: 81, Username: "notify-self-legacy-user", Password: "x", Role: "staff", Status: 1, Enabled: true}
	if err := _db.GetDB().WithContext(ctx).Create(user).Error; err != nil {
		t.Fatal(err)
	}
	body := bytes.NewBufferString(`{"channels":["in_app"],"event_types":["lead_discovery"],"wecom_user_id":"legacy-wecom","feishu_open_id":"legacy-feishu","telegram_chat_id":"-1001","wecom_sender_id":9,"feishu_sender_id":9,"telegram_sender_id":9}`)
	request := httptest.NewRequest(http.MethodPut, "/auth/notify-settings", body)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("legacy fields must be ignored, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	identities, ok := response.Data["notify_identities"].(map[string]any)
	if !ok || len(identities) != 0 {
		t.Fatalf("legacy identity fields must not be stored: %s", recorder.Body.String())
	}
	bindings, ok := response.Data["sender_bindings"].(map[string]any)
	if !ok || bindings["wecom"] != float64(0) {
		t.Fatalf("legacy sender fields must not be stored: %s", recorder.Body.String())
	}
}

func uintString(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}
