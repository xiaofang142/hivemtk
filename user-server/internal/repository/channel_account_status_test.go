package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCreateChannelAccountPreservesDisabledStatus(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	ctx := context.Background()
	group := model.ChannelGroup{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true}
	if err := database.WithContext(ctx).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	accounts := NewChannelAccountRepositoryWithDB(database)
	account := model.ChannelAccount{TenantID: 1, GroupCode: "telegram", Name: "disabled", IdentifyCode: "disabled-account", Status: 0, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	if err := accounts.Create(ctx, &account); err != nil {
		t.Fatal(err)
	}
	stored, err := accounts.GetByID(ctx, 1, account.ID)
	if err != nil || stored == nil {
		t.Fatalf("读取新建账号失败: %v", err)
	}
	if stored.Status != 0 || account.Status != 0 {
		t.Fatalf("新建停用账号被启用，返回状态 %d，持久化状态 %d", account.Status, stored.Status)
	}
}
