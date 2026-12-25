package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/testutil"
)

func TestNotificationIdentityStorageMigrationBackfillsLegacyColumns(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.ChannelGroup{})
	if database == nil {
		t.Fatal("测试库不可达")
	}
	ctx := context.Background()
	const tenantID uint = 90208
	cleanup := func() {
		_ = database.Exec("DELETE FROM system_users WHERE tenant_id = ?", tenantID).Error
		_ = database.Exec("DELETE FROM employee_notify_preferences WHERE tenant_id = ?", tenantID).Error
	}
	cleanup()
	t.Cleanup(cleanup)
	users := []model.SystemUser{
		{TenantID: tenantID, Username: "notify-storage-legacy", Password: "x", WeComUserID: "zhangsan", FeishuOpenID: "ou_legacy", TelegramChatID: "-1001"},
		{TenantID: tenantID, Username: "notify-storage-existing", Password: "x", NotifyIdentities: model.JSONMap{"wecom": "generic"}, WeComUserID: "legacy"},
	}
	for i := range users {
		if err := database.Create(&users[i]).Error; err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	preferences := []model.EmployeeNotifyPreference{
		{TenantID: tenantID, UserID: 1, WeComSenderID: 4, FeishuSenderID: 7, TelegramSenderID: 2},
		{TenantID: tenantID, UserID: 2, SenderBindings: model.JSONUintMap{"wecom": 5}, WeComSenderID: 4},
	}
	for i := range preferences {
		if err := database.Create(&preferences[i]).Error; err != nil {
			t.Fatalf("seed preference: %v", err)
		}
	}

	group := &model.ChannelGroup{TenantID: 0, Code: "wecom", Name: "企业微信自建应用", Direction: "both", OutboundPath: "direct_api", MineMode: "direct", Capabilities: model.JSONMap{"webhook": true}, Enabled: true}
	if err := database.Create(group).Error; err != nil {
		t.Fatalf("seed channel group: %v", err)
	}
	migration := NewNotificationIdentityStorageMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("second Up: %v", err)
	}
	var identityJSON string
	if err := database.Raw("SELECT notify_identities::text FROM system_users WHERE tenant_id = ? AND username = ?", tenantID, "notify-storage-legacy").Scan(&identityJSON).Error; err != nil {
		t.Fatal(err)
	}
	if identityJSON != `{"wecom": "zhangsan", "feishu": "ou_legacy", "telegram": "-1001"}` {
		t.Fatalf("unexpected legacy identity backfill: %s", identityJSON)
	}
	var existingWeCom string
	if err := database.Raw("SELECT notify_identities->>'wecom' FROM system_users WHERE tenant_id = ? AND username = ?", tenantID, "notify-storage-existing").Scan(&existingWeCom).Error; err != nil {
		t.Fatal(err)
	}
	if existingWeCom != "generic" {
		t.Fatalf("existing generic identity overwritten: %s", existingWeCom)
	}
	var senderJSON string
	if err := database.Raw("SELECT sender_bindings::text FROM employee_notify_preferences WHERE tenant_id = ? AND user_id = ?", tenantID, 1).Scan(&senderJSON).Error; err != nil {
		t.Fatal(err)
	}
	if senderJSON != `{"wecom": 4, "feishu": 7, "telegram": 2}` {
		t.Fatalf("unexpected sender binding backfill: %s", senderJSON)
	}
	var existingSender int
	if err := database.Raw("SELECT (sender_bindings->>'wecom')::int FROM employee_notify_preferences WHERE tenant_id = ? AND user_id = ?", tenantID, 2).Scan(&existingSender).Error; err != nil {
		t.Fatal(err)
	}
	if existingSender != 5 {
		t.Fatalf("existing generic sender binding overwritten: %d", existingSender)
	}
	var storedGroup model.ChannelGroup
	if err := database.Where("code = ?", "wecom").First(&storedGroup).Error; err != nil {
		t.Fatal(err)
	}
	if storedGroup.Capabilities["webhook"] != true || storedGroup.Capabilities[channelgroup.CapabilityNotifyExternal] != true || storedGroup.Capabilities[channelgroup.CapabilityNotifySender] != true {
		t.Fatalf("channel group notify capabilities not merged: %+v", storedGroup.Capabilities)
	}
}
