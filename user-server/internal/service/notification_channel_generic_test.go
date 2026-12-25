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

func TestNotificationResponseDTOsUseGenericFieldsOnly(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeOf(EmployeeNotifySettings{}),
		reflect.TypeOf(TenantNotifySettings{}),
		reflect.TypeOf(EmployeeNotifyIdentityOptions{}),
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

func TestEmployeeNotifyGenericAndLegacySettingsShareGenericStorage(t *testing.T) {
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
	if storedUser.WeComUserID != "zhangsan" || model.SystemUserNotifyIdentity(&storedUser, channelgroup.CodeWeCom) != "zhangsan" {
		t.Fatalf("legacy identity mirror mismatch: %+v", storedUser.NotifyIdentities)
	}
	var storedPref model.EmployeeNotifyPreference
	if err := database.Where("tenant_id = ? AND user_id = ?", tenantID, user.ID).First(&storedPref).Error; err != nil {
		t.Fatal(err)
	}
	if storedPref.WeComSenderID != senderID || model.EmployeeNotifySenderBinding(&storedPref, channelgroup.CodeWeCom) != senderID {
		t.Fatalf("legacy sender mirror mismatch: %+v", storedPref.SenderBindings)
	}
	legacyTelegram := " -1001 "
	legacySenderCleared := uint(0)
	legacy, err := svc.UpdateUserSettings(ctx, user.ID, user.ID, &UpdateEmployeeNotifySettingsRequest{
		Channels:         []string{channelgroup.CodeWeCom, model.LeadNotifyChannelInApp},
		EventTypes:       []string{model.EmployeeNotifyEventLeadDiscovery},
		TelegramChatID:   &legacyTelegram,
		WeComSenderID:    &legacySenderCleared,
		FeishuOpenID:     nil,
		NotifyIdentities: nil,
	})
	if err != nil {
		t.Fatalf("legacy update: %v", err)
	}
	if legacy.NotifyIdentities[channelgroup.CodeTelegram] != "-1001" || legacy.NotifyIdentities[channelgroup.CodeWeCom] != "zhangsan" {
		t.Fatalf("legacy identity parse mismatch: %+v", legacy.NotifyIdentities)
	}
	if legacy.SenderBindings[channelgroup.CodeWeCom] != 0 {
		t.Fatalf("legacy sender clear mismatch: %+v", legacy.SenderBindings)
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

func TestTenantNotifySettingsUseGenericSenderMapAndLegacyRequests(t *testing.T) {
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
		SenderBindings: map[string]uint{channelgroup.CodeWeCom: wecomAccount.ID},
		Feishu:         &feishuAccount.ID,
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
