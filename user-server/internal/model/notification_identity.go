package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

type JSONUintMap map[string]uint

func (m JSONUintMap) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

func (m *JSONUintMap) Scan(value any) error {
	if value == nil {
		*m = JSONUintMap{}
		return nil
	}
	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		*m = JSONUintMap{}
		return nil
	}
	if len(raw) == 0 {
		*m = JSONUintMap{}
		return nil
	}
	return json.Unmarshal(raw, m)
}

func normalizeNotifyIdentityCode(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if normalized == "" {
		return ""
	}
	if normalized == "inapp" || normalized == LeadNotifyChannelInApp {
		return LeadNotifyChannelInApp
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(normalized); ok {
		return mapped
	}
	return normalized
}

func legacySystemUserNotifyIdentities(user *SystemUser) map[string]string {
	if user == nil {
		return map[string]string{}
	}
	candidates := []struct {
		code  string
		value string
	}{
		{code: channelgroup.CodeWeCom, value: user.WeComUserID},
		{code: channelgroup.CodeFeishu, value: user.FeishuOpenID},
		{code: channelgroup.CodeTelegram, value: user.TelegramChatID},
	}
	result := make(map[string]string, len(candidates))
	for _, candidate := range candidates {
		value := strings.TrimSpace(candidate.value)
		if value != "" {
			result[candidate.code] = value
		}
	}
	return result
}

func SystemUserNotifyIdentities(user *SystemUser) map[string]string {
	if user == nil {
		return map[string]string{}
	}
	result := make(map[string]string)
	for rawCode, rawValue := range user.NotifyIdentities {
		code := normalizeNotifyIdentityCode(rawCode)
		if code == "" || code == LeadNotifyChannelInApp || rawValue == nil {
			continue
		}
		value := strings.TrimSpace(fmt.Sprint(rawValue))
		if value != "" && value != "<nil>" {
			result[code] = value
		}
	}
	for code, value := range legacySystemUserNotifyIdentities(user) {
		result[code] = value
	}
	return result
}

func SystemUserNotifyIdentity(user *SystemUser, code string) string {
	if user == nil {
		return ""
	}
	normalized := normalizeNotifyIdentityCode(code)
	if normalized == "" || normalized == LeadNotifyChannelInApp {
		return ""
	}
	if legacy := legacySystemUserNotifyIdentities(user)[normalized]; legacy != "" {
		return legacy
	}
	for rawCode, rawValue := range user.NotifyIdentities {
		if normalizeNotifyIdentityCode(rawCode) != normalized || rawValue == nil {
			continue
		}
		value := strings.TrimSpace(fmt.Sprint(rawValue))
		if value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func SetSystemUserNotifyIdentity(user *SystemUser, code, value string) {
	if user == nil {
		return
	}
	normalized := normalizeNotifyIdentityCode(code)
	if normalized == "" || normalized == LeadNotifyChannelInApp {
		return
	}
	if user.NotifyIdentities == nil {
		user.NotifyIdentities = JSONMap{}
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		delete(user.NotifyIdentities, normalized)
	} else {
		user.NotifyIdentities[normalized] = trimmed
	}
	switch normalized {
	case channelgroup.CodeWeCom:
		user.WeComUserID = trimmed
	case channelgroup.CodeFeishu:
		user.FeishuOpenID = trimmed
	case channelgroup.CodeTelegram:
		user.TelegramChatID = trimmed
	}
}

func (u *SystemUser) AfterFind(*gorm.DB) error {
	if u == nil {
		return nil
	}
	if u.NotifyIdentities == nil {
		u.NotifyIdentities = JSONMap{}
	}
	for code, value := range SystemUserNotifyIdentities(u) {
		u.NotifyIdentities[code] = value
	}
	return nil
}

func legacyEmployeeNotifySenderBindings(pref *EmployeeNotifyPreference) map[string]uint {
	if pref == nil {
		return map[string]uint{}
	}
	candidates := []struct {
		code string
		id   uint
	}{
		{code: channelgroup.CodeWeCom, id: pref.WeComSenderID},
		{code: channelgroup.CodeFeishu, id: pref.FeishuSenderID},
		{code: channelgroup.CodeTelegram, id: pref.TelegramSenderID},
	}
	result := make(map[string]uint, len(candidates))
	for _, candidate := range candidates {
		if candidate.id > 0 {
			result[candidate.code] = candidate.id
		}
	}
	return result
}

func EmployeeNotifySenderBindings(pref *EmployeeNotifyPreference) map[string]uint {
	if pref == nil {
		return map[string]uint{}
	}
	result := make(map[string]uint)
	for rawCode, id := range pref.SenderBindings {
		code := normalizeNotifyIdentityCode(rawCode)
		if code == "" || code == LeadNotifyChannelInApp || id == 0 {
			continue
		}
		result[code] = id
	}
	for code, id := range legacyEmployeeNotifySenderBindings(pref) {
		result[code] = id
	}
	return result
}

func EmployeeNotifySenderBinding(pref *EmployeeNotifyPreference, code string) uint {
	if pref == nil {
		return 0
	}
	normalized := normalizeNotifyIdentityCode(code)
	if normalized == "" || normalized == LeadNotifyChannelInApp {
		return 0
	}
	if legacy := legacyEmployeeNotifySenderBindings(pref)[normalized]; legacy > 0 {
		return legacy
	}
	for rawCode, id := range pref.SenderBindings {
		if normalizeNotifyIdentityCode(rawCode) == normalized {
			return id
		}
	}
	return 0
}

func SetEmployeeNotifySenderBinding(pref *EmployeeNotifyPreference, code string, id uint) {
	if pref == nil {
		return
	}
	normalized := normalizeNotifyIdentityCode(code)
	if normalized == "" || normalized == LeadNotifyChannelInApp {
		return
	}
	if pref.SenderBindings == nil {
		pref.SenderBindings = JSONUintMap{}
	}
	if id == 0 {
		delete(pref.SenderBindings, normalized)
	} else {
		pref.SenderBindings[normalized] = id
	}
	switch normalized {
	case channelgroup.CodeWeCom:
		pref.WeComSenderID = id
	case channelgroup.CodeFeishu:
		pref.FeishuSenderID = id
	case channelgroup.CodeTelegram:
		pref.TelegramSenderID = id
	}
}

func (p *EmployeeNotifyPreference) AfterFind(*gorm.DB) error {
	if p == nil {
		return nil
	}
	if p.SenderBindings == nil {
		p.SenderBindings = JSONUintMap{}
	}
	for code, id := range EmployeeNotifySenderBindings(p) {
		p.SenderBindings[code] = id
	}
	return nil
}
