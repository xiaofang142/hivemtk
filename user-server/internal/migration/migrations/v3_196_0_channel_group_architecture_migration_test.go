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
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(systemCtx)

	accounts := []model.ChannelAccount{
		{TenantID: 913001, GroupCode: "telegram", Name: "telegram-account", IdentifyCode: "cid-v3196-telegram", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 913001, GroupCode: "sagex", Name: "douyin-account", IdentifyCode: "cid-v3196-douyin", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 913001, Name: "unknown-account", IdentifyCode: "cid-v3196-unknown", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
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
	for _, group := range groups {
		if group.TenantID != 0 {
			t.Fatalf("global channel group %s tenant_id=%d want=0", group.Code, group.TenantID)
		}
	}
	var nonGlobalCount int64
	if err := db.Model(&model.ChannelGroup{}).Where("tenant_id <> 0").Count(&nonGlobalCount).Error; err != nil {
		t.Fatalf("count non-global channel groups: %v", err)
	}
	if nonGlobalCount != 0 {
		t.Fatalf("non-global channel_groups rows=%d want=0", nonGlobalCount)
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

func TestChannelGroupArchitectureMigrationBackfillsLegacyChannelMapping(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(systemCtx)
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		_ = database.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id`).Error
	})
	if err := database.Exec(`DROP TABLE IF EXISTS channels`).Error; err != nil {
		t.Fatalf("reset channels: %v", err)
	}
	if err := database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE
	)`).Error; err != nil {
		t.Fatalf("create legacy channels table: %v", err)
	}
	if err := database.Exec(`INSERT INTO channels (id, code) VALUES (1, 'telegram'), (2, 'mystery_legacy')`).Error; err != nil {
		t.Fatalf("seed legacy channels: %v", err)
	}
	if err := database.Exec(`ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS channel_id bigint`).Error; err != nil {
		t.Fatalf("add legacy channel_id: %v", err)
	}
	telegramAccount := model.ChannelAccount{TenantID: 913002, Name: "legacy-telegram-account", IdentifyCode: "cid-v3196-legacy-telegram", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	unknownAccount := model.ChannelAccount{TenantID: 913002, Name: "legacy-unknown-account", IdentifyCode: "cid-v3196-legacy-unknown", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	if err := db.Create(&telegramAccount).Error; err != nil {
		t.Fatalf("seed telegram account: %v", err)
	}
	if err := db.Create(&unknownAccount).Error; err != nil {
		t.Fatalf("seed unknown account: %v", err)
	}
	if err := database.Exec(`UPDATE channel_accounts SET channel_id = 1 WHERE id = ?`, telegramAccount.ID).Error; err != nil {
		t.Fatalf("bind telegram account: %v", err)
	}
	if err := database.Exec(`UPDATE channel_accounts SET channel_id = 2 WHERE id = ?`, unknownAccount.ID).Error; err != nil {
		t.Fatalf("bind unknown account: %v", err)
	}

	migration := NewChannelGroupArchitectureMigration(database)
	if err := migration.Up(context.Background()); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if err := migration.Up(context.Background()); err != nil {
		t.Fatalf("second Up must be idempotent: %v", err)
	}

	for _, expectation := range []struct {
		id   uint
		want string
	}{
		{id: telegramAccount.ID, want: channelgroup.CodeTelegram},
		{id: unknownAccount.ID, want: channelgroup.CodeCustom},
	} {
		var account model.ChannelAccount
		if err := db.First(&account, expectation.id).Error; err != nil {
			t.Fatalf("load account %d: %v", expectation.id, err)
		}
		if account.GroupCode != expectation.want {
			t.Fatalf("account %d group_code=%q want=%q", expectation.id, account.GroupCode, expectation.want)
		}
	}
	var groups int64
	if err := db.Model(&model.ChannelGroup{}).Count(&groups).Error; err != nil {
		t.Fatalf("count channel_groups: %v", err)
	}
	if groups != int64(len(channelgroup.InitialSeeds())) {
		t.Fatalf("channel_groups rows=%d want=%d", groups, len(channelgroup.InitialSeeds()))
	}
	custom := model.ChannelGroup{TenantID: 77, Code: "tenant_custom_group", Name: "自定义分组", Enabled: true}
	if err := db.Create(&custom).Error; err != nil {
		t.Fatalf("create custom channel group: %v", err)
	}
	var storedCustom model.ChannelGroup
	if err := db.Where("code = ?", "tenant_custom_group").Take(&storedCustom).Error; err != nil {
		t.Fatalf("load custom channel group: %v", err)
	}
	if storedCustom.TenantID != 0 {
		t.Fatalf("custom channel group tenant_id=%d want=0", storedCustom.TenantID)
	}
}
