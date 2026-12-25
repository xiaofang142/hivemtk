package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestClearSenderReferencesRemovesTenantSenderAndEmployeeOverride(t *testing.T) {
	database := testutil.NewTestDB(t, &model.EmployeeNotifyPreference{}, &model.TenantNotifySender{})
	const tenantID uint = 18
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	systemCtx := tenant.WithSystemScope(context.Background())

	prefs := []model.EmployeeNotifyPreference{
		{TenantID: tenantID, UserID: 18, SenderBindings: model.JSONUintMap{"wecom": 4, "feishu": 7, "telegram": 2}},
		{TenantID: tenantID, UserID: 155, SenderBindings: model.JSONUintMap{"wecom": 4}},
		{TenantID: tenantID, UserID: 156, SenderBindings: model.JSONUintMap{"wecom": 5, "feishu": 7, "telegram": 2}},
		{TenantID: 99, UserID: 18, SenderBindings: model.JSONUintMap{"wecom": 4, "feishu": 7, "telegram": 2}},
		{TenantID: tenantID, UserID: 157, SenderBindings: model.JSONUintMap{"wecom": 4, "feishu": 7, "telegram": 2}},
	}
	for i := range prefs {
		if err := database.WithContext(systemCtx).Create(&prefs[i]).Error; err != nil {
			t.Fatalf("seed preference %d: %v", i, err)
		}
	}
	senders := []model.TenantNotifySender{
		{TenantID: tenantID, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: 4},
		{TenantID: tenantID, GroupCode: model.LeadNotifyChannelFeishu, PlatformAccountID: 7},
		{TenantID: 99, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: 4},
	}
	for i := range senders {
		if err := database.WithContext(systemCtx).Create(&senders[i]).Error; err != nil {
			t.Fatalf("seed sender %d: %v", i, err)
		}
	}

	repo := NewEmployeeNotifyRepositoryWithDB(database)
	if err := repo.ClearSenderReferences(ctx, model.LeadNotifyChannelWeCom, 4); err != nil {
		t.Fatalf("ClearSenderReferences: %v", err)
	}

	var remainingSenders []model.TenantNotifySender
	if err := database.WithContext(systemCtx).Order("tenant_id ASC, group_code ASC").Find(&remainingSenders).Error; err != nil {
		t.Fatal(err)
	}
	if len(remainingSenders) != 2 {
		t.Fatalf("expected tenant and feishu senders to remain, got %+v", remainingSenders)
	}
	for _, sender := range remainingSenders {
		if sender.TenantID == tenantID && sender.GroupCode == model.LeadNotifyChannelWeCom {
			t.Fatalf("deleted sender reference remained: %+v", sender)
		}
	}

	var updated []model.EmployeeNotifyPreference
	if err := database.WithContext(systemCtx).Order("tenant_id ASC, user_id ASC").Find(&updated).Error; err != nil {
		t.Fatal(err)
	}
	byKey := map[[2]uint]model.EmployeeNotifyPreference{}
	for _, pref := range updated {
		byKey[[2]uint{pref.TenantID, pref.UserID}] = pref
	}
	pref18 := byKey[[2]uint{tenantID, 18}]
	if model.EmployeeNotifySenderBinding(&pref18, model.LeadNotifyChannelWeCom) != 0 || model.EmployeeNotifySenderBinding(&pref18, model.LeadNotifyChannelFeishu) != 7 || model.EmployeeNotifySenderBinding(&pref18, model.LeadNotifyChannelTelegram) != 2 {
		t.Fatalf("expected only wecom override cleared: %+v", pref18.SenderBindings)
	}
	pref155 := byKey[[2]uint{tenantID, 155}]
	if model.EmployeeNotifySenderBinding(&pref155, model.LeadNotifyChannelWeCom) != 0 {
		t.Fatalf("expected matching tenant user override cleared: %+v", pref155.SenderBindings)
	}
	pref156 := byKey[[2]uint{tenantID, 156}]
	if model.EmployeeNotifySenderBinding(&pref156, model.LeadNotifyChannelWeCom) != 5 || model.EmployeeNotifySenderBinding(&pref156, model.LeadNotifyChannelFeishu) != 7 {
		t.Fatalf("unrelated override should remain: %+v", pref156.SenderBindings)
	}
	prefOther := byKey[[2]uint{99, 18}]
	if model.EmployeeNotifySenderBinding(&prefOther, model.LeadNotifyChannelWeCom) != 4 || model.EmployeeNotifySenderBinding(&prefOther, model.LeadNotifyChannelFeishu) != 7 {
		t.Fatalf("other tenant override should remain: %+v", prefOther.SenderBindings)
	}
	genericPref := byKey[[2]uint{tenantID, 157}]
	if model.EmployeeNotifySenderBinding(&genericPref, model.LeadNotifyChannelWeCom) != 0 || model.EmployeeNotifySenderBinding(&genericPref, model.LeadNotifyChannelFeishu) != 7 || model.EmployeeNotifySenderBinding(&genericPref, model.LeadNotifyChannelTelegram) != 2 {
		t.Fatalf("generic sender binding must clear only matching channel: %+v", genericPref.SenderBindings)
	}

	if err := repo.ClearSenderReferences(ctx, "unsupported", 4); err == nil {
		t.Fatal("expected invalid channel error")
	}
	if err := repo.ClearSenderReferences(ctx, model.LeadNotifyChannelWeCom, 0); err == nil {
		t.Fatal("expected invalid account id error")
	}
}
