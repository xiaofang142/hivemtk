package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type supplyChainProductionChannelTransport struct {
	preferenceFor   func(context.Context, uint) (*model.EmployeeNotifyPreference, error)
	tenantSenderFor func(context.Context, string) (*model.TenantNotifySender, error)
	weComFor        func(context.Context, uint) (*model.WeComAccount, error)
	feishuFor       func(context.Context, uint) (*model.FeishuAccount, error)
	telegramFor     func(context.Context, uint) (*model.TelegramAccount, error)
	sendInApp       func(context.Context, SupplyChainOutboxSendRequest) error
	sendWeCom       func(context.Context, *model.WeComAccount, string, string) error
	sendFeishu      func(context.Context, *model.FeishuAccount, string, string) error
	sendTelegram    func(context.Context, *model.TelegramAccount, string, string) error
}

func NewSupplyChainProductionChannelTransport(database *gorm.DB) SupplyChainProductionChannelTransport {
	employeeNotify := repository.NewEmployeeNotifyRepositoryWithDB(database)
	weComAccounts := repository.NewWeComAccountRepository()
	weComAccounts.SetDB(context.Background(), database)
	feishuAccounts := repository.NewFeishuAccountRepositoryWithDB(database)
	telegramAccounts := repository.NewTelegramAccountRepositoryWithDB(database)
	feishuMessages := repository.NewFeishuMessageRepositoryWithDB(database)
	feishuIntegration := NewFeishuIntegrationService(feishuAccounts, feishuMessages)
	telegramIntegration := NewTelegramIntegrationService(telegramAccounts)
	weComService := NewWeComService()
	return &supplyChainProductionChannelTransport{
		preferenceFor:   employeeNotify.GetPreference,
		tenantSenderFor: employeeNotify.GetTenantSender,
		weComFor:        weComAccounts.GetByID,
		feishuFor:       feishuAccounts.GetByID,
		telegramFor:     telegramAccounts.GetByID,
		sendInApp: func(ctx context.Context, request SupplyChainOutboxSendRequest) error {
			metadata, err := json.Marshal(struct {
				SchemaVersion  string `json:"schema_version"`
				DeliveryID     uint64 `json:"delivery_id"`
				EventID        string `json:"event_id"`
				NotificationID string `json:"notification_id"`
				PairID         string `json:"pair_id"`
				RecipientID    uint64 `json:"recipient_id"`
			}{
				SchemaVersion:  "hivemtk.supply_chain.v1",
				DeliveryID:     request.DeliveryID,
				EventID:        request.EventID,
				NotificationID: request.NotificationID,
				PairID:         request.PairID,
				RecipientID:    request.RecipientID,
			})
			if err != nil {
				return err
			}
			if !NotifyBusiness(ctx, &model.Notification{
				TenantID: request.TenantID,
				UserID:   request.EmployeeUserID,
				Type:     "supply_chain_lead",
				Title:    request.Title,
				Content:  request.Body,
				Link:     request.DetailLink,
				Source:   model.NotificationSourceLocal,
				Level:    model.NotificationLevelInfo,
				Metadata: string(metadata),
			}) {
				return errors.New("in-app notification notifier unavailable")
			}
			return nil
		},
		sendWeCom: func(ctx context.Context, account *model.WeComAccount, identity, content string) error {
			_, err := weComService.SendAppMessage(ctx, account, &WeComSendMessageRequest{
				ToUser:  identity,
				MsgType: "text",
				Content: content,
			})
			return err
		},
		sendFeishu: func(ctx context.Context, account *model.FeishuAccount, identity, content string) error {
			receiveType := "open_id"
			if strings.HasPrefix(identity, "oc_") {
				receiveType = "chat_id"
			}
			return feishuIntegration.SendMessage(ctx, account.ID, identity, content, receiveType, "")
		},
		sendTelegram: func(ctx context.Context, account *model.TelegramAccount, identity, content string) error {
			chatID, err := strconv.ParseInt(strings.TrimSpace(identity), 10, 64)
			if err != nil || chatID == 0 {
				return errors.New("invalid telegram recipient identity")
			}
			return telegramIntegration.SendMessage(ctx, account.ID, chatID, content)
		},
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
