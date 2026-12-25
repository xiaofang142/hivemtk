package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
)

type notificationChannelAdapter interface {
	normalizeIdentity(raw string) string
	validateIdentity(value string) error
	identityGapSuffix() string
	credential(ctx context.Context, tenantID, credentialID uint) (uint, bool, error)
	senderOptions(ctx context.Context, svc *EmployeeNotifyService, channel string) ([]NotifySenderOption, error)
	validateSender(ctx context.Context, svc *EmployeeNotifyService, accountID uint) (bool, bool, string, error)
	identityOptions(ctx context.Context, svc *EmployeeNotifyService, channel string, overrideID uint, tenantSender *model.TenantNotifySender, users []*model.SystemUser) (NotifyIdentityChannelOptions, error)
	send(ctx context.Context, item *model.LeadNotifyOutbox) error
}

var notificationChannelAdapters = map[string]notificationChannelAdapter{
	channelgroup.CodeWeCom:    weComNotificationAdapter{},
	channelgroup.CodeFeishu:   feishuNotificationAdapter{},
	channelgroup.CodeTelegram: telegramNotificationAdapter{},
}

func normalizeLeadNotifyChannel(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" || normalized == "inapp" || normalized == model.LeadNotifyChannelInApp {
		return model.LeadNotifyChannelInApp
	}
	if normalized == "" || normalized == "inapp" || normalized == model.LeadNotifyChannelInApp {
		return model.LeadNotifyChannelInApp
	}
	return normalized
}

func notificationChannelAdapterOf(channel string) (string, notificationChannelAdapter, bool) {
	normalized := normalizeLeadNotifyChannel(channel)
	if normalized == model.LeadNotifyChannelInApp {
		return normalized, nil, false
	}
	adapter, ok := notificationChannelAdapters[normalized]
	if !ok || !groupHasCapability(normalized, channelgroup.CapabilityNotifyExternal) {
		return normalized, nil, false
	}
	return normalized, adapter, true
}

func notificationExternalGroupCodes() []string {
	result := make([]string, 0, len(notificationChannelAdapters))
	for code := range notificationChannelAdapters {
		if groupHasCapability(code, channelgroup.CapabilityNotifyExternal) {
			result = append(result, code)
		}
	}
	sort.Strings(result)
	return result
}

func employeeNotifyChannelOrderValues() []string {
	return append([]string{model.LeadNotifyChannelInApp}, notificationExternalGroupCodes()...)
}

func isInternalLeadNotifyChannel(channel string) bool {
	return normalizeLeadNotifyChannel(channel) == model.LeadNotifyChannelInApp
}

func isExternalLeadNotifyChannel(channel string) bool {
	_, _, ok := notificationChannelAdapterOf(channel)
	return ok
}

func isSupportedLeadNotifyChannel(channel string) bool {
	return isInternalLeadNotifyChannel(channel) || isExternalLeadNotifyChannel(channel)
}

func leadNotifyChannelLabel(channel string) string {
	normalized, _, ok := notificationChannelAdapterOf(channel)
	if ok {
		if name := channelgroup.GroupName(normalized); name != "" {
			return name
		}
		return normalized
	}
	if isInternalLeadNotifyChannel(channel) {
		return "站内"
	}
	return "未知"
}

func leadNotifyChannelDisplayLabel(channel string) string {
	if _, _, ok := notificationChannelAdapterOf(channel); ok {
		return leadNotifyChannelLabel(channel)
	}
	if isInternalLeadNotifyChannel(channel) {
		return "站内通知"
	}
	return channel
}

func leadNotifyChannelIdentityGapSuffix(channel string) string {
	_, adapter, ok := notificationChannelAdapterOf(channel)
	if !ok {
		return ""
	}
	return adapter.identityGapSuffix()
}

func leadNotifyOwnerIdentity(user *model.SystemUser, channel string) string {
	if isInternalLeadNotifyChannel(channel) {
		if user == nil {
			return ""
		}
		return strconv.FormatUint(uint64(user.ID), 10)
	}
	normalized, adapter, ok := notificationChannelAdapterOf(channel)
	if !ok {
		return ""
	}
	return adapter.normalizeIdentity(model.SystemUserNotifyIdentity(user, normalized))
}

func leadNotifyUserIdentity(user *model.SystemUser, channel string) string {
	return leadNotifyOwnerIdentity(user, channel)
}

func leadNotifySenderID(pref *model.EmployeeNotifyPreference, channel string) uint {
	if pref == nil || isInternalLeadNotifyChannel(channel) {
		return 0
	}
	return model.EmployeeNotifySenderBinding(pref, normalizeLeadNotifyChannel(channel))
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
