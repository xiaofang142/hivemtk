package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func employeeNotifySenderTestDB(t *testing.T) (*EmployeeNotifyService, *gorm.DB) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.TenantNotifySender{}, &model.AdapterAccount{}, &model.AdapterAccount{}, &model.AdapterAccount{})
	return NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(database), repository.NewSystemUserRepository()), database
}

func TestUpdateUserSettingsPersistsPerEmployeeSenderBinding(t *testing.T) {
	svc, database := employeeNotifySenderTestDB(t)
	const tenantID uint = 51
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	user := &model.SystemUser{TenantID: tenantID, Username: "sender-binding-user", Password: "secret", Role: "staff", Status: 1, Enabled: true}
	if err := database.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	wecomAccount := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", Status: 1}
	if err := database.Create(wecomAccount).Error; err != nil {
		t.Fatal(err)
	}
	disabledWeCom := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-disabled", CorpSecret: "corp-secret", AgentID: 101, AgentSecret: "agent-secret", Status: 1}
	if err := database.Create(disabledWeCom).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.AdapterAccount{}).Where("id = ?", disabledWeCom.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	senderID := wecomAccount.ID
	settings, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:       []string{model.LeadNotifyChannelInApp},
		EventTypes:     []string{model.EmployeeNotifyEventLeadDiscovery},
		SenderBindings: map[string]uint{model.LeadNotifyChannelWeCom: senderID},
	})
	if err != nil {
		t.Fatalf("update sender binding: %v", err)
	}
	if settings.SenderBindings[model.LeadNotifyChannelWeCom] != wecomAccount.ID || settings.SenderBindings[model.LeadNotifyChannelFeishu] != 0 || settings.SenderBindings[model.LeadNotifyChannelTelegram] != 0 {
		t.Fatalf("unexpected sender settings: %+v", settings)
	}
	preserved, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:   []string{model.LeadNotifyChannelInApp},
		EventTypes: []string{model.EmployeeNotifyEventLeadDiscovery},
	})
	if err != nil {
		t.Fatalf("update without sender fields: %v", err)
	}
	if preserved.SenderBindings[model.LeadNotifyChannelWeCom] != wecomAccount.ID {
		t.Fatalf("omitted sender field should preserve binding: %+v", preserved)
	}
	unavailableID := disabledWeCom.ID
	if _, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:       []string{model.LeadNotifyChannelInApp},
		EventTypes:     []string{model.EmployeeNotifyEventLeadDiscovery},
		SenderBindings: map[string]uint{model.LeadNotifyChannelWeCom: unavailableID},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for disabled sender, got %v", err)
	}
	cleared, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:       []string{model.LeadNotifyChannelInApp},
		EventTypes:     []string{model.EmployeeNotifyEventLeadDiscovery},
		SenderBindings: map[string]uint{model.LeadNotifyChannelWeCom: 0},
	})
	if err != nil {
		t.Fatalf("clear sender binding: %v", err)
	}
	if cleared.SenderBindings[model.LeadNotifyChannelWeCom] != 0 {
		t.Fatalf("sender binding should clear to zero: %+v", cleared)
	}
	rejectedID := wecomAccount.ID
	_, err = svc.UpdateSelfSettings(ctx, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:       []string{model.LeadNotifyChannelInApp},
		EventTypes:     []string{model.EmployeeNotifyEventLeadDiscovery},
		SenderBindings: map[string]uint{model.LeadNotifyChannelWeCom: rejectedID},
	})
	if !errors.Is(err, ErrInvalidInput) || !strings.Contains(err.Error(), "仅管理员可修改通知发送应用") {
		t.Fatalf("self update must reject sender binding changes with updated terminology, got %v", err)
	}
	boundID := wecomAccount.ID
	if _, err := svc.UpdateUserSettings(ctx, 999, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:       []string{model.LeadNotifyChannelInApp},
		EventTypes:     []string{model.EmployeeNotifyEventLeadDiscovery},
		SenderBindings: map[string]uint{model.LeadNotifyChannelWeCom: boundID},
	}); err != nil {
		t.Fatalf("admin update binding: %v", err)
	}
	selfSaved, err := svc.UpdateSelfSettings(ctx, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:   []string{model.LeadNotifyChannelInApp},
		EventTypes: []string{model.EmployeeNotifyEventLeadDiscovery},
	})
	if err != nil {
		t.Fatalf("self update without sender fields: %v", err)
	}
	if selfSaved.SenderBindings[model.LeadNotifyChannelWeCom] != wecomAccount.ID {
		t.Fatalf("self update must preserve admin sender binding: %+v", selfSaved)
	}
}
