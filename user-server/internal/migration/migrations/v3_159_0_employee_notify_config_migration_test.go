package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestEmployeeNotifyConfigMigrationBackfillsLegacyRoutes(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t, &model.LeadMiningNotifyRoute{})
	if database == nil {
		t.Fatal("测试库不可达")
	}
	ctx := context.Background()
	const tenantID = 90159

	cleanup := func() {
		_ = database.Exec("DELETE FROM employee_notify_preferences WHERE tenant_id = ?", tenantID).Error
		_ = database.Exec("DELETE FROM tenant_notify_senders WHERE tenant_id = ?", tenantID).Error
		_ = database.Exec("DELETE FROM lead_mining_notify_routes WHERE tenant_id = ?", tenantID).Error
	}
	cleanup()
	t.Cleanup(cleanup)

	routes := []model.LeadMiningNotifyRoute{
		{TenantID: tenantID, RouteID: "emp-backfill-inapp", GroupCode: "tenant", AccountID: "0", Scope: "tenant", NotifyChannel: "in_app", NotifyTypes: model.JSONStrings{"in_app"}, NotifyUserIDs: model.JSONStrings{"18"}, Enabled: true},
		{TenantID: tenantID, RouteID: "emp-backfill-feishu", GroupCode: "feishu", AccountID: "10", Scope: "account", NotifyChannel: "feishu", Target: "8", NotifyTypes: model.JSONStrings{"feishu"}, NotifyUserIDs: model.JSONStrings{"18"}, Enabled: true},
		{TenantID: tenantID, RouteID: "emp-backfill-wecom", GroupCode: "wecom", AccountID: "11", Scope: "account", NotifyChannel: "wecom", Target: "4", NotifyTypes: model.JSONStrings{"wecom"}, NotifyUserIDs: model.JSONStrings{"18"}, Enabled: true},
		{TenantID: tenantID, RouteID: "emp-backfill-disabled", GroupCode: "telegram", AccountID: "12", Scope: "account", NotifyChannel: "telegram", Target: "9", NotifyTypes: model.JSONStrings{"telegram"}, NotifyUserIDs: model.JSONStrings{"18"}, Enabled: false},
	}
	for i := range routes {
		if err := database.Create(&routes[i]).Error; err != nil {
			t.Fatalf("seed legacy route %s: %v", routes[i].RouteID, err)
		}
		if routes[i].RouteID == "emp-backfill-disabled" {
			if err := database.Model(&model.LeadMiningNotifyRoute{}).
				Where("route_id = ? AND tenant_id = ?", routes[i].RouteID, tenantID).
				Update("enabled", false).Error; err != nil {
				t.Fatalf("disable legacy route: %v", err)
			}
		}
	}

	migration := NewEmployeeNotifyConfigMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("second Up (idempotent): %v", err)
	}

	var prefs []model.EmployeeNotifyPreference
	if err := database.Where("tenant_id = ?", tenantID).Find(&prefs).Error; err != nil {
		t.Fatalf("load preferences: %v", err)
	}
	if len(prefs) != 1 || prefs[0].UserID != 18 {
		t.Fatalf("expected one preference row for user 18, got %+v", prefs)
	}
	channelSet := map[string]bool{}
	for _, channel := range []string(prefs[0].Channels) {
		channelSet[channel] = true
	}
	for _, expected := range []string{"in_app", "feishu", "wecom"} {
		if !channelSet[expected] {
			t.Fatalf("missing backfilled channel %s in %v", expected, []string(prefs[0].Channels))
		}
	}
	if channelSet["telegram"] {
		t.Fatalf("disabled legacy telegram route must not backfill: %v", []string(prefs[0].Channels))
	}
	var eventSet []string
	for _, event := range []string(prefs[0].EventTypes) {
		eventSet = append(eventSet, event)
	}
	if len(eventSet) != 1 || eventSet[0] != model.EmployeeNotifyEventLeadDiscovery {
		t.Fatalf("unexpected event types: %v", eventSet)
	}

	var senders []model.TenantNotifySender
	if err := database.Where("tenant_id = ?", tenantID).Order("group_code").Find(&senders).Error; err != nil {
		t.Fatalf("load senders: %v", err)
	}
	senderMap := map[string]uint{}
	for _, sender := range senders {
		senderMap[sender.GroupCode] = sender.PlatformAccountID
	}
	if senderMap["feishu"] != 8 || senderMap["wecom"] != 4 || senderMap["telegram"] != 0 {
		t.Fatalf("unexpected sender backfill: %+v", senderMap)
	}
	if len(senders) != 2 {
		t.Fatalf("expected 2 sender rows, got %d: %+v", len(senders), senders)
	}
}
