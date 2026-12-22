package repository_test

import (
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainConfigRepository_ListBindingsIncludesSharedChannelCode(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	sharedChannel := model.Channel{TenantID: 0, Name: "共享飞书渠道", Code: "feishu", Enabled: true}
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	if err := database.WithContext(ctx).Create(&sharedChannel).Error; err != nil {
		tenant.SetMode(previousMode)
		t.Fatal(err)
	}
	tenant.SetMode(previousMode)
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Model(&model.Channel{}).Where("id = ?", sharedChannel.ID).UpdateColumn("tenant_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{
		TenantID: 7, ChannelID: sharedChannel.ID, Name: "共享渠道账号", Type: "dm", Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "shared-channel-binding-account",
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	binding := model.SupplyChainAccountBinding{
		TenantID: 7, ChannelAccountID: accountID, AgentID: 11,
		AccountGroupID: "group-shared-channel", AccountGroupVersion: 1, Enabled: true, Version: 1,
	}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	bindings, err := repository.NewSupplyChainConfigRepositoryWithDB(database).ListBindings(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].ChannelCode != "feishu" || bindings[0].AccountName != "共享渠道账号" {
		t.Fatalf("shared channel binding metadata must include channel code: %+v", bindings)
	}
}
