package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelGroupArchitectureMigrationSeedsAndBackfillsIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(systemCtx)

	channels := []model.Channel{
		{TenantID: 0, Name: "Telegram", Code: "telegram", Type: "group", Enabled: true},
		{TenantID: 0, Name: "抖音", Code: "douyin", Type: "dm", Enabled: true},
		{TenantID: 0, Name: "未知旧渠道", Code: "mystery_legacy", Type: "dm", Enabled: true},
	}
	for i := range channels {
		if err := db.Create(&channels[i]).Error; err != nil {
			t.Fatalf("seed channel %s: %v", channels[i].Code, err)
		}
	}
	accounts := []model.ChannelAccount{
		{TenantID: 913001, ChannelID: channels[0].ID, Name: "telegram-account", IdentifyCode: "cid-v3196-telegram", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 913001, ChannelID: channels[1].ID, Name: "douyin-account", IdentifyCode: "cid-v3196-douyin", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 913001, ChannelID: channels[2].ID, Name: "unknown-account", IdentifyCode: "cid-v3196-unknown", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
	}
	for i := range accounts {
		if err := db.Create(&accounts[i]).Error; err != nil {
			t.Fatalf("seed account %s: %v", accounts[i].Name, err)
		}
	}

	migration := NewChannelGroupArchitectureMigration(database)
	if err := migration.Up(context.Background()); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if err := migration.Up(context.Background()); err != nil {
		t.Fatalf("second Up must be idempotent: %v", err)
	}

	var groups []model.ChannelGroup
	if err := db.Order("sort_order ASC, id ASC").Find(&groups).Error; err != nil {
		t.Fatalf("list groups: %v", err)
	}
	if len(groups) != len(channelgroup.InitialSeeds()) {
		t.Fatalf("channel_groups rows=%d want=%d", len(groups), len(channelgroup.InitialSeeds()))
	}
	var sagex model.ChannelGroup
	if err := db.Where("code = ?", channelgroup.CodeSageX).Take(&sagex).Error; err != nil {
		t.Fatalf("load sagex group: %v", err)
	}
	if !sagex.Enabled || sagex.OutboundPath != channelgroup.OutboundPathBridgeOutbox || sagex.MineMode != channelgroup.MineModeBridge {
		t.Fatalf("unexpected sagex group: %+v", sagex)
	}

	expected := map[string]string{
		"telegram-account": channelgroup.CodeTelegram,
		"douyin-account":   channelgroup.CodeSageX,
		"unknown-account":  channelgroup.CodeCustom,
	}
	for name, want := range expected {
		var account model.ChannelAccount
		if err := db.Where("name = ?", name).Take(&account).Error; err != nil {
			t.Fatalf("load account %s: %v", name, err)
		}
		if account.GroupCode != want {
			t.Fatalf("account %s group_code=%q want=%q", name, account.GroupCode, want)
		}
	}
}
