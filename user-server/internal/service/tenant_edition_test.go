package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func newTenantEditionFixture(t *testing.T) (*gorm.DB, TenantEditionService) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if database == nil {
		t.Fatal("测试库不可用")
	}
	return database, NewTenantEditionService(repository.NewTenantEditionRepository(database))
}

func TestTenantEditionServiceSaveOverridesHeartbeatThenReset(t *testing.T) {
	previous := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previous) })

	database, svc := newTenantEditionFixture(t)
	ctx := tenant.WithTenantID(context.Background(), 11)

	if _, found, err := svc.Local(ctx, 11); err != nil || found {
		t.Fatalf("初始应无本地设置: found=%v err=%v", found, err)
	}
	if err := svc.Save(ctx, 11, edition.TypeOpensource, 99); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	value, found, err := svc.Local(ctx, 11)
	if err != nil || !found || value != edition.TypeOpensource {
		t.Fatalf("保存后应读到 opensource: value=%s found=%v err=%v", value, found, err)
	}
	if got := edition.Current(edition.WithLocalSettingLookup(ctx, svc.Resolve)); got != edition.TypeOpensource {
		t.Fatalf("本地设置应压过心跳: got %s", got)
	}
	var row model.TenantEditionSetting
	if err := database.Where("tenant_id = ?", 11).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.VersionType != edition.TypeOpensource || row.UpdatedBy != 99 {
		t.Fatalf("落库内容不符: %+v", row)
	}

	if err := svc.Reset(ctx, 11); err != nil {
		t.Fatalf("重置失败: %v", err)
	}
	if _, found, err := svc.Local(ctx, 11); err != nil || found {
		t.Fatalf("重置后应无本地设置: found=%v err=%v", found, err)
	}
	if got := edition.Current(edition.WithLocalSettingLookup(ctx, svc.Resolve)); got != edition.TypeCustom {
		t.Fatalf("重置后应回落心跳 custom: got %s", got)
	}
	var count int64
	if err := database.Model(&model.TenantEditionSetting{}).Where("tenant_id = ?", 11).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("重置应删除设置行，实际剩 %d", count)
	}
}

func TestTenantEditionServiceIsolatesTenants(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	database, svc := newTenantEditionFixture(t)
	ctx7 := tenant.WithTenantID(context.Background(), 7)
	ctx8 := tenant.WithTenantID(context.Background(), 8)

	if err := svc.Save(ctx7, 7, edition.TypeCustom, 1); err != nil {
		t.Fatalf("租户7保存失败: %v", err)
	}
	if err := svc.Save(ctx8, 8, edition.TypeOpensource, 2); err != nil {
		t.Fatalf("租户8保存失败: %v", err)
	}

	if v, found, err := svc.Local(ctx7, 7); err != nil || !found || v != edition.TypeCustom {
		t.Fatalf("租户7应读到 custom: v=%s found=%v err=%v", v, found, err)
	}
	if v, found, err := svc.Local(ctx8, 8); err != nil || !found || v != edition.TypeOpensource {
		t.Fatalf("租户8应读到 opensource: v=%s found=%v err=%v", v, found, err)
	}
	ctx9 := tenant.WithTenantID(context.Background(), 9)
	if _, found, err := svc.Local(ctx9, 9); err != nil || found {
		t.Fatalf("租户9不应看到别人的设置: found=%v err=%v", found, err)
	}

	inspectCtx := tenant.WithSystemScope(context.Background())
	var rows []model.TenantEditionSetting
	if err := database.WithContext(inspectCtx).Order("tenant_id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].TenantID != 7 || rows[1].TenantID != 8 {
		t.Fatalf("应各租户一行，实际 %+v", rows)
	}
}

func TestTenantEditionLocalSettingDrivesChannelGate(t *testing.T) {
	previous := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previous) })

	database := testutil.NewTestDB(t, &model.Channel{}, &model.TenantEditionSetting{})
	if database == nil {
		t.Fatal("测试库不可用")
	}
	channelRepo := repository.NewChannelRepositoryWithDB(database)
	editionSvc := NewTenantEditionService(repository.NewTenantEditionRepository(database))
	ctx := tenant.WithTenantID(context.Background(), 1)

	seedCtx := edition.WithContext(ctx, edition.TypeCustom)
	for _, row := range []*model.Channel{
		{TenantID: 1, Name: "抖音", Code: "douyin", Type: "dm", Enabled: true},
		{TenantID: 1, Name: "Telegram", Code: "telegram", Type: "group", Enabled: true},
	} {
		if err := channelRepo.Create(seedCtx, row); err != nil {
			t.Fatalf("播种渠道失败: %v", err)
		}
	}

	gateCtx := edition.WithLocalSettingLookup(ctx, editionSvc.Resolve)
	rows, err := channelRepo.List(gateCtx, repository.ChannelListOptions{TenantID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("未设置本地值时应按心跳 custom 放行全部渠道，实际 %d", len(rows))
	}

	if err := editionSvc.Save(ctx, 1, edition.TypeOpensource, 1); err != nil {
		t.Fatal(err)
	}
	rows, err = channelRepo.List(gateCtx, repository.ChannelListOptions{TenantID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Code != "telegram" {
		t.Fatalf("本地 opensource 应过滤国内渠道，实际 %+v", rows)
	}

	if err := editionSvc.Reset(ctx, 1); err != nil {
		t.Fatal(err)
	}
	rows, err = channelRepo.List(gateCtx, repository.ChannelListOptions{TenantID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("重置后应回落心跳 custom，实际 %d", len(rows))
	}
}

func TestTenantEditionServiceRejectsInvalidInput(t *testing.T) {
	_, svc := newTenantEditionFixture(t)
	ctx := tenant.WithTenantID(context.Background(), 1)

	if err := svc.Save(ctx, 1, "saas", 1); !errors.Is(err, ErrTenantEditionValueInvalid) {
		t.Fatalf("非法版本类型应拒绝，实际 %v", err)
	}
	if err := svc.Save(ctx, 0, edition.TypeCustom, 1); !errors.Is(err, ErrTenantEditionTenantAbsent) {
		t.Fatalf("缺租户应拒绝，实际 %v", err)
	}
}

func TestTenantEditionServiceInvalidStoredValueFailsClosed(t *testing.T) {
	database, svc := newTenantEditionFixture(t)
	ctx := tenant.WithTenantID(context.Background(), 3)
	if err := database.Create(&model.TenantEditionSetting{TenantID: 3, VersionType: "bogus"}).Error; err != nil {
		t.Fatal(err)
	}
	if v, found, err := svc.Local(ctx, 3); err != nil || !found || v != edition.TypeOpensource {
		t.Fatalf("脏值应按 opensource fail-closed: v=%s found=%v err=%v", v, found, err)
	}
}

func TestTenantEditionServiceResolveWithoutTenant(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	_, svc := newTenantEditionFixture(t)
	if v, found := svc.Resolve(context.Background()); found || v != "" {
		t.Fatalf("多租户下无租户上下文不应解析出本地设置: v=%q found=%v", v, found)
	}
}

func TestTenantEditionServiceLocalWithoutStore(t *testing.T) {
	svc := NewTenantEditionService(nil)
	if _, _, err := svc.Local(context.Background(), 1); !errors.Is(err, repository.ErrTenantEditionStoreUnavailable) {
		t.Fatalf("无仓储应报不可用，实际 %v", err)
	}
	if v, found := svc.Resolve(tenant.WithTenantID(context.Background(), 1)); found || v != "" {
		t.Fatalf("无仓储 Resolve 应回落平台默认: v=%q found=%v", v, found)
	}
}
