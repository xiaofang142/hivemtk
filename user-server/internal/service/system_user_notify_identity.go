package service

import (
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
)

func collectSystemUserNotifyIdentityUpdates(generic map[string]string) (map[string]string, error) {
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
	for rawCode, value := range generic {
		if err := add(rawCode, value); err != nil {
			return nil, err
		}
	}
	return updates, nil
}

func (r *CreateUserByAdminRequest) notifyIdentityUpdates() (map[string]string, error) {
	if r == nil {
		return map[string]string{}, nil
	}
	return collectSystemUserNotifyIdentityUpdates(r.NotifyIdentities)
}

func (r *UpdateUserByAdminRequest) notifyIdentityUpdates() (map[string]string, error) {
	if r == nil {
		return map[string]string{}, nil
	}
	return collectSystemUserNotifyIdentityUpdates(r.NotifyIdentities)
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
