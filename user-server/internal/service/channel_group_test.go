package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelGroupServiceListsAndResolvesAccountGroup(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{})
	ctx := context.Background()
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 3},
		{TenantID: 0, Code: "disabled_group", Name: "Disabled", Enabled: false, SortOrder: 4},
	}
	tenantContext := tenant.WithTenantID(ctx, 7)
	for i := range groups {
		if err := database.WithContext(ctx).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	if err := database.WithContext(ctx).Model(&model.ChannelGroup{}).Where("code = ?", "disabled_group").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable group: %v", err)
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	svc := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)

	enabled := true
	rows, err := svc.List(tenantContext, 7, "", &enabled)
	if err != nil || len(rows) != 3 || rows[0].GroupCode != "telegram" {
		t.Fatalf("List groups rows=%+v err=%v", rows, err)
	}
	if resolved, err := svc.ResolveAccountGroup(tenantContext, 7, " SageX "); err != nil || resolved != "sagex" {
		t.Fatalf("resolve explicit group=%q err=%v", resolved, err)
	}
	if _, err := svc.ResolveAccountGroup(tenantContext, 7, "disabled_group"); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("disabled group error=%v", err)
	}
	if _, err := svc.ResolveAccountGroup(tenantContext, 7, ""); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("missing group_code error=%v", err)
	}
	if err := svc.SetTenantEnabledByCode(tenantContext, 7, "sagex", false); err != nil {
		t.Fatalf("disable tenant group: %v", err)
	}
	if ok, err := svc.IsEnabledForTenant(tenantContext, 7, "sagex"); err != nil || ok {
		t.Fatalf("tenant disabled group enabled=%v err=%v", ok, err)
	}
	rows, err = svc.List(tenantContext, 7, "", &enabled)
	if err != nil || len(rows) != 2 {
		t.Fatalf("List enabled after tenant disable rows=%+v err=%v", rows, err)
	}
	if err := svc.SetTenantEnabledByCode(tenantContext, 7, "sagex", true); err != nil {
		t.Fatalf("enable tenant group: %v", err)
	}
	if ok, err := svc.IsEnabledForTenant(tenantContext, 7, "sagex"); err != nil || !ok {
		t.Fatalf("tenant enabled group enabled=%v err=%v", ok, err)
	}
}

func TestChannelAccountServiceCreatesAndFiltersByGroupCode(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{}, &model.ChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	groupRows := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "wecom", Name: "WeCom", Enabled: true, SortOrder: 3},
	}
	for i := range groupRows {
		if err := database.WithContext(ctx).Create(&groupRows[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	groupService := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)
	svc := &channelAccountService{
		repo: accountRepo, groups: groupService,
		identify: NewChannelIdentifyServiceWithRepos(accountRepo),
	}

	created, err := svc.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "采集账号"})
	if err != nil {
		t.Fatalf("create group account: %v", err)
	}
	if created.GroupCode != "sagex" || !strings.HasPrefix(created.IdentifyCode, "cid_") {
		t.Fatalf("created group account=%+v", created)
	}
	if _, err := svc.Create(ctx, 7, &dto.ChannelAccountSave{Name: "缺分组账号"}); err == nil {
		t.Fatal("missing group_code must be rejected")
	}
	rows, err := svc.ListOptions(ctx, 7, dto.ChannelAccountListQuery{GroupCode: "sagex"})
	if err != nil || len(rows) != 1 || rows[0].GroupCode != "sagex" {
		t.Fatalf("list by group rows=%+v err=%v", rows, err)
	}
	fetched, err := svc.Get(ctx, 7, created.ID)
	if err != nil || fetched.GroupCode != "sagex" {
		t.Fatalf("get account option=%+v err=%v", fetched, err)
	}
	if _, err := svc.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "wecom", Name: "受限账号"}); err == nil {
		t.Fatal("managed group creation must be rejected")
	}
	if err := svc.Update(ctx, 7, created.ID, &dto.ChannelAccountSave{GroupCode: "custom", Name: "迁移账号"}); err != nil {
		t.Fatalf("update group_code: %v", err)
	}
	detail, err := svc.GetDetail(ctx, 7, created.ID)
	if err != nil || detail.GroupCode != "custom" || detail.Name != "迁移账号" {
		t.Fatalf("updated detail=%+v err=%v", detail, err)
	}
	views, err := svc.identify.List(ctx, 7)
	if err != nil || len(views) == 0 {
		t.Fatalf("identify list views=%+v err=%v", views, err)
	}
	for _, view := range views {
		if view.GroupCode != "custom" {
			t.Fatalf("identify view group_code=%q want custom view=%+v", view.GroupCode, view)
		}
	}
}

func TestChannelAccountManagementAndIdentifyUseGroupCodeOnly(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{}, &model.ChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	groupRows := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "wechat_official", Name: "微信公众号", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 3},
	}
	for i := range groupRows {
		if err := database.WithContext(ctx).Create(&groupRows[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	manageRepo := repository.NewChannelAccountManageRepositoryWithDB(database)
	groupSvc := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)
	identifySvc := &channelIdentifyService{accountRepo: accountRepo}
	accountSvc := &channelAccountService{
		repo: accountRepo, groups: groupSvc, identify: identifySvc,
	}
	manageSvc := &channelAccountManageService{
		repo: accountRepo, groups: groupSvc, mgmt: manageRepo,
	}
	sagexAccount, err := accountSvc.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "SageX 账号"})
	if err != nil {
		t.Fatalf("create sagex account: %v", err)
	}
	wechatAccount, err := accountSvc.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "wechat_official", Name: "公众号账号"})
	if err != nil {
		t.Fatalf("create wechat account: %v", err)
	}
	managed, total, err := manageSvc.ListManaged(ctx, 7, dto.ChannelAccountListQuery{})
	if err != nil || total != 2 || len(managed) != 2 {
		t.Fatalf("managed list rows=%+v total=%d err=%v", managed, total, err)
	}
	managedDetail, err := manageSvc.GetDetail(ctx, 7, wechatAccount.ID)
	if err != nil || managedDetail.GroupCode != "wechat_official" {
		t.Fatalf("managed detail=%+v err=%v", managedDetail, err)
	}
	if err := accountSvc.Update(ctx, 7, sagexAccount.ID, &dto.ChannelAccountSave{GroupCode: "custom", Name: "迁移账号"}); err != nil {
		t.Fatalf("update group_code: %v", err)
	}
	updatedDetail, err := manageSvc.GetDetail(ctx, 7, sagexAccount.ID)
	if err != nil || updatedDetail.GroupCode != "custom" {
		t.Fatalf("updated managed detail=%+v err=%v", updatedDetail, err)
	}
	rotated, err := identifySvc.CreateOrRotateForAccount(ctx, 7, wechatAccount.ID)
	if err != nil || rotated.GroupCode != "wechat_official" {
		t.Fatalf("rotated identify view=%+v err=%v", rotated, err)
	}
	views, err := identifySvc.List(ctx, 7)
	if err != nil || len(views) != 2 {
		t.Fatalf("identify list views=%+v err=%v", views, err)
	}
	for _, view := range views {
		want := "wechat_official"
		if view.AccountID == sagexAccount.ID {
			want = "custom"
		}
		if view.GroupCode != want {
			t.Fatalf("identify list group_code=%q want=%q view=%+v", view.GroupCode, want, view)
		}
	}
}

func TestChannelAccountCreateDoesNotLeaveEmptyIdentifyCode(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{}, &model.ChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	if err := database.Create(&model.ChannelGroup{Code: "sagex", Name: "SageX", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	service := &channelAccountService{
		repo:                  accountRepo,
		groups:                NewChannelGroupServiceWithDeps(groupRepo, stateRepo),
		identify:              NewChannelIdentifyServiceWithRepos(accountRepo),
		identifyCodeGenerator: func() (string, error) { return "", errors.New("identify generator unavailable") },
	}
	if _, err := service.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "Retry account"}); err == nil {
		t.Fatal("identify generation failure must fail account creation")
	}
	var count int64
	if err := database.Model(&model.ChannelAccount{}).Where("tenant_id = ?", 7).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed creation must not leave an account, count=%d", count)
	}
	service.identifyCodeGenerator = func() (string, error) { return "cid_retry", nil }
	created, err := service.Create(ctx, 7, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "Retry account"})
	if err != nil || created.IdentifyCode != "cid_retry" {
		t.Fatalf("retry should create a usable account, account=%+v err=%v", created, err)
	}
}
