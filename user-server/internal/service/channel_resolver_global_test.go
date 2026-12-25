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
)

func TestChannelAccountResolver_ResolveByAccountRefMapsLegacyPlatformToGroup(t *testing.T) {
	account := model.ChannelAccount{
		ID: 1, TenantID: 1, GroupCode: "sagex", Name: "acc", IdentifyCode: "cid_alias", Status: 1,
	}
	resolver := NewChannelAccountResolverWithRepos(&memAccountRepo{rows: []model.ChannelAccount{account}}, nil)
	ctx := tenant.WithTenantID(context.Background(), 1)
	for _, platform := range []string{"sagex", "douyin", "xiaohongshu"} {
		got, err := resolver.ResolveByAccountRef(ctx, platform, account.IdentifyCode)
		if err != nil || got == nil || got.TenantID != 1 || got.AccountID != 1 || got.GroupCode != "sagex" || got.IdentifyCode != account.IdentifyCode {
			t.Fatalf("platform=%s resolved=%+v err=%v", platform, got, err)
		}
	}
	got, err := resolver.ResolveByAccountRef(ctx, "douyin", account.IdentifyCode)
	if err != nil || got == nil || got.AccountID != account.ID {
		t.Fatalf("resolve by identify code resolved=%+v err=%v", got, err)
	}
	if got, err := resolver.ResolveByAccountRef(ctx, "telegram", account.IdentifyCode); got != nil || !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("mismatched platform resolved=%+v err=%v", got, err)
	}
}

func TestChannelAccountResolver_UsesGlobalGroupCatalog(t *testing.T) {
	previousMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatalf("创建全局渠道分组失败: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 1, GroupCode: "tiktok", Name: "global-preset-account", Type: "dm",
		IdentifyCode: "cid_global_preset_case", Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	createCtx := edition.WithContext(tenant.WithTenantID(context.Background(), 1), edition.TypeCustom)
	if err := db.WithContext(createCtx).Create(&account).Error; err != nil {
		t.Fatalf("创建租户账号失败: %v", err)
	}
	resolver := NewChannelAccountResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(db),
		repository.NewChannelGroupRepositoryWithDB(db),
	)
	got, err := resolver.ResolveByIdentifyCode(createCtx, account.IdentifyCode)
	if err != nil || got == nil {
		t.Fatalf("全局分组 + 租户账号应可解析，实际 got=%+v err=%v", got, err)
	}
	if got.TenantID != 1 || got.AccountID != account.ID || got.GroupCode != "sagex" || got.IdentifyCode != account.IdentifyCode {
		t.Fatalf("解析结果错误: %+v", got)
	}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.ChannelGroup{}).
		Where("code = ?", "sagex").Update("enabled", false).Error; err != nil {
		t.Fatalf("停用分组失败: %v", err)
	}
	if got, err := resolver.ResolveByIdentifyCode(createCtx, account.IdentifyCode); got != nil || !errors.Is(err, ErrChannelIdentityInvalid) {
		t.Fatalf("停用分组必须拒绝解析: got=%+v err=%v", got, err)
	}
}
