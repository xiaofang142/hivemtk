package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestEmployeeNotifySenderBindingMigrationBackfillsTenantDefaults(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t, &model.EmployeeNotifyPreference{}, &model.TenantNotifySender{})
	if database == nil {
		t.Fatal("测试库不可达")
	}
	ctx := context.Background()
	const tenantID = 90160
	cleanup := func() {
		_ = database.Exec("DELETE FROM employee_notify_preferences WHERE tenant_id = ?", tenantID).Error
		_ = database.Exec("DELETE FROM tenant_notify_senders WHERE tenant_id = ?", tenantID).Error
	}
	cleanup()
	t.Cleanup(cleanup)

	senders := []model.TenantNotifySender{
		{TenantID: tenantID, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: 41},
		{TenantID: tenantID, GroupCode: model.LeadNotifyChannelFeishu, PlatformAccountID: 42},
		{TenantID: tenantID, GroupCode: model.LeadNotifyChannelTelegram, PlatformAccountID: 43},
	}
	for i := range senders {
		if err := database.Create(&senders[i]).Error; err != nil {
			t.Fatalf("seed sender: %v", err)
		}
	}
	preferences := []model.EmployeeNotifyPreference{
		{TenantID: tenantID, UserID: 1, Channels: model.JSONStrings{model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu}},
		{TenantID: tenantID, UserID: 2, Channels: model.JSONStrings{model.LeadNotifyChannelInApp}},
	}
	for i := range preferences {
		if err := database.Create(&preferences[i]).Error; err != nil {
			t.Fatalf("seed preference: %v", err)
		}
	}

	migration := NewEmployeeNotifySenderBindingMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	preferences[0].WeComSenderID = 0
	if err := database.Model(&model.EmployeeNotifyPreference{}).
		Where("tenant_id = ? AND user_id = ?", tenantID, 1).
		Updates(map[string]any{"wecom_sender_id": 0, "feishu_sender_id": 0, "telegram_sender_id": 0}).Error; err != nil {
		t.Fatalf("reset preference: %v", err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("second Up (idempotent): %v", err)
	}
	for _, userID := range []uint{1, 2} {
		var stored model.EmployeeNotifyPreference
		if err := database.Where("tenant_id = ? AND user_id = ?", tenantID, userID).First(&stored).Error; err != nil {
			t.Fatalf("load preference %d: %v", userID, err)
		}
		if stored.WeComSenderID != 41 || stored.FeishuSenderID != 42 || stored.TelegramSenderID != 43 {
			t.Fatalf("unexpected backfilled sender ids for user %d: %+v", userID, stored)
		}
	}
	if err := database.Where("tenant_id = ? AND user_id = ?", tenantID, 1).Delete(&model.EmployeeNotifyPreference{}).Error; err != nil {
		t.Fatalf("cleanup preference: %v", err)
	}
}
