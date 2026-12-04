package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelForAccount_FallsBackToGlobalPreset(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	var chID uint
	if err := database.Raw(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'TikTok', 'tiktok', 'dm', true) RETURNING id`).Scan(&chID).Error; err != nil {
		t.Fatalf("seed global channel: %v", err)
	}
	ch := model.Channel{ID: chID, TenantID: repository.ChannelGlobalTenantID, Code: "tiktok"}
	acc := model.ChannelAccount{
		TenantID: 1, ChannelID: ch.ID, Name: "acc", IdentifyCode: "cid_test",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.Create(&acc).Error; err != nil {
		t.Fatalf("seed account: %v", err)
	}
	resolver := NewChannelResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database),
		repository.NewChannelRepositoryWithDB(database),
	)
	ctx := tenant.OnlyTenant(context.Background(), 1)
	got, err := resolver.ChannelForAccount(ctx, 1, ch.ID)
	if err != nil {
		t.Fatalf("ChannelForAccount: %v", err)
	}
	if got == nil || got.Code != "tiktok" || got.TenantID != repository.ChannelGlobalTenantID {
		t.Fatalf("应回退到全局模板渠道，got=%+v", got)
	}
}

func TestChannelForAccount_PrefersTenantOwnedRow(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	if err := database.Exec(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'TikTok', 'tiktok', 'dm', true)`).Error; err != nil {
		t.Fatalf("seed global: %v", err)
	}
	owned := model.Channel{TenantID: 1, Name: "TikTok 租户定制", Code: "tiktok_t1", Type: "dm", Enabled: true}
	if err := database.Create(&owned).Error; err != nil {
		t.Fatalf("seed tenant channel: %v", err)
	}
	resolver := NewChannelResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database),
		repository.NewChannelRepositoryWithDB(database),
	)
	ctx := tenant.OnlyTenant(context.Background(), 1)
	got, err := resolver.ChannelForAccount(ctx, 1, owned.ID)
	if err != nil {
		t.Fatalf("ChannelForAccount: %v", err)
	}
	if got == nil || got.ID != owned.ID || got.TenantID != 1 {
		t.Fatalf("应优先返回租户行，got=%+v", got)
	}
}
