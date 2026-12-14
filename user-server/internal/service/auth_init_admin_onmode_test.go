package service

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/system/install"
)

func setupFirstTenantRegistration(t *testing.T) (*fakeRegPlatform, *gorm.DB) {
	t.Helper()
	registry := newFakeRegPlatform(t)
	withRegCompensationOn(t, registry)
	t.Setenv("PLATFORM_ENABLED", "false")
	pinFreshLockDir(t)
	return registry, setupStarterKitTestDB(t)
}

func initFirstSaaSTenant(ctx context.Context) error {
	_, err := NewAuthService().InitAdminWithRegistration(ctx,
		"onmode_admin", "Admin@123456", "onmode@example.com",
		"张三", "13800000000", "某某科技有限公司",
		"91330100MA2XXXXX1A", "杭州市", true, "2026-10-17.v1",
		"198.51.100.7", "OnModeTest/1.0")
	return err
}

func TestInitAdminWithRegistrationOnModeBindsTenant(t *testing.T) {
	registry, database := setupFirstTenantRegistration(t)
	ctx := context.Background()

	probe := &model.SystemUser{Username: "probe_should_fail_closed", Password: "x",
		Role: model.SystemUserRoleAdmin, Status: 1}
	if err := database.WithContext(ctx).Create(probe).Error; err == nil {
		t.Fatal("无租户绑定的 system_users 写入未被 fail-closed：on 模式隔离未生效，本用例测不到 P0")
	}

	if err := initFirstSaaSTenant(ctx); err != nil {
		t.Fatalf("on 模式初始化应成功（修复前此处 fail-closed，控制层 400）: %v", err)
	}

	sysCtx := tenant.WithSystemScope(ctx)

	var admin model.SystemUser
	if err := database.WithContext(sysCtx).
		Where("username = ?", "onmode_admin").First(&admin).Error; err != nil {
		t.Fatalf("超管未落库: %v", err)
	}
	if admin.TenantID == 0 {
		t.Fatal("超管 TenantID=0：on 模式下行没有租户归属，后续所有按租户隔离的写入都会落空")
	}

	var tn model.Tenant
	if err := database.WithContext(sysCtx).First(&tn, admin.TenantID).Error; err != nil {
		t.Fatalf("admin.TenantID=%d 找不到对应 tenants 行（应等于初始化时新建的那条登记行）: %v",
			admin.TenantID, err)
	}
	if tn.PlatformSync != model.TenantSyncSynced || registry.submissionCount() != 1 {
		t.Errorf("首次开户同步状态 %q，登记请求 %d 次", tn.PlatformSync, registry.submissionCount())
	}
	row := registry.rowFor("mk-comp", tn.Code)
	if row == nil || row.InstallID == "" || row.InstallID != currentInstallID() || row.CompanyName != tn.CompanyName || row.RegMode != model.TenantRegModeSaaS {
		t.Error("平台未收到关联本次安装和首租户的 SaaS 登记")
	}
	if tn.RegMode != model.TenantRegModeSaaS || tn.CompanyName != "某某科技有限公司" {
		t.Errorf("租户登记行内容不符: reg_mode=%q company=%q（on 模式应为 saas）", tn.RegMode, tn.CompanyName)
	}
	if tn.InitIP != "198.51.100.7" || tn.InitUA == "" || tn.InitDeviceFingerprint == "" {
		t.Errorf("静默采集三列未落库: init_ip=%q init_ua=%q fp=%q", tn.InitIP, tn.InitUA, tn.InitDeviceFingerprint)
	}

	var n int64
	if err := database.WithContext(sysCtx).Model(&model.Tenant{}).Count(&n).Error; err != nil {
		t.Fatalf("统计租户登记行失败: %v", err)
	}
	if n != 1 {
		t.Errorf("应恰好 1 条租户登记行，实际 %d（顺序重构引入了重复建行）", n)
	}

	if admin.RealName != "张三" || admin.Phone != "13800000000" {
		t.Errorf("负责人回填缺失: real_name=%q phone=%q", admin.RealName, admin.Phone)
	}

	t.Cleanup(func() {
		for _, m := range []any{&model.Tenant{}, &model.SystemUser{}} {
			if err := database.Session(&gorm.Session{AllowGlobalUpdate: true}).
				WithContext(tenant.WithSystemScope(context.Background())).
				Delete(m).Error; err != nil {
				t.Logf("清理 %T 失败: %v", m, err)
			}
		}
	})
}

func TestInitAdminRegistrationRecoversAfterPlatformFailure(t *testing.T) {
	registry, database := setupFirstTenantRegistration(t)
	registry.mu.Lock()
	registry.failAll = true
	registry.mu.Unlock()
	ctx := context.Background()
	if err := initFirstSaaSTenant(ctx); err != nil {
		t.Fatal(err)
	}
	var firstTenant model.Tenant
	if err := database.First(&firstTenant).Error; err != nil {
		t.Fatal(err)
	}
	if firstTenant.PlatformSync != model.TenantSyncFailed || firstTenant.PlatformSyncErr == "" || registry.rowCount() != 0 {
		t.Fatalf("平台不可用时应记录可补偿的失败，得到 %q", firstTenant.PlatformSync)
	}
	registry.mu.Lock()
	registry.failAll = false
	registry.mu.Unlock()
	runner := newTenantRegCompensator()
	result, err := runner.ScanOnce(tenant.WithSystemScope(ctx))
	if err != nil || result.Succeeded != 1 {
		t.Fatalf("补偿失败 %+v %v", result, err)
	}
	row := registry.rowFor("mk-comp", firstTenant.Code)
	if row == nil || row.InstallID != currentInstallID() || row.InstallID == "" || registry.rowCount() != 1 {
		t.Fatal("补报未保留首租户及原安装标识")
	}
	result, err = runner.ScanOnce(tenant.WithSystemScope(ctx))
	if err != nil || result.Scanned != 0 {
		t.Fatalf("已同步租户进入重复补报 %+v %v", result, err)
	}
}

func TestInitAdminRegistrationWaitsForInstallIdentity(t *testing.T) {
	registry, database := setupFirstTenantRegistration(t)
	t.Setenv("INSTALL_LOCK_PATH", t.TempDir())
	if err := initFirstSaaSTenant(context.Background()); err != nil {
		t.Fatal(err)
	}
	var firstTenant model.Tenant
	if err := database.First(&firstTenant).Error; err != nil {
		t.Fatal(err)
	}
	if firstTenant.PlatformSync != model.TenantSyncPending || registry.submissionCount() != 0 {
		t.Fatalf("安装号不可用时应等待补报，实际 %q", firstTenant.PlatformSync)
	}
	ctx := tenant.WithSystemScope(context.Background())
	if _, err := newTenantRegCompensator().ScanOnce(ctx); err != nil || registry.submissionCount() != 0 {
		t.Fatalf("安装号缺失时不应补报 %v", err)
	}
	pinFreshLockDir(t)
	if err := install.MarkAdminInitialized("onmode_admin"); err != nil {
		t.Fatal(err)
	}
	if result, err := newTenantRegCompensator().ScanOnce(ctx); err != nil || result.Succeeded != 1 || registry.submissionCount() != 1 {
		t.Fatalf("安装号恢复后未登记 %+v %v", result, err)
	}
}

func TestInitAdminRegistrationRollsBackWhenAdminInsertFails(t *testing.T) {
	registry, database := setupFirstTenantRegistration(t)
	insertFailure := errors.New("拒绝写入测试超管")
	callbacks := database.Callback().Create()
	if err := callbacks.Before("gorm:create").Register("test:reject_admin", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.SystemUser); ok {
			tx.AddError(insertFailure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { callbacks.Remove("test:reject_admin") })
	if err := initFirstSaaSTenant(context.Background()); !errors.Is(err, insertFailure) {
		t.Fatalf("未触发预期写入失败 %v", err)
	}
	var count int64
	if err := database.Model(&model.Tenant{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 || registry.submissionCount() != 0 {
		t.Fatalf("建号失败仍留下 %d 个租户，提交 %d 次", count, registry.submissionCount())
	}
}
