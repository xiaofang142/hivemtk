package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/platform"
)

func TestInitAdminReportsRegistrationStatus(t *testing.T) {
	for _, scenario := range []struct {
		mode      tenant.Mode
		regMode   string
		syncState string
		submits   int32
	}{
		{tenant.ModeOn, model.TenantRegModeSaaS, model.TenantSyncSynced, 1},
		{tenant.ModeOn, model.TenantRegModeSaaS, model.TenantSyncFailed, 1},
		{tenant.ModeOff, model.TenantRegModeOffline, model.TenantSyncSynced, 1},
	} {
		t.Run(scenario.regMode+"/"+scenario.syncState, func(t *testing.T) {
			previousMode := tenant.CurrentMode()
			tenant.SetMode(scenario.mode)
			t.Cleanup(func() { tenant.SetMode(previousMode) })
			t.Setenv("INSTALL_LOCK_PATH", filepath.Join(t.TempDir(), "install.lock"))
			t.Setenv("PLATFORM_ENABLED", "false")
			t.Setenv("MERCHANT_API_SECRET", "test-signature")
			previousKey := platform.GetMerchantKey()
			platform.SetMerchantKeyForTest("test-registration")
			t.Cleanup(func() { platform.SetMerchantKeyForTest(previousKey) })
			expectedPath := "/merchant-api/tenant/register"
			if scenario.mode == tenant.ModeOff {
				expectedPath = "/api/platform/tenant/register"
			}
			var submits atomic.Int32
			registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				submits.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != expectedPath {
					t.Errorf("异常请求 %s %s", r.Method, r.URL.Path)
				}
				if scenario.mode == tenant.ModeOff && r.Header.Get("X-Signature") != "" {
					t.Errorf("离线登记不应携带签名头")
				}
				if scenario.syncState == model.TenantSyncFailed {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":200,"data":{"id":"registered"}}`))
			}))
			t.Cleanup(registry.Close)
			t.Cleanup(platform.SetCentralReportBaseURLForTest(registry.URL))
			database := testutil.NewTestDB(t, &model.Tenant{}, &model.SystemUser{}, &model.AIAgent{}, &model.AssetBundle{},
				&model.SystemConfig{}, &model.TenantModule{}, &model.ModuleSyncLog{}, &model.ModuleOrder{})
			request := InitAdminRequest{
				Username: "setup_admin", Password: "First@123456", Email: "setup@example.com",
				RealName: "测试负责人", ContactPhone: "13800000000", CompanyName: "测试组织",
				Address: "测试地址", RegulatoryAck: true,
			}
			status, body := postInitAdmin(t, request)
			var result struct {
				Registration struct {
					RegMode      string `json:"reg_mode"`
					PlatformSync string `json:"platform_sync"`
				} `json:"data"`
			}
			if status != http.StatusOK || json.Unmarshal([]byte(body), &result) != nil {
				t.Fatalf("首次初始化失败 %d %s", status, body)
			}
			var firstTenant model.Tenant
			if err := database.First(&firstTenant).Error; err != nil {
				t.Fatal(err)
			}
			if result.Registration.RegMode != scenario.regMode || result.Registration.PlatformSync != scenario.syncState || firstTenant.PlatformSync != scenario.syncState {
				t.Errorf("响应 %+v，落库 %s，期待 %s", result.Registration, firstTenant.PlatformSync, scenario.syncState)
			}
			if status, _ := postInitAdmin(t, request); status != http.StatusForbidden || submits.Load() != scenario.submits {
				t.Errorf("重复初始化返回 %d，累计登记 %d 次", status, submits.Load())
			}
		})
	}
}
