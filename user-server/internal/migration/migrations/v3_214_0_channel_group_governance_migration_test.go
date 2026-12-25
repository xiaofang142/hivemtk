package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelGroupGovernanceMigrationNormalizesAccountsAndSeedsGroups(t *testing.T) {
	database := testutil.NewTestDB(t)
	if err := database.AutoMigrate(&model.ChannelAccount{}); err != nil {
		t.Fatalf("create channel_accounts: %v", err)
	}
	m := NewChannelGroupGovernanceMigration(database)
	ctx := context.Background()
	if (*ChannelGroupGovernanceMigration)(nil).Up(ctx) == nil {
		t.Fatal("nil migration must fail")
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	var seedCount int64
	if err := database.Model(&model.ChannelGroup{}).Count(&seedCount).Error; err != nil || seedCount != int64(len(channelgroup.InitialSeeds())) {
		t.Fatalf("channel_groups seeds=%d err=%v", seedCount, err)
	}
	if err := database.Exec(`INSERT INTO channel_groups (tenant_id, code, name, direction, outbound_path, mine_mode, transports, capabilities, experimental, enabled, sort_order, remark)
		VALUES (0, 'shop_custom', '自定义', 'both', 'none', 'none', '[]'::jsonb, '{}'::jsonb, false, true, 0, '')`).Error; err != nil {
		t.Fatalf("seed custom group: %v", err)
	}
	rows := []struct {
		name string
		code string
	}{
		{name: "legacy", code: "qq"},
		{name: "empty", code: ""},
		{name: "custom", code: "shop_custom"},
		{name: "unknown", code: "unknown_legacy"},
		{name: "upper", code: " Shop_Custom "},
	}
	for i, row := range rows {
		if err := database.Exec(`INSERT INTO channel_accounts (tenant_id, group_code, name, identify_code, status, data_scope)
			VALUES (7, ?, ?, ?, 1, '{}'::jsonb)`, row.code, row.name, "cid_v3214_"+row.name).Error; err != nil {
			t.Fatalf("seed account %d: %v", i, err)
		}
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration second up: %v", err)
	}
	want := map[string]string{
		"legacy":  channelgroup.CodeSageX,
		"empty":   channelgroup.CodeCustom,
		"custom":  "shop_custom",
		"unknown": channelgroup.CodeCustom,
		"upper":   "shop_custom",
	}
	for name, code := range want {
		var got string
		if err := database.Raw(`SELECT group_code FROM channel_accounts WHERE name = ?`, name).Scan(&got).Error; err != nil || got != code {
			t.Fatalf("account %s group_code=%q want %q err=%v", name, got, code, err)
		}
	}
	var customCount int64
	if err := database.Model(&model.ChannelGroup{}).Where("code = ?", "shop_custom").Count(&customCount).Error; err != nil || customCount != 1 {
		t.Fatalf("custom group count=%d err=%v", customCount, err)
	}
	var total int64
	if err := database.Model(&model.ChannelGroup{}).Count(&total).Error; err != nil || total != int64(len(channelgroup.InitialSeeds())+1) {
		t.Fatalf("total groups=%d err=%v", total, err)
	}
}

func TestChannelGroupGovernanceMigrationRegistered(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	m, ok := registry.Get(channelGroupGovernanceVersion)
	if !ok || m.Version() != "v3.214.0" || m.Name() == "" || m.Description() == "" {
		t.Fatalf("migration registration missing: %+v ok=%v", m, ok)
	}
	if _, matched := m.(*ChannelGroupGovernanceMigration); !matched {
		t.Fatalf("unexpected migration type %T", m)
	}
	if err := m.Down(context.Background()); err != nil {
		t.Fatalf("down: %v", err)
	}
}
