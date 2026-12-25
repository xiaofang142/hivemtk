package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
)

type supplyChainProductionChannelTransport struct {
	preferenceFor   func(context.Context, uint) (*model.EmployeeNotifyPreference, error)
	tenantSenderFor func(context.Context, string) (*model.TenantNotifySender, error)
	weComFor        func(context.Context, uint) (*model.AdapterAccount, error)
	feishuFor       func(context.Context, uint) (*model.AdapterAccount, error)
	telegramFor     func(context.Context, uint) (*model.AdapterAccount, error)
	sendInApp       func(context.Context, SupplyChainOutboxSendRequest) error
	sendWeCom       func(context.Context, *model.AdapterAccount, string, string) error
	sendFeishu      func(context.Context, *model.AdapterAccount, string, string) error
	sendTelegram    func(context.Context, *model.AdapterAccount, string, string) error
}

type SupplyChainProductionChannelTransportDependencies struct {
	PreferenceFor   func(context.Context, uint) (*model.EmployeeNotifyPreference, error)
	TenantSenderFor func(context.Context, string) (*model.TenantNotifySender, error)
	WeComFor        func(context.Context, uint) (*model.AdapterAccount, error)
	FeishuFor       func(context.Context, uint) (*model.AdapterAccount, error)
	TelegramFor     func(context.Context, uint) (*model.AdapterAccount, error)
	SendInApp       func(context.Context, SupplyChainOutboxSendRequest) error
	SendWeCom       func(context.Context, *model.AdapterAccount, string, string) error
	SendFeishu      func(context.Context, *model.AdapterAccount, string, string) error
	SendTelegram    func(context.Context, *model.AdapterAccount, string, string) error
}

func NewSupplyChainProductionChannelTransport(dependencies SupplyChainProductionChannelTransportDependencies) SupplyChainProductionChannelTransport {
	return &supplyChainProductionChannelTransport{
		preferenceFor: dependencies.PreferenceFor, tenantSenderFor: dependencies.TenantSenderFor,
		weComFor: dependencies.WeComFor, feishuFor: dependencies.FeishuFor, telegramFor: dependencies.TelegramFor,
		sendInApp: dependencies.SendInApp, sendWeCom: dependencies.SendWeCom,
		sendFeishu: dependencies.SendFeishu, sendTelegram: dependencies.SendTelegram,
	}
}

func (transport *supplyChainProductionChannelTransport) SendSupplyChainNotification(ctx context.Context, request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
	if transport == nil || ctx == nil || request.TenantID == 0 || request.EmployeeUserID == 0 {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "transport_request_invalid"}, nil
	}
	switch request.Channel {
	case SupplyChainNotificationChannelInApp:
		if transport.sendInApp == nil {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "in_app_transport_unavailable"}, nil
		}
		if strings.TrimSpace(request.Title) == "" || strings.TrimSpace(request.Body) == "" {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "in_app_content_invalid"}, nil
		}
		if err := transport.sendInApp(ctx, request); err != nil {
			if GlobalNotifier() == nil {
				return SupplyChainOutboxSendResult{NotSendable: true, Reason: "in_app_notifier_unavailable"}, nil
			}
			return SupplyChainOutboxSendResult{}, err
		}
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	case SupplyChainNotificationChannelWeCom, SupplyChainNotificationChannelFeishu, SupplyChainNotificationChannelTelegram:
	default:
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "notification_channel_unsupported"}, nil
	}
	channel := string(request.Channel)
	identity := strings.TrimSpace(request.ChannelIdentity)
	if identity == "" || transport.preferenceFor == nil {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "employee_identity_unavailable"}, nil
	}
	preference, err := transport.preferenceFor(ctx, request.EmployeeUserID)
	if err != nil || preference == nil {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "employee_preference_unavailable"}, nil
	}
	if !employeePrefIncludes(preference, channel) {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "employee_channel_unsubscribed"}, nil
	}
	accountID := employeeNotifySenderIDForChannel(preference, channel)
	if accountID == 0 && transport.tenantSenderFor != nil {
		sender, senderErr := transport.tenantSenderFor(ctx, channel)
		if senderErr != nil || sender == nil {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "tenant_notify_sender_unavailable"}, nil
		}
		accountID = sender.PlatformAccountID
	}
	if accountID == 0 {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "notification_sender_account_unavailable"}, nil
	}
	content := strings.TrimSpace(request.Title + "\n" + request.Body)
	if content == "" {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "notification_content_invalid"}, nil
	}
	switch request.Channel {
	case SupplyChainNotificationChannelWeCom:
		if transport.weComFor == nil || transport.sendWeCom == nil {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "wecom_transport_unavailable"}, nil
		}
		account, lookupErr := transport.weComFor(ctx, accountID)
		if lookupErr != nil || !leadNotifyWeComCredentialReady(account) {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "wecom_account_unavailable"}, nil
		}
		if sendErr := transport.sendWeCom(ctx, account, identity, content); sendErr != nil {
			return SupplyChainOutboxSendResult{}, fmt.Errorf("wecom supply-chain send failed: %w", sendErr)
		}
	case SupplyChainNotificationChannelFeishu:
		if transport.feishuFor == nil || transport.sendFeishu == nil {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "feishu_transport_unavailable"}, nil
		}
		account, lookupErr := transport.feishuFor(ctx, accountID)
		if lookupErr != nil || !leadNotifyFeishuCredentialReady(account) {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "feishu_account_unavailable"}, nil
		}
		if sendErr := transport.sendFeishu(ctx, account, identity, content); sendErr != nil {
			return SupplyChainOutboxSendResult{}, fmt.Errorf("feishu supply-chain send failed: %w", sendErr)
		}
	case SupplyChainNotificationChannelTelegram:
		if _, parseErr := strconv.ParseInt(identity, 10, 64); parseErr != nil {
			return SupplyChainOutboxSendResult{}, fmt.Errorf("telegram supply-chain recipient identity invalid")
		}
		if transport.telegramFor == nil || transport.sendTelegram == nil {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "telegram_transport_unavailable"}, nil
		}
		account, lookupErr := transport.telegramFor(ctx, accountID)
		if lookupErr != nil || !leadNotifyTelegramCredentialReady(account) {
			return SupplyChainOutboxSendResult{NotSendable: true, Reason: "telegram_account_unavailable"}, nil
		}
		if sendErr := transport.sendTelegram(ctx, account, identity, content); sendErr != nil {
			return SupplyChainOutboxSendResult{}, fmt.Errorf("telegram supply-chain send failed: %w", sendErr)
		}
	}
	return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
}
