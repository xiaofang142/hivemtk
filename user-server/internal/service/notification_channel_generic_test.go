package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
)

func TestNotificationExternalChannelsDeriveFromGroupCapabilities(t *testing.T) {
	codes := notificationExternalChannelCodes()
	if len(codes) != 3 {
		t.Fatalf("external channel codes=%v", codes)
	}
	for _, code := range []string{channelgroup.CodeWeCom, channelgroup.CodeFeishu, channelgroup.CodeTelegram} {
		if !isSupportedLeadNotifyChannel(code) || !isExternalLeadNotifyChannel(code) {
			t.Fatalf("configured notify group %s must be external and supported", code)
		}
		if leadNotifyChannelLabel(code) != channelgroup.GroupName(code) {
			t.Fatalf("label for %s must come from channel group config", code)
		}
	}
	if !isInternalLeadNotifyChannel(model.LeadNotifyChannelInApp) {
		t.Fatal("in-app channel must remain internal")
	}
	if isSupportedLeadNotifyChannel("wecomcs") {
		t.Fatal("group without notify_external capability must not be a notification channel")
	}
	if leadNotifyChannelIdentityGapSuffix(channelgroup.CodeFeishu) == "" {
		t.Fatal("external notify group must expose an identity gap hint")
	}
}

func TestNotificationDTOsUseGenericFieldsOnly(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeOf(EmployeeNotifySettings{}),
		reflect.TypeOf(TenantNotifySettings{}),
		reflect.TypeOf(EmployeeNotifyIdentityOptions{}),
		reflect.TypeOf(UpdateEmployeeNotifySettingsRequest{}),
		reflect.TypeOf(UpdateTenantNotifySettingsRequest{}),
	} {
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			jsonKey := strings.Split(field.Tag.Get("json"), ",")[0]
			for _, brandKey := range []string{"wecom", "feishu", "telegram", "wecom_user_id", "feishu_open_id", "telegram_chat_id", "wecom_sender_id", "feishu_sender_id", "telegram_sender_id"} {
				if jsonKey == brandKey {
					t.Fatalf("%s.%s exposes brand-specific json field %q", typ.Name(), field.Name, jsonKey)
				}
			}
		}
	}
}

func TestNotificationRequestsIgnoreLegacyBrandFields(t *testing.T) {
	var employeeReq UpdateEmployeeNotifySettingsRequest
	if err := json.Unmarshal([]byte(`{"channels":["in_app"],"notify_identities":{"wecom":"generic"},"sender_bindings":{"wecom":2},"wecom_user_id":"legacy","feishu_open_id":"legacy","telegram_chat_id":"legacy","wecom_sender_id":9,"feishu_sender_id":9,"telegram_sender_id":9}`), &employeeReq); err != nil {
		t.Fatal(err)
	}
	if len(employeeReq.NotifyIdentities) != 1 || employeeReq.NotifyIdentities["wecom"] != "generic" || len(employeeReq.SenderBindings) != 1 || employeeReq.SenderBindings["wecom"] != 2 {
		t.Fatalf("generic request fields mismatch: %+v", employeeReq)
	}
	var tenantReq UpdateTenantNotifySettingsRequest
	if err := json.Unmarshal([]byte(`{"sender_bindings":{"wecom":4},"wecom":9,"feishu":9,"telegram":9}`), &tenantReq); err != nil {
		t.Fatal(err)
	}
	if len(tenantReq.SenderBindings) != 1 || tenantReq.SenderBindings["wecom"] != 4 {
		t.Fatalf("tenant generic sender map mismatch: %+v", tenantReq)
	}
}

func TestEmployeeNotifyGenericSettingsUseGenericStorage(t *testing.T) {
	svc, database := identityOptionsTestDB(t)
	const tenantID uint = 61
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	user := &model.SystemUser{TenantID: tenantID, Username: "generic-notify-user", Password: "secret", Role: "staff", Status: 1, Enabled: true}
	if err := database.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	wecomAccount := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-generic", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", Status: 1}
	if err := database.Create(wecomAccount).Error; err != nil {
		t.Fatal(err)
	}
	senderID := wecomAccount.ID
	settings, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{channelgroup.CodeWeCom, model.LeadNotifyChannelInApp},
		EventTypes:       []string{model.EmployeeNotifyEventLeadDiscovery},
		NotifyIdentities: map[string]string{channelgroup.CodeWeCom: " zhangsan "},
		SenderBindings:   map[string]uint{channelgroup.CodeWeCom: senderID},
	})
	if err != nil {
		t.Fatalf("update generic settings: %v", err)
	}
	if settings.NotifyIdentities[channelgroup.CodeWeCom] != "zhangsan" {
		t.Fatalf("generic identity missing: %+v", settings.NotifyIdentities)
	}
	if settings.SenderBindings[channelgroup.CodeWeCom] != senderID {
		t.Fatalf("generic sender binding missing: %+v", settings.SenderBindings)
	}
	if !settings.ChannelReady[model.LeadNotifyChannelInApp] || !settings.ChannelReady[channelgroup.CodeWeCom] {
		t.Fatalf("selected channels should be ready: %+v", settings.ChannelReady)
	}
	var storedUser model.SystemUser
	if err := database.First(&storedUser, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if model.SystemUserNotifyIdentity(&storedUser, channelgroup.CodeWeCom) != "zhangsan" || storedUser.NotifyIdentities["wecom"] != "zhangsan" {
		t.Fatalf("generic identity storage mismatch: %+v", storedUser.NotifyIdentities)
	}
	var storedPref model.EmployeeNotifyPreference
	if err := database.Where("tenant_id = ? AND user_id = ?", tenantID, user.ID).First(&storedPref).Error; err != nil {
		t.Fatal(err)
	}
	if model.EmployeeNotifySenderBinding(&storedPref, channelgroup.CodeWeCom) != senderID || storedPref.SenderBindings["wecom"] != senderID {
		t.Fatalf("generic sender storage mismatch: %+v", storedPref.SenderBindings)
	}
	updated, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{channelgroup.CodeWeCom, model.LeadNotifyChannelInApp},
		EventTypes:       []string{model.EmployeeNotifyEventLeadDiscovery},
		NotifyIdentities: map[string]string{channelgroup.CodeTelegram: " -1001 "},
		SenderBindings:   map[string]uint{channelgroup.CodeWeCom: 0},
	})
	if err != nil {
		t.Fatalf("update generic settings again: %v", err)
	}
	if updated.NotifyIdentities[channelgroup.CodeTelegram] != "-1001" || updated.NotifyIdentities[channelgroup.CodeWeCom] != "zhangsan" {
		t.Fatalf("generic identity update mismatch: %+v", updated.NotifyIdentities)
	}
	if updated.SenderBindings[channelgroup.CodeWeCom] != 0 {
		t.Fatalf("generic sender clear mismatch: %+v", updated.SenderBindings)
	}
	if _, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{model.LeadNotifyChannelInApp},
		NotifyIdentities: map[string]string{channelgroup.CodeTelegram: "not-int"},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid generic identity must fail validation, got %v", err)
	}
	if _, err := svc.UpdateSelfSettings(ctx, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{model.LeadNotifyChannelInApp},
		SenderBindings:   map[string]uint{channelgroup.CodeWeCom: senderID},
		NotifyIdentities: nil,
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("self update must reject generic sender binding changes, got %v", err)
	}
}

func TestTenantNotifySettingsUseGenericSenderMap(t *testing.T) {
	svc, database := identityOptionsTestDB(t)
	const tenantID uint = 62
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	wecomAccount := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", Status: 1}
	feishuAccount := &model.AdapterAccount{TenantID: tenantID, AccountName: "tenant-feishu", AppID: "cli_tenant", AppSecret: "secret", Status: 1}
	if err := database.Create(wecomAccount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(feishuAccount).Error; err != nil {
		t.Fatal(err)
	}
	settings, err := svc.UpdateTenantSettings(ctx, 1, &UpdateTenantNotifySettingsRequest{
		SenderBindings: map[string]uint{channelgroup.CodeWeCom: wecomAccount.ID, channelgroup.CodeFeishu: feishuAccount.ID},
	})
	if err != nil {
		t.Fatalf("update tenant senders: %v", err)
	}
	if settings.Selected[channelgroup.CodeWeCom] != wecomAccount.ID || settings.Selected[channelgroup.CodeFeishu] != feishuAccount.ID {
		t.Fatalf("generic selected senders mismatch: %+v", settings.Selected)
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, brandKey := range []string{"wecom", "feishu", "telegram"} {
		if _, exists := decoded[brandKey]; exists {
			t.Fatalf("tenant settings must not expose top-level brand field %s: %s", brandKey, encoded)
		}
	}
}
