package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

type leadNotifyChannelProfile struct {
	code              string
	label             string
	employeeLabel     string
	identity          func(*model.SystemUser) string
	senderID          func(*model.EmployeeNotifyPreference) uint
	setSenderID       func(*model.EmployeeNotifyPreference, uint)
	identityGapSuffix string
	credential        func(ctx context.Context, tenantID, credentialID uint) (uint, bool, error)
	send              func(ctx context.Context, item *model.LeadNotifyOutbox) error
}

var leadNotifyChannelAliases = map[string]string{
	"":            model.LeadNotifyChannelInApp,
	"inapp":       model.LeadNotifyChannelInApp,
	"tg":          channelgroup.CodeTelegram,
	"lark":        channelgroup.CodeFeishu,
	"wecom_cs":    channelgroup.CodeWeCom,
	"wechat_work": channelgroup.CodeWeCom,
	"work_weixin": channelgroup.CodeWeCom,
	"qywx":        channelgroup.CodeWeCom,
}

var leadNotifyChannelProfiles = map[string]leadNotifyChannelProfile{
	channelgroup.CodeWeCom: {
		code:          channelgroup.CodeWeCom,
		label:         "企业微信",
		employeeLabel: "企业微信",
		identity: func(user *model.SystemUser) string {
			if user == nil {
				return ""
			}
			identity := strings.TrimSpace(user.WeComUserID)
			if !strings.EqualFold(identity, "@all") && !strings.ContainsAny(identity, "|:") {
				return identity
			}
			return ""
		},
		senderID: func(pref *model.EmployeeNotifyPreference) uint {
			if pref == nil {
				return 0
			}
			return pref.WeComSenderID
		},
		setSenderID: func(pref *model.EmployeeNotifyPreference, id uint) {
			if pref != nil {
				pref.WeComSenderID = id
			}
		},
		identityGapSuffix: "缺有效企微 userid",
		credential: func(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
			acc, err := repository.NewWeComAccountRepository().GetByID(ctx, credentialID)
			if err == nil && acc != nil && acc.ID == credentialID {
				return acc.TenantID, leadNotifyWeComCredentialReady(acc), nil
			}
			return 0, false, err
		},
		send: sendLeadNotifyWeCom,
	},
	channelgroup.CodeFeishu: {
		code:          channelgroup.CodeFeishu,
		label:         "飞书",
		employeeLabel: "飞书",
		identity: func(user *model.SystemUser) string {
			if user == nil {
				return ""
			}
			identity := strings.TrimSpace(user.FeishuOpenID)
			if !strings.Contains(identity, ":") && !strings.HasPrefix(identity, "oc_") {
				return identity
			}
			return ""
		},
		senderID: func(pref *model.EmployeeNotifyPreference) uint {
			if pref == nil {
				return 0
			}
			return pref.FeishuSenderID
		},
		setSenderID: func(pref *model.EmployeeNotifyPreference, id uint) {
			if pref != nil {
				pref.FeishuSenderID = id
			}
		},
		identityGapSuffix: "缺有效飞书 open_id",
		credential: func(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
			acc, err := repository.NewFeishuAccountRepository().GetByID(ctx, credentialID)
			if err == nil && acc != nil && acc.ID == credentialID {
				return acc.TenantID, leadNotifyFeishuCredentialReady(acc), nil
			}
			return 0, false, err
		},
		send: sendLeadNotifyFeishu,
	},
	channelgroup.CodeTelegram: {
		code:          channelgroup.CodeTelegram,
		label:         "Telegram",
		employeeLabel: "Telegram",
		identity: func(user *model.SystemUser) string {
			if user == nil {
				return ""
			}
			identity := strings.TrimSpace(user.TelegramChatID)
			if chatID, err := strconv.ParseInt(identity, 10, 64); err == nil && chatID != 0 {
				return identity
			}
			return ""
		},
		senderID: func(pref *model.EmployeeNotifyPreference) uint {
			if pref == nil {
				return 0
			}
			return pref.TelegramSenderID
		},
		setSenderID: func(pref *model.EmployeeNotifyPreference, id uint) {
			if pref != nil {
				pref.TelegramSenderID = id
			}
		},
		identityGapSuffix: "缺有效 TG chat_id",
		credential: func(ctx context.Context, tenantID, credentialID uint) (uint, bool, error) {
			acc, err := repository.NewTelegramAccountRepository().GetByID(ctx, credentialID)
			if err == nil && acc != nil && acc.ID == credentialID {
				return acc.TenantID, leadNotifyTelegramCredentialReady(acc), nil
			}
			return 0, false, err
		},
		send: sendLeadNotifyTelegram,
	},
}

var employeeNotifyExternalChannelOrder = []string{
	channelgroup.CodeWeCom,
	channelgroup.CodeFeishu,
	channelgroup.CodeTelegram,
}

func normalizeLeadNotifyChannel(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if alias, ok := leadNotifyChannelAliases[normalized]; ok {
		return alias
	}
	return normalized
}

func leadNotifyChannelProfileOf(channel string) (leadNotifyChannelProfile, bool) {
	profile, ok := leadNotifyChannelProfiles[normalizeLeadNotifyChannel(channel)]
	return profile, ok
}

func isInternalLeadNotifyChannel(channel string) bool {
	return normalizeLeadNotifyChannel(channel) == model.LeadNotifyChannelInApp
}

func isExternalLeadNotifyChannel(channel string) bool {
	_, ok := leadNotifyChannelProfileOf(channel)
	return ok
}

func isSupportedLeadNotifyChannel(channel string) bool {
	return isInternalLeadNotifyChannel(channel) || isExternalLeadNotifyChannel(channel)
}

func leadNotifyChannelLabel(channel string) string {
	if profile, ok := leadNotifyChannelProfileOf(channel); ok {
		return profile.employeeLabel
	}
	if isInternalLeadNotifyChannel(channel) {
		return "站内"
	}
	return "未知"
}

func leadNotifyChannelDisplayLabel(channel string) string {
	if profile, ok := leadNotifyChannelProfileOf(channel); ok {
		return profile.employeeLabel
	}
	if isInternalLeadNotifyChannel(channel) {
		return "站内通知"
	}
	return channel
}

func leadNotifyOwnerIdentity(user *model.SystemUser, channel string) string {
	if isInternalLeadNotifyChannel(channel) {
		if user == nil {
			return ""
		}
		return strconv.FormatUint(uint64(user.ID), 10)
	}
	if profile, ok := leadNotifyChannelProfileOf(channel); ok {
		return profile.identity(user)
	}
	return ""
}

func leadNotifySenderID(pref *model.EmployeeNotifyPreference, channel string) uint {
	profile, ok := leadNotifyChannelProfileOf(channel)
	if !ok {
		return 0
	}
	return profile.senderID(pref)
}

func sendLeadNotifyInApp(ctx context.Context, item *model.LeadNotifyOutbox) error {
	uid, err := strconv.ParseUint(strings.TrimSpace(item.Recipient), 10, 64)
	if err != nil || uid == 0 {
		return errors.New("站内通知收件人非法")
	}
	metadata, err := json.Marshal(struct {
		SchemaVersion string `json:"schema_version"`
		OutboxID      uint64 `json:"outbox_id"`
		ClueID        string `json:"clue_id"`
		EventID       string `json:"event_id"`
	}{
		SchemaVersion: "hivemtk.lead_notify.v1",
		OutboxID:      item.ID,
		ClueID:        item.ClueID,
		EventID:       item.EventID,
	})
	if err != nil {
		return fmt.Errorf("站内通知关联信息编码失败: %w", err)
	}
	if !NotifyBusiness(ctx, &model.Notification{
		UserID: uint(uid), Type: model.NotificationTypeLeadDiscovered,
		Title: item.Title, Content: item.Content, Link: item.Link,
		Source: model.NotificationSourceLocal, Level: model.NotificationLevelInfo,
		Metadata: string(metadata),
	}) {
		return errors.New("站内通知写入失败")
	}
	return nil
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
	return NewTelegramIntegrationService(repository.NewTelegramAccountRepository()).SendMessage(ctx, uint(accountID), chatID, item.Content)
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
	return NewFeishuIntegrationService(repository.NewFeishuAccountRepository(), repository.NewFeishuMessageRepository()).SendMessage(ctx, uint(accountID), receiveID, item.Content, receiveIDType, "")
}

type employeeNotifySenderValidator struct {
	notReadyMessage string
	check           func(s *EmployeeNotifyService, ctx context.Context, id uint) (found bool, ready bool, err error)
}

var employeeNotifySenderValidators = map[string]employeeNotifySenderValidator{
	channelgroup.CodeWeCom: {
		notReadyMessage: "企业微信发送应用不可用，请检查启用状态和认证信息",
		check: func(s *EmployeeNotifyService, ctx context.Context, id uint) (bool, bool, error) {
			accounts, err := s.prefs.ListWeComAccounts(ctx)
			if err != nil {
				return false, false, err
			}
			for i := range accounts {
				if accounts[i].ID == id {
					return true, leadNotifyWeComCredentialReady(&accounts[i]), nil
				}
			}
			return false, false, nil
		},
	},
	channelgroup.CodeFeishu: {
		notReadyMessage: "飞书发送应用不可用，请检查启用状态和凭据",
		check: func(s *EmployeeNotifyService, ctx context.Context, id uint) (bool, bool, error) {
			accounts, err := s.prefs.ListFeishuAccounts(ctx)
			if err != nil {
				return false, false, err
			}
			for i := range accounts {
				if accounts[i].ID == id {
					return true, leadNotifyFeishuCredentialReady(&accounts[i]), nil
				}
			}
			return false, false, nil
		},
	},
	channelgroup.CodeTelegram: {
		notReadyMessage: "telegram 发送应用不可用，请检查启用状态和 Token",
		check: func(s *EmployeeNotifyService, ctx context.Context, id uint) (bool, bool, error) {
			accounts, err := s.prefs.ListTelegramAccounts(ctx)
			if err != nil {
				return false, false, err
			}
			for i := range accounts {
				if accounts[i].ID == id {
					return true, leadNotifyTelegramCredentialReady(&accounts[i]), nil
				}
			}
			return false, false, nil
		},
	},
}

var employeeNotifySenderOptionBuilders = map[string]func(s *EmployeeNotifyService, ctx context.Context, channel string) ([]NotifySenderOption, error){
	channelgroup.CodeWeCom: func(s *EmployeeNotifyService, ctx context.Context, channel string) ([]NotifySenderOption, error) {
		accounts, err := s.prefs.ListWeComAccounts(ctx)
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
	},
	channelgroup.CodeFeishu: func(s *EmployeeNotifyService, ctx context.Context, channel string) ([]NotifySenderOption, error) {
		accounts, err := s.prefs.ListFeishuAccounts(ctx)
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
	},
	channelgroup.CodeTelegram: func(s *EmployeeNotifyService, ctx context.Context, channel string) ([]NotifySenderOption, error) {
		accounts, err := s.prefs.ListTelegramAccounts(ctx)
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
	},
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
	acc, aerr := repository.NewWeComAccountRepository().GetByID(ctx, uint(accountID))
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
