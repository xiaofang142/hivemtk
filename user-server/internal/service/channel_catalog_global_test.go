package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelCatalogDatabasePresetIsTenantScoped(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{})
	group := model.ChannelGroup{TenantID: 0, Code: "email", Name: "Email", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	groups := NewChannelGroupService()
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	if err := groups.SetTenantEnabledByCode(ctx, 1, "email", false); err != nil {
		t.Fatalf("停用邮件分组失败: %v", err)
	}
	check := func(tenantID uint, enabled bool) {
		t.Helper()
		bound := tenant.OnlyTenant(ctx, tenantID)
		rows, err := groups.List(bound, tenantID, "email", nil)
		if err != nil || len(rows) != 1 || rows[0].GroupCode != "email" || rows[0].Enabled != enabled {
			t.Fatalf("租户 %d 管理列表状态异常: %+v %v", tenantID, rows, err)
		}
		filter := enabled
		options, err := groups.List(bound, tenantID, "email", &filter)
		if err != nil || len(options) != 1 || options[0].ID != group.ID {
			t.Fatalf("租户 %d 下拉状态异常: %+v %v", tenantID, options, err)
		}
		available, err := groups.IsEnabledForTenant(bound, tenantID, "email")
		if err != nil || available != enabled {
			t.Fatalf("租户 %d 可用=%v 预期=%v err=%v", tenantID, available, enabled, err)
		}
	}
	check(1, false)
	check(2, true)
	if err := groups.SetTenantEnabledByCode(ctx, 1, "email", true); err != nil {
		t.Fatal(err)
	}
	check(1, true)
}

func TestSetChannelEnabledForTenant_GlobalPreset(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{})
	group := model.ChannelGroup{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	groups := NewChannelGroupService()
	if err := groups.SetTenantEnabledByCode(ctx, 1, "telegram", false); err != nil {
		t.Fatalf("关闭全局预设分组失败: %v", err)
	}
	enabled := true
	opts, err := groups.List(ctx, 1, "", &enabled)
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		if opt.GroupCode == "telegram" {
			t.Fatalf("关闭后不应出现在启用下拉: %+v", opts)
		}
	}
	if err := groups.SetTenantEnabledByCode(ctx, 1, "telegram", true); err != nil {
		t.Fatalf("重新打开全局预设分组失败: %v", err)
	}
	opts, err = groups.List(ctx, 1, "", &enabled)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, opt := range opts {
		found = found || opt.GroupCode == "telegram"
	}
	if !found {
		t.Fatalf("重新打开后应恢复: %+v", opts)
	}
}
