package service

import (
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
)

type legacySystemUserNotifyIdentityInput struct {
	code  string
	value *string
}

func collectSystemUserNotifyIdentityUpdates(generic map[string]string, legacy []legacySystemUserNotifyIdentityInput) (map[string]string, error) {
	updates := map[string]string{}
	add := func(rawCode, value string) error {
		channel := normalizeLeadNotifyChannel(rawCode)
		if channel == "" || channel == model.LeadNotifyChannelInApp || !isExternalLeadNotifyChannel(channel) {
			return fmt.Errorf("不支持的通知渠道: %s: %w", rawCode, ErrInvalidInput)
		}
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			_, adapter, ok := notificationChannelAdapterOf(channel)
			if !ok {
				return fmt.Errorf("不支持的通知渠道: %s: %w", rawCode, ErrInvalidInput)
			}
			if err := adapter.validateIdentity(trimmed); err != nil {
				return fmt.Errorf("%s: %w", err, ErrInvalidInput)
			}
		}
		updates[channel] = trimmed
		return nil
	}
	for _, item := range legacy {
		if item.value == nil {
			continue
		}
		if err := add(item.code, *item.value); err != nil {
			return nil, err
		}
	}
	for rawCode, value := range generic {
		if err := add(rawCode, value); err != nil {
			return nil, err
		}
	}
	return updates, nil
}

func (r *CreateUserByAdminRequest) notifyIdentityUpdates() (map[string]string, error) {
	var legacy []legacySystemUserNotifyIdentityInput
	if r == nil {
		return map[string]string{}, nil
	}
	if r.WeComUserID != "" {
		value := r.WeComUserID
		legacy = append(legacy, legacySystemUserNotifyIdentityInput{code: model.LeadNotifyChannelWeCom, value: &value})
	}
	if r.FeishuOpenID != "" {
		value := r.FeishuOpenID
		legacy = append(legacy, legacySystemUserNotifyIdentityInput{code: model.LeadNotifyChannelFeishu, value: &value})
	}
	if r.TelegramChatID != "" {
		value := r.TelegramChatID
		legacy = append(legacy, legacySystemUserNotifyIdentityInput{code: model.LeadNotifyChannelTelegram, value: &value})
	}
	return collectSystemUserNotifyIdentityUpdates(r.NotifyIdentities, legacy)
}

func (r *UpdateUserByAdminRequest) notifyIdentityUpdates() (map[string]string, error) {
	if r == nil {
		return map[string]string{}, nil
	}
	legacy := []legacySystemUserNotifyIdentityInput{
		{code: model.LeadNotifyChannelWeCom, value: r.WeComUserID},
		{code: model.LeadNotifyChannelFeishu, value: r.FeishuOpenID},
		{code: model.LeadNotifyChannelTelegram, value: r.TelegramChatID},
	}
	return collectSystemUserNotifyIdentityUpdates(r.NotifyIdentities, legacy)
}

func applySystemUserNotifyIdentityUpdates(user *model.SystemUser, updates map[string]string) {
	if user == nil {
		return
	}
	if user.NotifyIdentities == nil {
		user.NotifyIdentities = model.JSONMap{}
	}
	for channel, value := range updates {
		model.SetSystemUserNotifyIdentity(user, channel, value)
	}
}
