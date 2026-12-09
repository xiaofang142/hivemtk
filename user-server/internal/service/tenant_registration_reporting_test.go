package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/platform"
)

func TestSubmitRegistrationToPlatformReportsWithoutPlatformSwitch(t *testing.T) {
	testutil.NewTestDB(t, &model.Tenant{})
	fake := newFakeRegPlatform(t)

	t.Setenv("PLATFORM_ENABLED", "")
	t.Setenv("MERCHANT_API_SECRET", "s")
	t.Setenv("MERCHANT_STATE_DIR", t.TempDir())
	oldKey := platform.GetMerchantKey()
	platform.SetMerchantKeyForTest("")
	t.Cleanup(func() { platform.SetMerchantKeyForTest(oldKey) })
	if err := platform.InitMerchantIdentity(); err != nil {
		t.Fatalf("InitMerchantIdentity: %v", err)
	}
	merchantKey := platform.GetMerchantKey()
	if merchantKey == "" {
		t.Fatal("平台开关关闭时商户身份应可得")
	}
	t.Cleanup(platform.SetCentralReportBaseURLForTest(fake.srv.URL))
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	origCfg := config.PlatformCfg
	config.PlatformCfg = nil
	t.Cleanup(func() { config.PlatformCfg = origCfg })

	row := seedRegTenant(t, "tcomp-default-switch", model.TenantSyncPending, "")
	if err := NewTenantService().SubmitRegistrationToPlatform(context.Background(), row, nil); err != nil {
		t.Fatalf("上报失败不应阻断开户: %v", err)
	}
	if got := getRegTenant(t, row.ID); got.PlatformSync != model.TenantSyncSynced {
		t.Fatalf("platform_sync = %q, want synced (err=%q)", got.PlatformSync, got.PlatformSyncErr)
	}
	reported := fake.rowFor(merchantKey, row.Code)
	if reported == nil {
		t.Fatal("平台未收到租户登记")
	}
	if reported.MerchantKey != merchantKey || reported.TenantCode != row.Code {
		t.Errorf("平台载荷缺租户或商户标识: %+v", reported)
	}
	if reported.CompanyName != row.CompanyName {
		t.Errorf("公司名称 = %q, want %q", reported.CompanyName, row.CompanyName)
	}
}
