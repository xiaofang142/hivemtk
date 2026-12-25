package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

func TestSupplyChainProductionChannelTransport_ExternalRequiresPreferenceAndReadyAccount(t *testing.T) {
	ctx := context.Background()
	preference := &model.EmployeeNotifyPreference{
		TenantID:       41,
		UserID:         17,
		Channels:       model.JSONStrings{"wecom"},
		SenderBindings: model.JSONUintMap{"wecom": 9},
	}
	weComAccount := &model.AdapterAccount{TenantID: 41, ID: 9, Status: 1, CorpID: "corp", AgentSecret: "secret", AgentID: 3}
	baseRequest := SupplyChainOutboxSendRequest{
		TenantID:        41,
		EmployeeUserID:  17,
		Channel:         SupplyChainNotificationChannelWeCom,
		ChannelIdentity: "employee-17",
		Title:           "安全待办",
		Body:            "请查看线索",
	}
	sent := 0
	transport := &supplyChainProductionChannelTransport{
		preferenceFor: func(context.Context, uint) (*model.EmployeeNotifyPreference, error) {
			return preference, nil
		},
		tenantSenderFor: func(context.Context, string) (*model.TenantNotifySender, error) {
			return &model.TenantNotifySender{PlatformAccountID: 8}, nil
		},
		weComFor: func(_ context.Context, accountID uint) (*model.AdapterAccount, error) {
			if accountID != 9 {
				t.Fatalf("expected preference sender override 9, got %d", accountID)
			}
			return weComAccount, nil
		},
		sendWeCom: func(_ context.Context, account *model.AdapterAccount, identity, content string) error {
			sent++
			if account.ID != 9 || identity != "employee-17" || content == "" {
				t.Fatal("unexpected wecom send arguments")
			}
			return nil
		},
	}
	result, err := transport.SendSupplyChainNotification(ctx, baseRequest)
	if err != nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeAccepted || sent != 1 {
		t.Fatalf("expected accepted wecom send, result=%+v err=%v sent=%d", result, err, sent)
	}

	preference.Channels = model.JSONStrings{"feishu"}
	result, err = transport.SendSupplyChainNotification(ctx, baseRequest)
	if err != nil || !result.NotSendable || result.Reason != "employee_channel_unsubscribed" || sent != 1 {
		t.Fatalf("unsubscribed channel must not send, result=%+v err=%v sent=%d", result, err, sent)
	}

	preference.Channels = model.JSONStrings{"wecom"}
	weComAccount.AgentSecret = ""
	result, err = transport.SendSupplyChainNotification(ctx, baseRequest)
	if err != nil || !result.NotSendable || result.Reason != "wecom_account_unavailable" || sent != 1 {
		t.Fatalf("unready account must not send, result=%+v err=%v sent=%d", result, err, sent)
	}

	weComAccount.AgentSecret = "secret"
	transport.sendWeCom = func(context.Context, *model.AdapterAccount, string, string) error {
		return errors.New("synthetic transport failure")
	}
	result, err = transport.SendSupplyChainNotification(ctx, baseRequest)
	if err == nil || !result.NotSendable && result.Outcome != "" {
		t.Fatalf("transport failures must be returned with empty outcome, result=%+v err=%v", result, err)
	}
}

func TestSupplyChainProductionChannelTransport_ExternalFallbackTenantSenderAndFeishuTelegram(t *testing.T) {
	ctx := context.Background()
	feishuAccount := &model.AdapterAccount{TenantID: 41, ID: 22, Status: 1, AppID: "app", AppSecret: "secret"}
	telegramAccount := &model.AdapterAccount{TenantID: 41, ID: 23, Status: 1, BotToken: "token"}
	preference := &model.EmployeeNotifyPreference{TenantID: 41, UserID: 17, Channels: model.JSONStrings{"feishu", "telegram"}}
	requests := 0
	transport := &supplyChainProductionChannelTransport{
		preferenceFor: func(context.Context, uint) (*model.EmployeeNotifyPreference, error) { return preference, nil },
		tenantSenderFor: func(_ context.Context, channel string) (*model.TenantNotifySender, error) {
			if channel == "feishu" {
				return &model.TenantNotifySender{PlatformAccountID: 22}, nil
			}
			return &model.TenantNotifySender{PlatformAccountID: 23}, nil
		},
		feishuFor: func(_ context.Context, accountID uint) (*model.AdapterAccount, error) {
			requests++
			if accountID != 22 {
				t.Fatalf("expected feishu account 22, got %d", accountID)
			}
			return feishuAccount, nil
		},
		telegramFor: func(_ context.Context, accountID uint) (*model.AdapterAccount, error) {
			requests++
			if accountID != 23 {
				t.Fatalf("expected telegram account 23, got %d", accountID)
			}
			return telegramAccount, nil
		},
		sendFeishu:   func(context.Context, *model.AdapterAccount, string, string) error { return nil },
		sendTelegram: func(context.Context, *model.AdapterAccount, string, string) error { return nil },
	}
	request := SupplyChainOutboxSendRequest{
		TenantID:       41,
		EmployeeUserID: 17,
		Title:          "安全待办",
		Body:           "请查看线索",
	}
	request.Channel = SupplyChainNotificationChannelFeishu
	request.ChannelIdentity = "ou_synthetic"
	result, err := transport.SendSupplyChainNotification(ctx, request)
	if err != nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeAccepted {
		t.Fatalf("expected feishu accepted, result=%+v err=%v", result, err)
	}
	request.Channel = SupplyChainNotificationChannelTelegram
	request.ChannelIdentity = "123456"
	result, err = transport.SendSupplyChainNotification(ctx, request)
	if err != nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeAccepted {
		t.Fatalf("expected telegram accepted, result=%+v err=%v", result, err)
	}
	if requests != 2 {
		t.Fatalf("expected two account lookups, got %d", requests)
	}
	request.Channel = SupplyChainNotificationChannelTelegram
	request.ChannelIdentity = "not-a-chat-id"
	result, err = transport.SendSupplyChainNotification(ctx, request)
	if err == nil || result.Outcome != "" {
		t.Fatalf("invalid recipient identity must fail send without accepted outcome, result=%+v err=%v", result, err)
	}
}

func TestSupplyChainProductionChannelTransport_InAppAndClosedDefaults(t *testing.T) {
	ctx := context.Background()
	request := SupplyChainOutboxSendRequest{TenantID: 41, EmployeeUserID: 17, Channel: SupplyChainNotificationChannelInApp, Title: "待办", Body: "正文"}
	transport := &supplyChainProductionChannelTransport{}
	result, err := transport.SendSupplyChainNotification(ctx, request)
	if err != nil || !result.NotSendable || result.Reason != "in_app_transport_unavailable" {
		t.Fatalf("missing in-app transport must not send, result=%+v err=%v", result, err)
	}
	delivered := 0
	transport.sendInApp = func(ctx context.Context, request SupplyChainOutboxSendRequest) error {
		delivered++
		if request.Title != "待办" || request.Body != "正文" || ctx == nil {
			t.Fatal("unexpected in-app request")
		}
		return nil
	}
	result, err = transport.SendSupplyChainNotification(ctx, request)
	if err != nil || result.NotSendable || result.Outcome != SupplyChainDeliveryOutcomeAccepted || delivered != 1 {
		t.Fatalf("expected in-app accepted, result=%+v err=%v delivered=%d", result, err, delivered)
	}
	sender := NewSupplyChainConfiguredChannelSender(SupplyChainConfiguredChannelSenderConfig{})
	result, err = sender.Send(ctx, SupplyChainOutboxSendRequest{Channel: SupplyChainNotificationChannelInApp})
	if err != nil || !result.NotSendable || result.Reason != "production_channel_disabled" {
		t.Fatalf("production sender must default disabled, result=%+v err=%v", result, err)
	}
	request.Channel = SupplyChainNotificationTemplateChannel("unsupported")
	result, err = transport.SendSupplyChainNotification(ctx, SupplyChainOutboxSendRequest{TenantID: 41, EmployeeUserID: 17, Channel: request.Channel})
	if err != nil || !result.NotSendable || result.Reason != "notification_channel_unsupported" {
		t.Fatalf("unsupported channel must not send, result=%+v err=%v", result, err)
	}
}
