package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelResolverResolvesGroupOnlyAccountByIdentifyCodeAndPlatform(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	ctx := context.Background()
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: false},
	}
	for i := range groups {
		if err := database.WithContext(ctx).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	if err := database.WithContext(ctx).Model(&model.ChannelGroup{}).
		Where("code = ?", "custom").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable custom group: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 7, Name: "cache account", GroupCode: "sagex", IdentifyCode: "cid_group_only",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("seed group account: %v", err)
	}
	disabledAccount := model.ChannelAccount{
		TenantID: 7, Name: "disabled group account", GroupCode: "custom", IdentifyCode: "cid_disabled_group",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&disabledAccount).Error; err != nil {
		t.Fatalf("seed disabled group account: %v", err)
	}
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	channelRepo := repository.NewChannelRepositoryWithDB(database)
	resolver := NewChannelResolverWithRepos(accountRepo, channelRepo)
	resolver.groupRepo = repository.NewChannelGroupRepositoryWithDB(database)

	resolved, err := resolver.ResolveByIdentifyCode(ctx, account.IdentifyCode)
	if err != nil || resolved == nil || resolved.GroupCode != "sagex" || resolved.ChannelID != 0 || resolved.ChannelCode != "" {
		t.Fatalf("group-only identify resolution resolved=%+v err=%v", resolved, err)
	}
	tenantCtx := tenant.WithTenantID(ctx, 7)
	for _, platform := range []string{"sagex", "douyin", "xiaohongshu"} {
		byRef, err := resolver.ResolveByAccountRef(tenantCtx, platform, "cache account")
		if err != nil || byRef == nil || byRef.AccountID != account.ID || byRef.GroupCode != "sagex" {
			t.Fatalf("ResolveByAccountRef platform=%s resolved=%+v err=%v", platform, byRef, err)
		}
		byID, err := resolver.ResolveByAccountRef(tenantCtx, platform, strconv.FormatUint(uint64(account.ID), 10))
		if err != nil || byID == nil || byID.AccountID != account.ID {
			t.Fatalf("ResolveByAccountRef numeric platform=%s resolved=%+v err=%v", platform, byID, err)
		}
	}
	if _, err := resolver.ResolveByAccountRef(tenantCtx, "telegram", "cache account"); !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("mismatched platform error=%v", err)
	}
	if tid, err := resolver.ResolveTenant(tenantCtx, ChannelDouyin, account.IdentifyCode); err != nil || tid != 7 {
		t.Fatalf("ResolveTenant match tid=%d err=%v", tid, err)
	}
	if _, err := resolver.ResolveTenant(tenantCtx, ChannelTelegram, account.IdentifyCode); !errors.Is(err, ErrChannelIdentityAmbiguous) {
		t.Fatalf("ResolveTenant mismatch error=%v", err)
	}
	trusted, err := resolver.ResolveTrusted(tenantCtx, account.IdentifyCode, "douyin", strconv.FormatUint(uint64(account.ID), 10))
	if err != nil || trusted == nil || trusted.GroupCode != "sagex" || trusted.AccountID != account.ID {
		t.Fatalf("ResolveTrusted match trusted=%+v err=%v", trusted, err)
	}
	if _, err := resolver.ResolveTrusted(tenantCtx, account.IdentifyCode, "telegram", strconv.FormatUint(uint64(account.ID), 10)); !errors.Is(err, ErrChannelIdentityAmbiguous) {
		t.Fatalf("ResolveTrusted mismatch error=%v", err)
	}
	if _, err := resolver.ResolveByIdentifyCode(ctx, disabledAccount.IdentifyCode); !errors.Is(err, ErrChannelIdentityInvalid) {
		t.Fatalf("disabled group error=%v", err)
	}
}

func TestChannelResolverKeepsLegacyChannelGroupCode(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	ctx := context.Background()
	channel := model.Channel{TenantID: 7, Name: "Telegram", Code: "telegram", Type: "dm", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 7, ChannelID: channel.ID, Name: "legacy account", IdentifyCode: "cid_legacy",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("seed legacy account: %v", err)
	}
	resolver := NewChannelResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database),
		repository.NewChannelRepositoryWithDB(database),
	)
	resolved, err := resolver.ResolveByIdentifyCode(ctx, account.IdentifyCode)
	if err != nil || resolved == nil || resolved.GroupCode != "telegram" || resolved.ChannelCode != "telegram" {
		t.Fatalf("legacy resolution resolved=%+v err=%v", resolved, err)
	}
}
