package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelAccountCreateProvisionWebDisplayChannel(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.ChatChannel{})
	ctx := tenant.WithTenantID(edition.WithContext(context.Background(), edition.TypeCustom), 9175)
	for _, code := range []string{"web", "sagex"} {
		if err := database.WithContext(ctx).Create(&model.ChannelGroup{TenantID: 9175, Code: code, Name: code, Enabled: true}).Error; err != nil {
			t.Fatalf("seed channel group %s: %v", code, err)
		}
	}
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	accounts := NewChannelAccountServiceWithRepositories(accountRepo, repository.NewAIAgentRepositoryWithDB(database))
	option, err := accounts.Create(ctx, 9175, &dto.ChannelAccountSave{GroupCode: "web", Name: "Web Main", Type: "dm"})
	if err != nil || option == nil {
		t.Fatalf("create web account: %v", err)
	}
	var channels []model.ChatChannel
	if err := database.WithContext(ctx).Where("tenant_id = ? AND linked_account_id = ?", 9175, option.ID).Find(&channels).Error; err != nil {
		t.Fatal(err)
	}
	if len(channels) != 1 || channels[0].Status != model.ChatChannelStatusActive || channels[0].ChannelID == "" {
		t.Fatalf("expected one active display channel, got %+v", channels)
	}
	chatSvc, err := NewChatChannelService(repository.NewChatChannelRepositoryWithDB(database))
	if err != nil {
		t.Fatal(err)
	}
	got, err := chatSvc.GetByLinkedAccountID(ctx, option.ID)
	if err != nil || got.ID != channels[0].ID {
		t.Fatalf("resolve linked display channel: %+v err=%v", got, err)
	}
	if _, err := accounts.Create(ctx, 9175, &dto.ChannelAccountSave{GroupCode: "web", Name: "Web Second", Type: "dm"}); err != nil {
		t.Fatalf("second create: %v", err)
	}
	if err := accounts.Update(ctx, 9175, option.ID, &dto.ChannelAccountSave{GroupCode: "web", Name: "Web Renamed", Type: "dm"}); err != nil {
		t.Fatalf("update web account: %v", err)
	}
	var count int64
	if err := database.WithContext(ctx).Model(&model.ChatChannel{}).Where("tenant_id = ? AND linked_account_id = ?", 9175, option.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("update must keep single display config, count=%d", count)
	}
	otherAccount, err := accounts.Create(ctx, 9175, &dto.ChannelAccountSave{GroupCode: "sagex", Name: "Douyin Main", Type: "dm"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.ChatChannel{}).Where("tenant_id = ? AND linked_account_id = ?", 9175, otherAccount.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("non-web account must not get display channel, count=%d", count)
	}
}
