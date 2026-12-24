package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelResolverResolvesGroupOnlyAccountByIdentifyCodeAndPlatform(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	ctx := edition.WithContext(context.Background(), edition.TypeCustom)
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
	ctx := edition.WithContext(context.Background(), edition.TypeCustom)
	channel := model.Channel{TenantID: 7, Name: "Telegram", Code: "telegram", Type: "dm", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 7, GroupCode: "telegram", Name: "legacy account", IdentifyCode: "cid_legacy",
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
	if err != nil || resolved == nil || resolved.GroupCode != "telegram" || resolved.ChannelCode != "" {
		t.Fatalf("legacy resolution resolved=%+v err=%v", resolved, err)
	}
}

func TestAccountPlatformMatchesGroupOnlyAndLegacyAccounts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	ctx := context.Background()
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := database.WithContext(ctx).Create(&group).Error; err != nil {
		t.Fatalf("seed group: %v", err)
	}
	channel := model.Channel{TenantID: 7, Name: "Telegram", Code: "telegram", Type: "dm", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	groupAccount := model.ChannelAccount{TenantID: 7, GroupCode: "sagex", Name: "group", IdentifyCode: "cid_group_match", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	legacyAccount := model.ChannelAccount{TenantID: 7, GroupCode: "telegram", Name: "legacy", IdentifyCode: "cid_legacy_match", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	for _, account := range []*model.ChannelAccount{&groupAccount, &legacyAccount} {
		if err := database.WithContext(ctx).Create(account).Error; err != nil {
			t.Fatalf("seed account: %v", err)
		}
	}
	resolver := NewChannelResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database),
		repository.NewChannelRepositoryWithDB(database),
	)
	resolver.groupRepo = repository.NewChannelGroupRepositoryWithDB(database)
	for _, platform := range []string{"", "sagex", "douyin", "xiaohongshu"} {
		matched, err := resolver.AccountPlatformMatches(ctx, 7, &groupAccount, platform)
		if err != nil || !matched {
			t.Fatalf("group platform=%q matched=%v err=%v", platform, matched, err)
		}
	}
	if matched, err := resolver.AccountPlatformMatches(ctx, 7, &groupAccount, "telegram"); err != nil || matched {
		t.Fatalf("group mismatch matched=%v err=%v", matched, err)
	}
	if matched, err := resolver.AccountPlatformMatches(ctx, 7, &legacyAccount, "telegram"); err != nil || !matched {
		t.Fatalf("legacy platform match matched=%v err=%v", matched, err)
	}
	if matched, err := resolver.AccountPlatformMatches(ctx, 7, &legacyAccount, "douyin"); err != nil || matched {
		t.Fatalf("legacy platform mismatch matched=%v err=%v", matched, err)
	}
	unknown := model.ChannelAccount{TenantID: 7, GroupCode: "dream", Status: 1}
	if matched, err := resolver.AccountPlatformMatches(ctx, 7, &unknown, "dream"); err != nil || matched {
		t.Fatalf("unknown group matched=%v err=%v", matched, err)
	}
}
