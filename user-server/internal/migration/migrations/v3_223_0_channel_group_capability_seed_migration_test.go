package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelGroupCapabilitySeedMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{})
	migrationInstance := NewChannelGroupCapabilitySeedMigration(database)
	if migrationInstance.Version() != "v3.223.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	if migrationInstance.Down(context.Background()) != nil {
		t.Fatal("Down must be no-op nil")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.223.0"); !ok || registered == nil {
		t.Fatalf("v3.223.0 not registered: %v", ok)
	}
	ctx := tenant.WithSystemScope(context.Background())
	wecom := model.ChannelGroup{
		TenantID: 0, Code: "wecom", Name: "wecom", Enabled: true,
		Capabilities: model.JSONMap{"webhook": false, "custom_flag": true},
	}
	sagex := model.ChannelGroup{
		TenantID: 0, Code: "sagex", Name: "sagex", Enabled: true,
		Capabilities: model.JSONMap{},
	}
	custom := model.ChannelGroup{
		TenantID: 0, Code: "shop_custom", Name: "custom", Enabled: true,
		Capabilities: model.JSONMap{"custom_cap": true},
	}
	for _, row := range []*model.ChannelGroup{&wecom, &sagex, &custom} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed group %s: %v", row.Code, err)
		}
	}
	if err := migrationInstance.Up(context.Background()); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	var storedWeCom model.ChannelGroup
	if err := database.WithContext(ctx).Where("code = ?", "wecom").First(&storedWeCom).Error; err != nil {
		t.Fatalf("load wecom: %v", err)
	}
	if storedWeCom.Capabilities["webhook"] != false {
		t.Fatalf("explicit capability overwritten: %#v", storedWeCom.Capabilities)
	}
	if storedWeCom.Capabilities[groupCapabilityTestKey] != true || storedWeCom.Capabilities["custom_flag"] != true {
		t.Fatalf("wecom capabilities not merged: %#v", storedWeCom.Capabilities)
	}
	var storedSageX model.ChannelGroup
	if err := database.WithContext(ctx).Where("code = ?", "sagex").First(&storedSageX).Error; err != nil {
		t.Fatalf("load sagex: %v", err)
	}
	seed, _ := channelgroup.SeedByCode("sagex")
	for key := range seed.Capabilities {
		if _, exists := storedSageX.Capabilities[key]; !exists {
			t.Fatalf("sagex missing seed capability %s: %#v", key, storedSageX.Capabilities)
		}
	}
	var storedCustom model.ChannelGroup
	if err := database.WithContext(ctx).Where("code = ?", "shop_custom").First(&storedCustom).Error; err != nil {
		t.Fatalf("load custom: %v", err)
	}
	if len(storedCustom.Capabilities) != 1 || storedCustom.Capabilities["custom_cap"] != true {
		t.Fatalf("custom group capabilities changed: %#v", storedCustom.Capabilities)
	}
}

const groupCapabilityTestKey = "webhook_xml_envelope"
