package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

const employeeNotifySenderDisabled = "账号已停用"

type weComNotificationAdapter struct{}
type feishuNotificationAdapter struct{}
type telegramNotificationAdapter struct{}

func (weComNotificationAdapter) normalizeIdentity(raw string) string {
	identity := strings.TrimSpace(raw)
	if !strings.EqualFold(identity, "@all") && !strings.ContainsAny(identity, "|:") {
		return identity
	}
	return ""
}

func (weComNotificationAdapter) validateIdentity(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || (weComNotificationAdapter{}).normalizeIdentity(value) == value {
		return nil
	}
	return errors.New("企业微信通知身份格式不正确")
}

func (weComNotificationAdapter) identityGapSuffix() string { return "缺有效企微 userid" }

func (weComNotificationAdapter) credential(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
	acc, err := repository.NewAdapterAccountRepository("wecom").GetByID(ctx, credentialID)
	if err == nil && acc != nil && acc.ID == credentialID {
		return acc.TenantID, leadNotifyWeComCredentialReady(acc), nil
	}
	return 0, false, err
}

func (weComNotificationAdapter) senderOptions(ctx context.Context, svc *EmployeeNotifyService, channel string) ([]NotifySenderOption, error) {
	accounts, err := svc.prefs.ListWeComAccounts(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]NotifySenderOption, 0, len(accounts))
	for i := range accounts {
		acc := &accounts[i]
		ready := leadNotifyWeComCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "企业微信应用认证信息不完整")
		name := strings.TrimSpace(acc.CorpID)
		if name == "" {
			name = fmt.Sprintf("企业微信 #%d", acc.ID)
		}
		name = fmt.Sprintf("%s / 应用 %d", name, acc.AgentID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: channel, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	return options, nil
}

func (weComNotificationAdapter) validateSender(ctx context.Context, svc *EmployeeNotifyService, accountID uint) (bool, bool, string, error) {
	accounts, err := svc.prefs.ListWeComAccounts(ctx)
	if err != nil {
		return false, false, "", err
	}
	for i := range accounts {
		if accounts[i].ID == accountID {
			return true, leadNotifyWeComCredentialReady(&accounts[i]), "企业微信发送应用不可用，请检查启用状态和认证信息", nil
		}
	}
	return false, false, "", nil
}

func (weComNotificationAdapter) identityOptions(ctx context.Context, svc *EmployeeNotifyService, _ string, overrideID uint, tenantSender *model.TenantNotifySender, _ []*model.SystemUser) (NotifyIdentityChannelOptions, error) {
	return svc.weComIdentityOptions(ctx, overrideID, tenantSender), nil
}

func (weComNotificationAdapter) send(ctx context.Context, item *model.LeadNotifyOutbox) error {
	return sendLeadNotifyWeCom(ctx, item)
}

func (feishuNotificationAdapter) normalizeIdentity(raw string) string {
	identity := strings.TrimSpace(raw)
	if !strings.Contains(identity, ":") && !strings.HasPrefix(identity, "oc_") {
		return identity
	}
	return ""
}

func (feishuNotificationAdapter) validateIdentity(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || (feishuNotificationAdapter{}).normalizeIdentity(value) == value {
		return nil
	}
	return errors.New("飞书通知身份格式不正确")
}

func (feishuNotificationAdapter) identityGapSuffix() string { return "缺有效飞书 open_id" }

func (feishuNotificationAdapter) credential(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
	acc, err := repository.NewAdapterAccountRepository("feishu").GetByID(ctx, credentialID)
	if err == nil && acc != nil && acc.ID == credentialID {
		return acc.TenantID, leadNotifyFeishuCredentialReady(acc), nil
	}
	return 0, false, err
}

func (feishuNotificationAdapter) senderOptions(ctx context.Context, svc *EmployeeNotifyService, channel string) ([]NotifySenderOption, error) {
	accounts, err := svc.prefs.ListFeishuAccounts(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]NotifySenderOption, 0, len(accounts))
	for i := range accounts {
		acc := &accounts[i]
		ready := leadNotifyFeishuCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "飞书应用凭据未配置完整")
		name := notifySenderAccountName(acc.AccountName, "飞书应用", acc.ID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: channel, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	return options, nil
}

func (feishuNotificationAdapter) validateSender(ctx context.Context, svc *EmployeeNotifyService, accountID uint) (bool, bool, string, error) {
	accounts, err := svc.prefs.ListFeishuAccounts(ctx)
	if err != nil {
		return false, false, "", err
	}
	for i := range accounts {
		if accounts[i].ID == accountID {
			return true, leadNotifyFeishuCredentialReady(&accounts[i]), "飞书发送应用不可用，请检查启用状态和凭据", nil
		}
	}
	return false, false, "", nil
}

func (feishuNotificationAdapter) identityOptions(ctx context.Context, svc *EmployeeNotifyService, _ string, overrideID uint, tenantSender *model.TenantNotifySender, users []*model.SystemUser) (NotifyIdentityChannelOptions, error) {
	return svc.feishuIdentityOptions(ctx, overrideID, tenantSender, users), nil
}

func (feishuNotificationAdapter) send(ctx context.Context, item *model.LeadNotifyOutbox) error {
	return sendLeadNotifyFeishu(ctx, item)
}

func (telegramNotificationAdapter) normalizeIdentity(raw string) string {
	identity := strings.TrimSpace(raw)
	if chatID, err := strconv.ParseInt(identity, 10, 64); err == nil && chatID != 0 {
		return identity
	}
	return ""
}

func (telegramNotificationAdapter) validateIdentity(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || (telegramNotificationAdapter{}).normalizeIdentity(value) == value {
		return nil
	}
	return errors.New("请输入非零的 64 位有符号整数，或留空停用 Telegram 通知")
}

func (telegramNotificationAdapter) identityGapSuffix() string { return "缺有效 TG chat_id" }

func (telegramNotificationAdapter) credential(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
	acc, err := repository.NewAdapterAccountRepository("telegram").GetByID(ctx, credentialID)
	if err == nil && acc != nil && acc.ID == credentialID {
		return acc.TenantID, leadNotifyTelegramCredentialReady(acc), nil
	}
	return 0, false, err
}

func (telegramNotificationAdapter) senderOptions(ctx context.Context, svc *EmployeeNotifyService, channel string) ([]NotifySenderOption, error) {
	accounts, err := svc.prefs.ListTelegramAccounts(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]NotifySenderOption, 0, len(accounts))
	for i := range accounts {
		acc := &accounts[i]
		ready := leadNotifyTelegramCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "Telegram 机器人 Token 未配置")
		name := notifySenderAccountName(acc.AccountName, "Telegram 机器人", acc.ID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: channel, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	return options, nil
}

func (telegramNotificationAdapter) validateSender(ctx context.Context, svc *EmployeeNotifyService, accountID uint) (bool, bool, string, error) {
	accounts, err := svc.prefs.ListTelegramAccounts(ctx)
	if err != nil {
		return false, false, "", err
	}
	for i := range accounts {
		if accounts[i].ID == accountID {
			return true, leadNotifyTelegramCredentialReady(&accounts[i]), "telegram 发送应用不可用，请检查启用状态和 Token", nil
		}
	}
	return false, false, "", nil
}

func (telegramNotificationAdapter) identityOptions(ctx context.Context, svc *EmployeeNotifyService, _ string, _ uint, _ *model.TenantNotifySender, _ []*model.SystemUser) (NotifyIdentityChannelOptions, error) {
	return svc.telegramIdentityOptions(ctx)
}

func (telegramNotificationAdapter) send(ctx context.Context, item *model.LeadNotifyOutbox) error {
	return sendLeadNotifyTelegram(ctx, item)
}

func sendLeadNotifyWeCom(ctx context.Context, item *model.LeadNotifyOutbox) error {
	raw := strings.TrimSpace(item.Recipient)
	parts := strings.SplitN(raw, ":", 2)
	accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || accountID == 0 {
		return errors.New("wecom accountID 非法")
	}
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
		return errors.New("wecom 通知缺少内部成员 userid（target 应为 accountID:userid）")
	}
	toUser := strings.TrimSpace(parts[1])
	acc, aerr := repository.NewAdapterAccountRepository("wecom").GetByID(ctx, uint(accountID))
	if aerr != nil || acc == nil {
		return fmt.Errorf("wecom 账号 %d 不存在: %w", accountID, aerr)
	}
	_, err = NewWeComService().SendAppMessage(ctx, acc, &WeComSendMessageRequest{
		ToUser:  toUser,
		MsgType: "text",
		Content: item.Content,
	})
	return err
}

func sendLeadNotifyTelegram(ctx context.Context, item *model.LeadNotifyOutbox) error {
	parts := strings.SplitN(strings.TrimSpace(item.Recipient), ":", 2)
	if len(parts) != 2 {
		return errors.New("telegram target 格式非法")
	}
	accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || accountID == 0 {
		return errors.New("telegram accountID 非法")
	}
	chatID, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil || chatID == 0 {
		return errors.New("telegram chatID 非法")
	}
	return NewTelegramIntegrationService(repository.NewAdapterAccountRepository("telegram")).SendMessage(ctx, uint(accountID), chatID, item.Content)
}

func sendLeadNotifyFeishu(ctx context.Context, item *model.LeadNotifyOutbox) error {
	parts := strings.SplitN(strings.TrimSpace(item.Recipient), ":", 3)
	if len(parts) < 2 {
		return errors.New("feishu target 格式非法")
	}
	accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || accountID == 0 {
		return errors.New("feishu accountID 非法")
	}
	receiveID := strings.TrimSpace(parts[1])
	receiveIDType := "open_id"
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		receiveIDType = strings.TrimSpace(parts[2])
	} else if strings.HasPrefix(receiveID, "oc_") {
		receiveIDType = "chat_id"
	}
	return NewFeishuIntegrationService(repository.NewAdapterAccountRepository("feishu")).SendMessage(ctx, uint(accountID), receiveID, item.Content, receiveIDType, "")
}
