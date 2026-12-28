package service

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func employeeNotifyTransactionTestDB(t *testing.T) (*EmployeeNotifyService, *gorm.DB, context.Context, *model.SystemUser) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.TenantNotifySender{}, &model.AdapterAccount{})
	const tenantID uint = 77
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	user := &model.SystemUser{
		TenantID:         tenantID,
		Username:         "employee-notify-transaction",
		Password:         "secret",
		Role:             "staff",
		Status:           1,
		Enabled:          true,
		NotifyIdentities: model.JSONMap{"wecom": "before"},
	}
	if err := database.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	return NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(database), repository.NewSystemUserRepository()), database, ctx, user
}

func TestUpdateUserSettingsRollsBackIdentityWhenPreferenceWriteFails(t *testing.T) {
	svc, database, ctx, user := employeeNotifyTransactionTestDB(t)
	failure := errors.New("preference write failed")
	if err := database.Callback().Create().Before("gorm:create").Register("employee_notify_test_fail_preference_create", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "employee_notify_preferences" {
			tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}

	_, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{model.LeadNotifyChannelInApp},
		EventTypes:       []string{model.EmployeeNotifyEventLeadDiscovery},
		NotifyIdentities: map[string]string{"wecom": "after"},
	})
	if !errors.Is(err, failure) {
		t.Fatalf("expected preference write failure, got %v", err)
	}
	var stored model.SystemUser
	if err := database.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got := model.SystemUserNotifyIdentity(&stored, "wecom"); got != "before" {
		t.Fatalf("identity changed after preference failure: %q", got)
	}
}

func TestUpdateUserSettingsRollsBackOnReadbackFailure(t *testing.T) {
	svc, database, ctx, user := employeeNotifyTransactionTestDB(t)
	if err := database.Create(&model.EmployeeNotifyPreference{
		TenantID:   user.TenantID,
		UserID:     user.ID,
		Channels:   model.JSONStrings{model.LeadNotifyChannelInApp},
		EventTypes: model.JSONStrings{model.EmployeeNotifyEventLeadDiscovery},
		UpdatedBy:  user.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	failure := errors.New("preference readback failed")
	var preferenceReads int
	if err := database.Callback().Query().After("gorm:query").Register("employee_notify_test_fail_preference_readback", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "employee_notify_preferences" {
			preferenceReads++
			if preferenceReads >= 2 {
				tx.AddError(failure)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}

	_, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{model.LeadNotifyChannelWeCom},
		EventTypes:       []string{model.EmployeeNotifyEventLeadDiscovery},
		NotifyIdentities: map[string]string{"wecom": "after"},
	})
	if !errors.Is(err, failure) {
		t.Fatalf("expected preference readback failure, got %v", err)
	}
	if err := database.Callback().Query().Remove("employee_notify_test_fail_preference_readback"); err != nil {
		t.Fatal(err)
	}
	var storedUser model.SystemUser
	if err := database.First(&storedUser, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got := model.SystemUserNotifyIdentity(&storedUser, "wecom"); got != "before" {
		t.Fatalf("identity changed after readback failure: %q", got)
	}
	var storedPref model.EmployeeNotifyPreference
	if err := database.Where("tenant_id = ? AND user_id = ?", user.TenantID, user.ID).First(&storedPref).Error; err != nil {
		t.Fatal(err)
	}
	if len(storedPref.Channels) != 1 || storedPref.Channels[0] != model.LeadNotifyChannelInApp {
		t.Fatalf("preference changed after readback failure: %+v", storedPref)
	}
}
