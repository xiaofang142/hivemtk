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
	database := testutil.NewTestDB(t, &model.Channel{}, &model.SystemConfigKV{})
	var channelID uint
	if err := database.Raw(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'Email', 'email', 'dm', true) RETURNING id`).Scan(&channelID).Error; err != nil {
		t.Fatal(err)
	}
	catalog := NewChannelCatalogService()
	channels := NewChannelService()
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	if err := catalog.SetChannelEnabledForTenant(ctx, 1, channelID, false); err != nil {
		t.Fatalf("停用邮件渠道失败: %v", err)
	}
	check := func(tenantID uint, enabled bool) {
		t.Helper()
		bound := tenant.OnlyTenant(ctx, tenantID)
		rows, err := NewChannelMasterService().List(bound, tenantID, dto.ChannelListQuery{Keyword: "email"})
		if err != nil || len(rows) != 1 || rows[0].Enabled != enabled {
			t.Fatalf("租户 %d 管理列表状态异常: %+v %v", tenantID, rows, err)
		}
		options, err := channels.EnabledOptions(bound, tenantID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, option := range options {
			found = found || option.ID == channelID
		}
		available, err := channels.IsEnabledForTenant(bound, tenantID, "email")
		if err != nil || found != enabled || available != enabled {
			t.Fatalf("租户 %d 下拉=%v 可用=%v 预期=%v err=%v", tenantID, found, available, enabled, err)
		}
	}
	check(1, false)
	check(2, true)
	if err := catalog.SetChannelEnabledForTenant(ctx, 1, channelID, true); err != nil {
		t.Fatal(err)
	}
	check(1, true)
}

func TestSetChannelEnabledForTenant_GlobalPreset(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.SystemConfigKV{})
	var channelID uint
	if err := database.Raw(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'TikTok', 'tiktok', 'dm', true) RETURNING id`).Scan(&channelID).Error; err != nil {
		t.Fatal(err)
	}
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	svc := NewChannelCatalogService()

	if err := svc.SetChannelEnabledForTenant(ctx, 1, channelID, false); err != nil {
		t.Fatalf("关闭全局预设渠道失败: %v", err)
	}
	opts, err := NewChannelService().EnabledOptions(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		if opt.Code == "tiktok" {
			t.Fatalf("关闭后不应出现在启用下拉: %+v", opts)
		}
	}
	if err := svc.SetChannelEnabledForTenant(ctx, 1, channelID, true); err != nil {
		t.Fatalf("重新打开全局预设渠道失败: %v", err)
	}
	opts, err = NewChannelService().EnabledOptions(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, opt := range opts {
		found = found || opt.Code == "tiktok"
	}
	if !found {
		t.Fatalf("重新打开后应恢复: %+v", opts)
	}
}
