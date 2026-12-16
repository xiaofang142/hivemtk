package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// TestPlatformAccountLinkerSurvivesEditionGate 验证预设行已存在时不会重复 INSERT。
//
// 背景：channels 表里 wecom 行是预设播种的、物理存在，而 channels.code 是全局唯一
// （global_uniq_channel_code）。若补建逻辑只看 GetByCode 的结果，就会尝试 INSERT
// 一个已存在的 code，直接撞键，建账号整体失败。
//
// 注意版本：国内渠道在开源版被 fail-closed（Create 直接拒绝），所以这里用定制版 ——
// 那是国内渠道真正可用的版本，也是本用例要覆盖的场景。
func TestPlatformAccountLinkerSurvivesEditionGate(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	previous := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(previous) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	// 预设行：tenant_id=0，物理存在
	preset := model.Channel{TenantID: 0, Code: "wecom", Name: "企业微信", Type: "group", Enabled: true}
	if err := system.Create(&preset).Error; err != nil {
		t.Fatal(err)
	}

	linker := NewPlatformAccountLinker()
	ctx := tenant.WithTenantID(context.Background(), 7)
	result, err := linker.LinkOnCreate(ctx, 7, "wecom", "测试企微应用", 123)
	if err != nil {
		t.Fatalf("预设行已存在时不应重复 INSERT（会撞全局唯一码）: %v", err)
	}
	if result == nil || result.IdentifyCode == "" {
		t.Fatalf("必须生成识别码，实际 %+v", result)
	}

	// 渠道账号必须挂在已存在的预设行上，而不是新建一行
	var count int64
	if err := system.Model(&model.Channel{}).Where("code = ?", "wecom").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("wecom 渠道行应只有预设那一行，实际 %d 行", count)
	}

	var account model.ChannelAccount
	if err := system.Where("id = ?", result.ChannelAccountID).Take(&account).Error; err != nil {
		t.Fatal(err)
	}
	if account.ChannelID != preset.ID {
		t.Fatalf("渠道账号必须挂在预设行 %d 上，实际 %d", preset.ID, account.ChannelID)
	}
}

func TestPlatformAccountLinkerHealsDanglingMapping(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	previous := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(previous) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	if err := system.Create(&model.Channel{TenantID: 0, Code: "feishu", Name: "飞书", Type: "group", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	linker := NewPlatformAccountLinker()
	ctx := tenant.WithTenantID(context.Background(), 3)
	if err := linker.mappings.EnsureMapping(ctx, 3, "feishu", 88, 999); err != nil {
		t.Fatal(err)
	}
	if accountID, code := linker.IdentityFor(ctx, 3, "feishu", 88); accountID != 0 || code != "" {
		t.Fatalf("悬空映射不应返回伪造身份: %d %q", accountID, code)
	}
	result, err := linker.LinkOnCreate(ctx, 3, "feishu", "飞书应用", 88)
	if err != nil {
		t.Fatalf("悬空映射应可自愈: %v", err)
	}
	if result.ChannelAccountID == 0 || result.ChannelAccountID == 999 || result.IdentifyCode == "" {
		t.Fatalf("自愈结果异常: %+v", result)
	}
	var mapping model.PlatformChannelAccount
	if err := system.Where("tenant_id = ? AND platform = ? AND platform_account_id = ?", 3, "feishu", 88).Take(&mapping).Error; err != nil {
		t.Fatal(err)
	}
	if mapping.ChannelAccountID != result.ChannelAccountID {
		t.Fatalf("映射未指向新账号: %+v", mapping)
	}
}

// TestPlatformAccountLinkerIsIdempotent 同一平台账号重复关联只复用，不重复建。
func TestPlatformAccountLinkerIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	// 飞书属国内渠道：开源版会被 fail-closed 拒绝，本用例要在定制版下跑。
	previous := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(previous) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	if err := system.Create(&model.Channel{TenantID: 0, Code: "feishu", Name: "飞书", Type: "group", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	linker := NewPlatformAccountLinker()
	ctx := tenant.WithTenantID(context.Background(), 3)
	first, err := linker.LinkOnCreate(ctx, 3, "feishu", "飞书应用", 88)
	if err != nil {
		t.Fatalf("首次关联失败: %v", err)
	}
	second, err := linker.LinkOnCreate(ctx, 3, "feishu", "飞书应用", 88)
	if err != nil {
		t.Fatalf("重复关联不应报错: %v", err)
	}
	if second.ChannelAccountID != first.ChannelAccountID || second.IdentifyCode != first.IdentifyCode {
		t.Fatalf("重复关联必须复用同一渠道账号与识别码: 首次 %+v 二次 %+v", first, second)
	}

	var count int64
	if err := system.Model(&model.ChannelAccount{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("渠道账号应只有 1 行，实际 %d", count)
	}
}

// TestPlatformAccountLinkerRejectsBridgeChannel 桥接渠道不该走关联（它本来就没有平台表）。
func TestPlatformAccountLinkerRejectsBridgeChannel(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	linker := NewPlatformAccountLinker()
	ctx := tenant.WithTenantID(context.Background(), 1)
	if _, err := linker.LinkOnCreate(ctx, 1, "douyin", "抖音号", 5); err == nil {
		t.Fatal("桥接渠道不应走平台账号关联")
	}
}

// TestChannelRepositoryFindByCodeAnyEdition 直查不过版本门，是防撞唯一键的基础能力。
func TestChannelRepositoryFindByCodeAnyEdition(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	previous := edition.Current()
	edition.SetCurrent(edition.TypeOpensource)
	t.Cleanup(func() { edition.SetCurrent(previous) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	if err := system.Create(&model.Channel{TenantID: 0, Code: "qq", Name: "QQ", Type: "dm", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewChannelRepository()
	ctx := tenant.WithTenantID(context.Background(), 1)

	if got, err := repo.GetByCode(ctx, "qq"); err != nil || got != nil {
		t.Fatalf("开源版下 GetByCode 应把国内渠道过滤成 nil（实际 %+v, %v）", got, err)
	}
	got, err := repo.FindByCodeAnyEdition(ctx, "qq")
	if err != nil {
		t.Fatalf("直查失败: %v", err)
	}
	if got == nil {
		t.Fatal("直查必须能拿到被版本门隐藏的渠道行")
	}
	if got.Code != "qq" {
		t.Fatalf("取到错误渠道: %s", got.Code)
	}
}
