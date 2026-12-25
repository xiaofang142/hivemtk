package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelGroupTenantEnableDomainAndResolverIsolation(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemConfigKV{})
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
	})
	ctxA := edition.WithContext(tenant.WithTenantID(context.Background(), 1), edition.TypeCustom)
	ctxB := edition.WithContext(tenant.WithTenantID(context.Background(), 2), edition.TypeCustom)
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 2},
	}
	for i := range groups {
		if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	accountB := model.ChannelAccount{
		TenantID: 2, GroupCode: "sagex", Name: "tenant-b", IdentifyCode: "cid_tenant_b", Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctxB).Create(&accountB).Error; err != nil {
		t.Fatalf("seed account B: %v", err)
	}
	accountA := model.ChannelAccount{
		TenantID: 1, GroupCode: "sagex", Name: "tenant-a", IdentifyCode: "cid_tenant_a", Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctxA).Create(&accountA).Error; err != nil {
		t.Fatalf("seed account A: %v", err)
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	groupSvc := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)
	resolver := NewChannelAccountResolverWithDeps(accountRepo, groupRepo, stateRepo)
	gate := &channelRowStatusGate{accounts: accountRepo, groups: groupRepo, states: stateRepo}

	if err := groupSvc.SetTenantEnabledByCode(ctxA, 1, " SageX ", false); err != nil {
		t.Fatalf("disable tenant A sagex: %v", err)
	}
	if enabled, err := groupSvc.IsEnabledForTenant(ctxA, 1, "sagex"); err != nil || enabled {
		t.Fatalf("tenant A sagex enabled=%v err=%v", enabled, err)
	}
	if enabled, err := groupSvc.IsEnabledForTenant(ctxB, 2, "sagex"); err != nil || !enabled {
		t.Fatalf("tenant B sagex enabled=%v err=%v", enabled, err)
	}
	detail, err := groupSvc.GetByCodeForTenant(ctxA, 1, "sagex")
	if err != nil || detail.Enabled {
		t.Fatalf("tenant A detail=%+v err=%v", detail, err)
	}
	detailB, err := groupSvc.GetByCodeForTenant(ctxB, 2, "sagex")
	if err != nil || !detailB.Enabled {
		t.Fatalf("tenant B detail=%+v err=%v", detailB, err)
	}
	if _, err := groupSvc.ResolveAccountGroup(ctxA, 1, "sagex", 0); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("tenant disabled group must reject account resolution: %v", err)
	}
	if resolved, err := groupSvc.ResolveAccountGroup(ctxB, 2, "sagex", 0); err != nil || resolved != "sagex" {
		t.Fatalf("tenant B resolve resolved=%q err=%v", resolved, err)
	}
	if _, err := resolver.ResolveByIdentifyCode(ctxA, accountA.IdentifyCode); !errors.Is(err, ErrChannelIdentityInvalid) {
		t.Fatalf("tenant A resolver err=%v", err)
	}
	if resolved, err := resolver.ResolveByIdentifyCode(ctxB, accountB.IdentifyCode); err != nil || resolved == nil || resolved.AccountID != accountB.ID {
		t.Fatalf("tenant B resolver resolved=%+v err=%v", resolved, err)
	}
	if matched, err := resolver.AccountPlatformMatches(ctxA, 1, &accountA, "sagex"); err != nil || matched {
		t.Fatalf("tenant A platform match=%v err=%v", matched, err)
	}
	if matched, err := resolver.AccountPlatformMatches(ctxB, 2, &accountB, "sagex"); err != nil || !matched {
		t.Fatalf("tenant B platform match=%v err=%v", matched, err)
	}
	if _, err := gate.RequireRunnable(ctxA, 1, accountA.ID); !errors.Is(err, ErrChannelDisabled) {
		t.Fatalf("tenant A runnable gate err=%v", err)
	}
	if _, err := gate.RequireRunnable(ctxB, 2, accountB.ID); err != nil {
		t.Fatalf("tenant B runnable gate err=%v", err)
	}
	if enabled, err := resolver.GroupEnabled(tenant.WithSystemScope(tenant.WithTenantID(ctxA, 1)), "sagex"); err != nil || !enabled {
		t.Fatalf("system scope must bypass tenant state: enabled=%v err=%v", enabled, err)
	}
	if enabled, err := resolver.GroupEnabled(context.Background(), "sagex"); err != nil || !enabled {
		t.Fatalf("context without tenant must use global rule: enabled=%v err=%v", enabled, err)
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.ChannelGroup{}).
		Where("code = ?", "sagex").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable global group: %v", err)
	}
	if enabled, err := resolver.GroupEnabled(ctxB, "sagex"); err != nil || enabled {
		t.Fatalf("global disable must win: enabled=%v err=%v", enabled, err)
	}
	if enabled, err := groupSvc.IsEnabledForTenant(ctxB, 2, "sagex"); err != nil || enabled {
		t.Fatalf("global disable tenant B enabled=%v err=%v", enabled, err)
	}
}

func TestChannelGroupCRUDAndCustomCodePersistence(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemConfigKV{})
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
	})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 2},
	}
	for i := range groups {
		if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	groupSvc := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)

	enabled := true
	created, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{
		GroupCode: "Shop_Custom", Name: "自定义店铺", Direction: "both",
		OutboundPath: "direct_api", MineMode: "direct", Transports: []string{"http", "HTTP"},
		Capabilities: map[string]any{"custom_cap": true, "webhook": true},
		Enabled:      &enabled, SortOrder: channelGroupIntPtr(50), Remark: "custom group",
	})
	if err != nil {
		t.Fatalf("create custom group: %v", err)
	}
	if created.GroupCode != "shop_custom" || created.Name != "自定义店铺" || !reflect.DeepEqual(created.Transports, []string{"http"}) || created.Capabilities["custom_cap"] != true {
		t.Fatalf("created group=%+v", created)
	}
	var storedCustom model.ChannelGroup
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Where("code = ?", "shop_custom").Take(&storedCustom).Error; err != nil {
		t.Fatalf("load created custom group: %v", err)
	}
	if storedCustom.TenantID != 0 {
		t.Fatalf("created custom group tenant_id=%d want=0", storedCustom.TenantID)
	}
	if _, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{GroupCode: "shop_custom", Name: "duplicate"}); !errors.Is(err, ErrChannelGroupExists) {
		t.Fatalf("duplicate create err=%v", err)
	}
	if _, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{GroupCode: "douyin", Name: "legacy alias"}); !errors.Is(err, ErrChannelGroupInvalid) {
		t.Fatalf("legacy alias create err=%v", err)
	}
	if _, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{GroupCode: "bad-code", Name: "invalid"}); !errors.Is(err, ErrChannelGroupInvalid) {
		t.Fatalf("invalid code create err=%v", err)
	}
	updated, err := groupSvc.Update(ctx, "shop_custom", &dto.ChannelGroupSave{
		Name: "自定义店铺二", Direction: "outbound", OutboundPath: "none", MineMode: "none",
		Capabilities: map[string]any{"custom_cap": false, "second_cap": true}, Enabled: &enabled, SortOrder: channelGroupIntPtr(60),
	})
	if err != nil {
		t.Fatalf("update custom group: %v", err)
	}
	if updated.Name != "自定义店铺二" || updated.Direction != "outbound" || updated.Capabilities["second_cap"] != true || updated.Capabilities["custom_cap"] != false {
		t.Fatalf("updated group=%+v", updated)
	}
	if _, err := groupSvc.Update(ctx, "missing", &dto.ChannelGroupSave{Name: "x"}); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("update missing err=%v", err)
	}
	if _, err := groupSvc.Update(ctx, "shop_custom", &dto.ChannelGroupSave{GroupCode: "other", Name: "x"}); !errors.Is(err, ErrChannelGroupInvalid) {
		t.Fatalf("update rename err=%v", err)
	}

	accountSvc := &channelAccountService{
		repo: accountRepo, groups: groupSvc, identify: NewChannelIdentifyServiceWithRepos(accountRepo),
	}
	account, err := accountSvc.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "shop_custom", Name: "自定义分组账号"})
	if err != nil {
		t.Fatalf("create custom group account: %v", err)
	}
	if account.GroupCode != "shop_custom" {
		t.Fatalf("account group=%q want shop_custom", account.GroupCode)
	}
	stored, err := accountRepo.GetByID(ctx, 7, account.ID)
	if err != nil || stored == nil || stored.GroupCode != "shop_custom" {
		t.Fatalf("stored account=%+v err=%v", stored, err)
	}
	if err := groupSvc.Delete(ctx, "shop_custom"); !errors.Is(err, ErrChannelGroupInUse) {
		t.Fatalf("delete in-use group err=%v", err)
	}
	if err := groupSvc.Delete(ctx, "sagex"); !errors.Is(err, ErrChannelGroupProtected) {
		t.Fatalf("delete seed group err=%v", err)
	}
	second, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{GroupCode: "unused_custom", Name: "未使用"})
	if err != nil {
		t.Fatalf("create unused custom group: %v", err)
	}
	if err := groupSvc.SetTenantEnabledByCode(ctx, 7, second.GroupCode, false); err != nil {
		t.Fatalf("disable unused custom group: %v", err)
	}
	if err := groupSvc.Delete(ctx, second.GroupCode); err != nil {
		t.Fatalf("delete unused custom group: %v", err)
	}
	if value, err := stateRepo.Get(ctx, 7, second.GroupCode); err != nil || value != "" {
		t.Fatalf("deleted group state value=%q err=%v", value, err)
	}
	if _, err := groupSvc.GetByCode(ctx, second.GroupCode); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("deleted group get err=%v", err)
	}
}

func channelGroupIntPtr(value int) *int { return &value }

func TestChannelGroupCapabilitiesUseDatabaseTruthAndUnifyLegacyAliases(t *testing.T) {
	resetChannelGroupCapabilityCacheForTest()
	t.Cleanup(resetChannelGroupCapabilityCacheForTest)
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemConfigKV{})
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
	})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	groupSvc := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)

	sagex := model.ChannelGroup{
		TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true,
		Capabilities: model.JSONMap{"owns_inbound_ai_trigger": true, "member_session_lock": true},
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&sagex).Error; err != nil {
		t.Fatalf("seed db sagex: %v", err)
	}
	if err := refreshChannelGroupCapabilities(ctx, groupRepo); err != nil {
		t.Fatalf("refresh sagex capabilities: %v", err)
	}
	custom, err := groupSvc.Create(ctx, &dto.ChannelGroupSave{
		GroupCode: "shop_custom", Name: "自定义", Capabilities: map[string]any{"custom_cap": true},
	})
	if err != nil {
		t.Fatalf("seed db custom: %v", err)
	}
	if !groupHasCapability(sagex.Code, groupCapabilityOwnsInboundAITrigger) {
		t.Fatal("db sagex owns_inbound_ai_trigger must apply")
	}
	if channelHasGroupCapability("qq", groupCapabilityOwnsInboundAITrigger) != groupHasCapability(channelgroup.CodeSageX, groupCapabilityOwnsInboundAITrigger) {
		t.Fatal("qq legacy path and sagex group path must agree")
	}
	if channelHasGroupCapability(model.ChannelWeComListener, groupCapabilityMemberSessionLock) != groupHasCapability(channelgroup.CodeSageX, groupCapabilityMemberSessionLock) {
		t.Fatal("wecom_listener legacy path and sagex group path must agree")
	}
	if !groupHasCapability(custom.GroupCode, "custom_cap") || !channelHasGroupCapability(custom.GroupCode, "custom_cap") {
		t.Fatal("custom group capabilities must come from db")
	}
	if _, err := groupSvc.Update(ctx, "sagex", &dto.ChannelGroupSave{
		Name: "SageX", Capabilities: map[string]any{
			"publish_customer_message_only": false, "member_session_lock": false,
		},
	}); err != nil {
		t.Fatalf("update sagex capabilities: %v", err)
	}
	if groupHasCapability("sagex", groupCapabilityPublishCustomerOnly) {
		t.Fatal("db explicit false must override built-in default true")
	}
	if groupHasCapability(model.ChannelWeComListener, groupCapabilityMemberSessionLock) {
		t.Fatal("db explicit false must disable member_session_lock on legacy path")
	}
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Model(&model.ChannelGroup{}).
		Where("code = ?", "sagex").
		Update("capabilities", model.JSONMap{"direct_db_capability": true}).Error; err != nil {
		t.Fatalf("direct db capability update: %v", err)
	}
	if !groupHasCapability("sagex", "direct_db_capability") {
		t.Fatal("direct db capability update must be visible without manual refresh")
	}
	if err := refreshChannelGroupCapabilities(ctx, groupRepo); err != nil {
		t.Fatalf("refresh capabilities: %v", err)
	}
	if err := groupSvc.Delete(ctx, "shop_custom"); err != nil {
		t.Fatalf("delete custom group: %v", err)
	}
	if groupHasCapability("shop_custom", "custom_cap") {
		t.Fatal("deleted custom group capability must disappear")
	}
	if err := refreshChannelGroupCapabilities(ctx, nil); err != nil {
		t.Fatalf("reset capabilities to fallback: %v", err)
	}
	if !groupHasCapability(channelgroup.CodeWeCom, groupCapabilityWebhookXMLEnvelope) {
		t.Fatal("fallback seed capability must remain available when db unavailable")
	}
	resetChannelGroupCapabilityCacheForTest()
}
