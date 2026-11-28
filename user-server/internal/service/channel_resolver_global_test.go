package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// D-01 回归：预设渠道是跨租户全局模板（tenant_id=0），账号属于具体租户。
// ChannelForAccount 必须回退全局模板，否则线索发掘等调用方会把所有预设渠道
// 判成“渠道身份无法自证”。
func TestChannelForAccount_FallsBackToGlobalPreset(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	// channels.tenant_id 的 GORM 默认标签是 1；全局模板必须显式写 0，
	// 与 migrations/100 的 INSERT 口径一致。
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

// 租户自己的渠道行优先于全局模板，回退不得覆盖租户定制。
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
