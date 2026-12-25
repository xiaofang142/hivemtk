package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelGroupServiceListsAndResolvesAccountGroup(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{})
	context := context.Background()
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 3},
		{TenantID: 0, Code: "disabled_group", Name: "Disabled", Enabled: false, SortOrder: 4},
	}
	tenantContext := edition.WithContext(tenant.WithTenantID(context, 7), edition.TypeCustom)
	for i := range groups {
		if err := database.WithContext(context).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	if err := database.WithContext(context).Model(&model.ChannelGroup{}).
		Where("code = ?", "disabled_group").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable group: %v", err)
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	service := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)

	enabled := true
	rows, err := service.List(tenantContext, 7, "", &enabled)
	if err != nil || len(rows) != 3 || rows[0].GroupCode != "telegram" {
		t.Fatalf("List groups rows=%+v err=%v", rows, err)
	}
	if resolved, err := service.ResolveAccountGroup(tenantContext, 7, " SageX ", 0); err != nil || resolved != "sagex" {
		t.Fatalf("resolve explicit group=%q err=%v", resolved, err)
	}
	sagexID := groups[0].ID
	if resolved, err := service.ResolveAccountGroup(tenantContext, 7, "", sagexID); err != nil || resolved != "sagex" {
		t.Fatalf("resolve legacy group partition=%q err=%v", resolved, err)
	}
	if _, err := service.ResolveAccountGroup(tenantContext, 7, "disabled_group", 0); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("disabled group error=%v", err)
	}
	if _, err := service.ResolveAccountGroup(tenantContext, 7, "", 0); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("missing identity error=%v", err)
	}
	if err := service.SetTenantEnabled(tenantContext, 7, sagexID, false); err != nil {
		t.Fatalf("disable tenant group: %v", err)
	}
	if ok, err := service.IsEnabledForTenant(tenantContext, 7, "sagex"); err != nil || ok {
		t.Fatalf("tenant disabled group enabled=%v err=%v", ok, err)
	}
	rows, err = service.List(tenantContext, 7, "", &enabled)
	if err != nil || len(rows) != 2 {
		t.Fatalf("List enabled after tenant disable rows=%+v err=%v", rows, err)
	}
	if err := service.SetTenantEnabled(tenantContext, 7, sagexID, true); err != nil {
		t.Fatalf("enable tenant group: %v", err)
	}
	if ok, err := service.IsEnabledForTenant(tenantContext, 7, "sagex"); err != nil || !ok {
		t.Fatalf("tenant enabled group enabled=%v err=%v", ok, err)
	}
}

func TestChannelAccountServiceCreatesAndFiltersByGroupCode(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{}, &model.ChannelAccount{})
	context := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	groupRows := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "wecom", Name: "WeCom", Enabled: true, SortOrder: 3},
	}
	for i := range groupRows {
		if err := database.WithContext(context).Create(&groupRows[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	stateRepo := repository.NewChannelGroupStateRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	groupService := NewChannelGroupServiceWithDeps(groupRepo, stateRepo)
	service := &channelAccountService{
		repo: accountRepo, groups: groupService,
		identify: NewChannelIdentifyServiceWithRepos(accountRepo),
	}

	created, err := service.Create(context, 7, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "采集账号"})
	if err != nil {
		t.Fatalf("create group account: %v", err)
	}
	if created.GroupCode != "sagex" || created.ChannelID != 0 || !strings.HasPrefix(created.IdentifyCode, "cid_") {
		t.Fatalf("created group account=%+v", created)
	}
	legacy, err := service.Create(context, 7, &dto.ChannelAccountSave{ChannelID: groupRows[0].ID, Name: "旧分组账号"})
	if err != nil {
		t.Fatalf("create legacy account: %v", err)
	}
	if legacy.GroupCode != "sagex" || legacy.ChannelID != 0 {
		t.Fatalf("legacy account=%+v", legacy)
	}
	rows, err := service.ListOptions(context, 7, dto.ChannelAccountListQuery{GroupCode: "sagex"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("list by group rows=%+v err=%v", rows, err)
	}
	if _, err := service.Create(context, 7, &dto.ChannelAccountSave{GroupCode: "wecom", Name: "受限账号"}); err == nil {
		t.Fatal("managed group creation must be rejected")
	}
	if err := service.Update(context, 7, created.ID, &dto.ChannelAccountSave{GroupCode: "custom", Name: "迁移账号"}); err != nil {
		t.Fatalf("update group_code: %v", err)
	}
	detail, err := service.GetDetail(context, 7, created.ID)
	if err != nil || detail.GroupCode != "custom" || detail.Name != "迁移账号" {
		t.Fatalf("updated detail=%+v err=%v", detail, err)
	}
}
