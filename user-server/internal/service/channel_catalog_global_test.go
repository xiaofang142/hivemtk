package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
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
	catalog := NewChannelDirectoryService()
	groups := NewChannelGroupService()
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	if err := catalog.SetChannelEnabledForTenant(ctx, 1, group.ID, false); err != nil {
		t.Fatalf("停用邮件分组失败: %v", err)
	}
	check := func(tenantID uint, enabled bool) {
		t.Helper()
		bound := tenant.OnlyTenant(ctx, tenantID)
		rows, err := NewChannelGroupService().List(bound, tenantID, "email", nil)
		if err != nil || len(rows) != 1 || rows[0].GroupCode != "email" || rows[0].Enabled != enabled {
			t.Fatalf("租户 %d 管理列表状态异常: %+v %v", tenantID, rows, err)
		}
		options, err := groups.ListOptions(bound, tenantID, dto.ChannelListQuery{Keyword: "email"})
		if err != nil {
			t.Fatal(err)
		}
		if len(options) != 1 || options[0].ID != group.ID || options[0].Enabled != enabled {
			t.Fatalf("租户 %d 下拉状态异常: %+v", tenantID, options)
		}
		available, err := groups.IsEnabledForTenant(bound, tenantID, "email")
		if err != nil || available != enabled {
			t.Fatalf("租户 %d 可用=%v 预期=%v err=%v", tenantID, available, enabled, err)
		}
	}
	check(1, false)
	check(2, true)
	if err := catalog.SetChannelEnabledForTenant(ctx, 1, group.ID, true); err != nil {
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
	svc := NewChannelDirectoryService()
	groups := NewChannelGroupService()

	if err := svc.SetChannelEnabledForTenant(ctx, 1, group.ID, false); err != nil {
		t.Fatalf("关闭全局预设分组失败: %v", err)
	}
	enabled := true
	opts, err := groups.ListOptions(ctx, 1, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		if opt.Code == "telegram" {
			t.Fatalf("关闭后不应出现在启用下拉: %+v", opts)
		}
	}
	if err := svc.SetChannelEnabledForTenant(ctx, 1, group.ID, true); err != nil {
		t.Fatalf("重新打开全局预设分组失败: %v", err)
	}
	opts, err = groups.ListOptions(ctx, 1, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, opt := range opts {
		found = found || opt.Code == "telegram"
	}
	if !found {
		t.Fatalf("重新打开后应恢复: %+v", opts)
	}
}
