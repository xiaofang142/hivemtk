package service

import (
	"context"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestResolveExplicitOutboundAccountSupportsGroupOnlyAccounts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	context := edition.WithContext(context.Background(), edition.TypeCustom)
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true},
	}
	for i := range groups {
		if err := database.WithContext(context).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	if err := database.WithContext(context).Model(&model.ChannelGroup{}).
		Where("code = ?", "custom").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable custom group: %v", err)
	}
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	account := model.ChannelAccount{
		TenantID: 7, GroupCode: "sagex", Name: "sagex account", Status: 1,
		IdentifyCode: "cid_group_outbound", DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := accountRepo.Create(context, &account); err != nil {
		t.Fatalf("create group account: %v", err)
	}
	disabled := model.ChannelAccount{
		TenantID: 7, GroupCode: "custom", Name: "custom account", Status: 1,
		IdentifyCode: "cid_group_outbound_disabled", DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(context).Create(&disabled).Error; err != nil {
		t.Fatalf("create disabled group account: %v", err)
	}
	SetBridgeOutboxGroups([]string{"sagex"})
	svc := NewChannelDispatchServiceWithGate(repository.NewChannelRepositoryWithDB(database), nil, accountRepo, nil)
	svc.groupRepo = repository.NewChannelGroupRepositoryWithDB(database)

	accountID := strconv.FormatUint(uint64(account.ID), 10)
	resolved, err := svc.ResolveExplicitOutboundAccount(context, 7, "sagex", accountID)
	if err != nil || resolved != accountID {
		t.Fatalf("resolve group account: resolved=%q err=%v", resolved, err)
	}
	resolved, err = svc.ResolveExplicitOutboundAccount(context, 7, "douyin", accountID)
	if err != nil || resolved != accountID {
		t.Fatalf("resolve legacy brand by group mapping: resolved=%q err=%v", resolved, err)
	}
	if _, err := svc.ResolveExplicitOutboundAccount(context, 7, "telegram", accountID); err == nil {
		t.Fatal("mismatched group request must fail")
	}
	disabledID := strconv.FormatUint(uint64(disabled.ID), 10)
	if _, err := svc.ResolveExplicitOutboundAccount(context, 7, "custom", disabledID); err == nil {
		t.Fatal("disabled group account must fail")
	}
}
