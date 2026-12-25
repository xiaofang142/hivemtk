package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var employeeNotifyChannelOrder = employeeNotifyChannelOrderValues()

type EmployeeNotifyService struct {
	prefs *repository.EmployeeNotifyRepository
	users repository.SystemUserRepository
}

func NewEmployeeNotifyService() *EmployeeNotifyService {
	return NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepository(), repository.NewSystemUserRepository())
}

func NewEmployeeNotifyServiceWithRepos(prefs *repository.EmployeeNotifyRepository, users repository.SystemUserRepository) *EmployeeNotifyService {
	return &EmployeeNotifyService{prefs: prefs, users: users}
}

type EmployeeNotifySettings struct {
	UserID           uint              `json:"user_id"`
	Configured       bool              `json:"configured"`
	Channels         []string          `json:"channels"`
	EventTypes       []string          `json:"event_types"`
	NotifyIdentities map[string]string `json:"notify_identities"`
	SenderBindings   map[string]uint   `json:"sender_bindings"`
	ReadinessGaps    []string          `json:"readiness_gaps"`
	ChannelReady     map[string]bool   `json:"channel_ready"`
}

type UpdateEmployeeNotifySettingsRequest struct {
	Channels         []string          `json:"channels"`
	EventTypes       []string          `json:"event_types"`
	NotifyIdentities map[string]string `json:"notify_identities"`
	SenderBindings   map[string]uint   `json:"sender_bindings"`
	WeComUserID      *string           `json:"wecom_user_id"`
	FeishuOpenID     *string           `json:"feishu_open_id"`
	TelegramChatID   *string           `json:"telegram_chat_id"`
	WeComSenderID    *uint             `json:"wecom_sender_id"`
	FeishuSenderID   *uint             `json:"feishu_sender_id"`
	TelegramSenderID *uint             `json:"telegram_sender_id"`
}

type NotifySenderOption struct {
	ID                uint   `json:"id"`
	Channel           string `json:"channel"`
	Name              string `json:"name"`
	Ready             bool   `json:"ready"`
	Reason            string `json:"reason,omitempty"`
	PlatformAccountID uint   `json:"platform_account_id"`
}

type TenantNotifySettings struct {
	Selected map[string]uint      `json:"selected"`
	Options  []NotifySenderOption `json:"options"`
}

type UpdateTenantNotifySettingsRequest struct {
	SenderBindings map[string]uint `json:"sender_bindings"`
	WeCom          *uint           `json:"wecom"`
	Feishu         *uint           `json:"feishu"`
	Telegram       *uint           `json:"telegram"`
}

func normalizeEmployeeChannels(raw []string) ([]string, error) {
	selected := map[string]bool{}
	for _, item := range raw {
		channel := normalizeLeadNotifyChannel(item)
		if channel == "" || !isSupportedLeadNotifyChannel(channel) {
			return nil, fmt.Errorf("不支持的通知渠道: %s: %w", item, ErrInvalidInput)
		}
		selected[channel] = true
	}
	out := make([]string, 0, len(selected))
	for _, channel := range employeeNotifyChannelOrder {
		if selected[channel] {
			out = append(out, channel)
		}
	}
	return out, nil
}

func normalizeEmployeeEventTypes(raw []string) ([]string, error) {
	selected := map[string]bool{}
	for _, item := range raw {
		eventType := strings.ToLower(strings.TrimSpace(item))
		if eventType == "" {
			continue
		}
		if eventType != model.EmployeeNotifyEventLeadDiscovery {
			return nil, fmt.Errorf("不支持的通知事件: %s: %w", item, ErrInvalidInput)
		}
		selected[eventType] = true
	}
	if len(selected) == 0 {
		selected[model.EmployeeNotifyEventLeadDiscovery] = true
	}
	out := make([]string, 0, len(selected))
	for _, eventType := range []string{model.EmployeeNotifyEventLeadDiscovery} {
		if selected[eventType] {
			out = append(out, eventType)
		}
	}
	return out, nil
}

func employeeNotifyChannelsFromStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, item := range values {
		channel := normalizeLeadNotifyChannel(item)
		if channel != "" && isSupportedLeadNotifyChannel(channel) {
			out = append(out, channel)
		}
	}
	return out
}

func employeeNotifyStringList(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func (r *UpdateEmployeeNotifySettingsRequest) notifyIdentityUpdates() (map[string]string, error) {
	if r == nil {
		return map[string]string{}, nil
	}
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
	for _, legacy := range []struct {
		code  string
		value *string
	}{
		{code: model.LeadNotifyChannelWeCom, value: r.WeComUserID},
		{code: model.LeadNotifyChannelFeishu, value: r.FeishuOpenID},
		{code: model.LeadNotifyChannelTelegram, value: r.TelegramChatID},
	} {
		if legacy.value == nil {
			continue
		}
		if err := add(legacy.code, *legacy.value); err != nil {
			return nil, err
		}
	}
	for rawCode, value := range r.NotifyIdentities {
		if err := add(rawCode, value); err != nil {
			return nil, err
		}
	}
	return updates, nil
}

func (r *UpdateEmployeeNotifySettingsRequest) notifySenderUpdates() (map[string]uint, error) {
	if r == nil {
		return map[string]uint{}, nil
	}
	updates := map[string]uint{}
	add := func(rawCode string, id uint) error {
		channel := normalizeLeadNotifyChannel(rawCode)
		if channel == "" || channel == model.LeadNotifyChannelInApp || !isExternalLeadNotifyChannel(channel) {
			return fmt.Errorf("不支持的发送渠道: %s: %w", rawCode, ErrInvalidInput)
		}
		updates[channel] = id
		return nil
	}
	for _, legacy := range []struct {
		code string
		id   *uint
	}{
		{code: model.LeadNotifyChannelWeCom, id: r.WeComSenderID},
		{code: model.LeadNotifyChannelFeishu, id: r.FeishuSenderID},
		{code: model.LeadNotifyChannelTelegram, id: r.TelegramSenderID},
	} {
		if legacy.id == nil {
			continue
		}
		if err := add(legacy.code, *legacy.id); err != nil {
			return nil, err
		}
	}
	for rawCode, id := range r.SenderBindings {
		if err := add(rawCode, id); err != nil {
			return nil, err
		}
	}
	return updates, nil
}

func (r *UpdateEmployeeNotifySettingsRequest) hasSenderBindingInput() bool {
	if r == nil {
		return false
	}
	return len(r.SenderBindings) > 0 || r.WeComSenderID != nil || r.FeishuSenderID != nil || r.TelegramSenderID != nil
}

func (r *UpdateTenantNotifySettingsRequest) senderUpdates() (map[string]uint, error) {
	if r == nil {
		return map[string]uint{}, nil
	}
	updates := map[string]uint{}
	add := func(rawCode string, id uint) error {
		channel := normalizeLeadNotifyChannel(rawCode)
		if channel == "" || channel == model.LeadNotifyChannelInApp || !isExternalLeadNotifyChannel(channel) {
			return fmt.Errorf("不支持的发送渠道: %s: %w", rawCode, ErrInvalidInput)
		}
		updates[channel] = id
		return nil
	}
	for _, legacy := range []struct {
		code string
		id   *uint
	}{
		{code: model.LeadNotifyChannelWeCom, id: r.WeCom},
		{code: model.LeadNotifyChannelFeishu, id: r.Feishu},
		{code: model.LeadNotifyChannelTelegram, id: r.Telegram},
	} {
		if legacy.id == nil {
			continue
		}
		if err := add(legacy.code, *legacy.id); err != nil {
			return nil, err
		}
	}
	for rawCode, id := range r.SenderBindings {
		if err := add(rawCode, id); err != nil {
			return nil, err
		}
	}
	return updates, nil
}

func (s *EmployeeNotifyService) tenantID(ctx context.Context) uint {
	if tid := tenant.WriteTenantID(ctx); tid != 0 {
		return tid
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	return 0
}

func (s *EmployeeNotifyService) ListOverview(ctx context.Context) ([]EmployeeNotifySettings, error) {
	users, _, err := s.users.List(ctx, 1, 1000)
	if err != nil {
		return nil, err
	}
	prefs, err := s.prefs.ListPreferences(ctx)
	if err != nil {
		return nil, err
	}
	prefByUser := map[uint]model.EmployeeNotifyPreference{}
	for _, pref := range prefs {
		prefByUser[pref.UserID] = pref
	}
	senders, err := s.tenantSenderMap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EmployeeNotifySettings, 0, len(users))
	for _, user := range users {
		if user == nil {
			continue
		}
		pref, exists := prefByUser[user.ID]
		out = append(out, s.buildSettings(ctx, user, &pref, exists, senders))
	}
	return out, nil
}

func (s *EmployeeNotifyService) GetUserSettings(ctx context.Context, userID uint) (*EmployeeNotifySettings, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	pref, err := s.prefs.GetPreference(ctx, userID)
	if err != nil {
		return nil, err
	}
	senders, err := s.tenantSenderMap(ctx)
	if err != nil {
		return nil, err
	}
	if pref == nil {
		return s.buildSettingsPtr(ctx, user, nil, false, senders), nil
	}
	return s.buildSettingsPtr(ctx, user, pref, true, senders), nil
}

func (s *EmployeeNotifyService) UpdateUserSettings(ctx context.Context, actorID, targetID uint, req *UpdateEmployeeNotifySettingsRequest) (*EmployeeNotifySettings, error) {
	if req == nil {
		return nil, fmt.Errorf("请求不能为空: %w", ErrInvalidInput)
	}
	channels, err := normalizeEmployeeChannels(req.Channels)
	if err != nil {
		return nil, err
	}
	eventTypes, err := normalizeEmployeeEventTypes(req.EventTypes)
	if err != nil {
		return nil, err
	}
	if _, err := s.users.GetByID(ctx, targetID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	identityUpdates, err := req.notifyIdentityUpdates()
	if err != nil {
		return nil, err
	}
	senderUpdates, err := req.notifySenderUpdates()
	if err != nil {
		return nil, err
	}
	existingPref, err := s.prefs.GetPreference(ctx, targetID)
	if err != nil {
		return nil, err
	}
	senderValues := model.EmployeeNotifySenderBindings(existingPref)
	for channel, id := range senderUpdates {
		if id > 0 {
			if err := s.validateTenantSenderAccount(ctx, channel, id); err != nil {
				return nil, err
			}
		}
		senderValues[channel] = id
	}
	if len(identityUpdates) > 0 {
		if err := s.users.UpdateGuarded(ctx, targetID, func(current *model.SystemUser) error {
			for channel, value := range identityUpdates {
				model.SetSystemUserNotifyIdentity(current, channel, value)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	pref := &model.EmployeeNotifyPreference{
		UserID:     targetID,
		Channels:   model.JSONStrings(channels),
		EventTypes: model.JSONStrings(eventTypes),
		UpdatedBy:  actorID,
	}
	for channel, id := range senderValues {
		if !isExternalLeadNotifyChannel(channel) {
			continue
		}
		model.SetEmployeeNotifySenderBinding(pref, channel, id)
	}
	if err := s.prefs.UpsertPreference(ctx, pref); err != nil {
		return nil, err
	}
	return s.GetUserSettings(ctx, targetID)
}

func (s *EmployeeNotifyService) GetSelfSettings(ctx context.Context, userID uint) (*EmployeeNotifySettings, error) {
	return s.GetUserSettings(ctx, userID)
}

func (s *EmployeeNotifyService) UpdateSelfSettings(ctx context.Context, userID uint, req *UpdateEmployeeNotifySettingsRequest) (*EmployeeNotifySettings, error) {
	if req != nil && req.hasSenderBindingInput() {
		return nil, fmt.Errorf("仅管理员可修改通知发送应用: %w", ErrInvalidInput)
	}
	return s.UpdateUserSettings(ctx, userID, userID, req)
}

func (s *EmployeeNotifyService) ClearSenderReferences(ctx context.Context, channel string, accountID uint) error {
	return s.prefs.ClearSenderReferences(ctx, channel, accountID)
}

func (s *EmployeeNotifyService) GetTenantSettings(ctx context.Context) (*TenantNotifySettings, error) {
	senders, err := s.prefs.ListTenantSenders(ctx)
	if err != nil {
		return nil, err
	}
	selected := map[string]uint{}
	for _, row := range senders {
		code := normalizeLeadNotifyChannel(row.GroupCode)
		if code == "" || code == model.LeadNotifyChannelInApp {
			continue
		}
		selected[code] = row.PlatformAccountID
	}
	options := make([]NotifySenderOption, 0)
	for _, channel := range notificationExternalChannelCodes() {
		_, adapter, ok := notificationChannelAdapterOf(channel)
		if !ok {
			continue
		}
		items, buildErr := adapter.senderOptions(ctx, s, channel)
		if buildErr != nil {
			return nil, buildErr
		}
		options = append(options, items...)
	}
	return &TenantNotifySettings{Selected: selected, Options: options}, nil
}

func employeeNotifyCredentialReason(ready bool, status int, missingReason string) string {
	if ready {
		return ""
	}
	if status != 1 {
		return employeeNotifySenderDisabled
	}
	return missingReason
}

func (s *EmployeeNotifyService) UpdateTenantSettings(ctx context.Context, actorID uint, req *UpdateTenantNotifySettingsRequest) (*TenantNotifySettings, error) {
	if req == nil {
		return nil, fmt.Errorf("请求不能为空: %w", ErrInvalidInput)
	}
	updates, err := req.senderUpdates()
	if err != nil {
		return nil, err
	}
	for channel, id := range updates {
		if id == 0 {
			continue
		}
		if err := s.validateTenantSenderAccount(ctx, channel, id); err != nil {
			return nil, err
		}
	}
	for channel, id := range updates {
		if id == 0 {
			if err := s.prefs.DeleteTenantSender(ctx, channel); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.prefs.UpsertTenantSender(ctx, &model.TenantNotifySender{GroupCode: channel, PlatformAccountID: id, UpdatedBy: actorID}); err != nil {
			return nil, err
		}
	}
	return s.GetTenantSettings(ctx)
}

func (s *EmployeeNotifyService) validateTenantSenderAccount(ctx context.Context, channel string, id uint) error {
	if id == 0 {
		return fmt.Errorf("发送应用不能为空: %w", ErrInvalidInput)
	}
	_, adapter, ok := notificationChannelAdapterOf(channel)
	if !ok {
		return fmt.Errorf("不支持的发送渠道: %w", ErrInvalidInput)
	}
	found, ready, reason, err := adapter.validateSender(ctx, s, id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("发送应用不存在或不属于当前租户: %w", ErrInvalidInput)
	}
	if !ready {
		if strings.TrimSpace(reason) == "" {
			reason = "通知发送应用不可用"
		}
		return fmt.Errorf("%s: %w", reason, ErrInvalidInput)
	}
	return nil
}

func (s *EmployeeNotifyService) tenantSenderMap(ctx context.Context) (map[string]*model.TenantNotifySender, error) {
	rows, err := s.prefs.ListTenantSenders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*model.TenantNotifySender, len(rows))
	for i := range rows {
		row := rows[i]
		code := normalizeLeadNotifyChannel(row.GroupCode)
		if code == "" || code == model.LeadNotifyChannelInApp {
			continue
		}
		out[code] = &row
	}
	return out, nil
}

func (s *EmployeeNotifyService) buildSettings(ctx context.Context, user *model.SystemUser, pref *model.EmployeeNotifyPreference, configured bool, senders map[string]*model.TenantNotifySender) EmployeeNotifySettings {
	return *s.buildSettingsPtr(ctx, user, pref, configured, senders)
}

func (s *EmployeeNotifyService) buildSettingsPtr(ctx context.Context, user *model.SystemUser, pref *model.EmployeeNotifyPreference, configured bool, senders map[string]*model.TenantNotifySender) *EmployeeNotifySettings {
	channels := []string{}
	eventTypes := []string{}
	if configured && pref != nil {
		channels = employeeNotifyChannelsFromStrings(pref.Channels)
		eventTypes = employeeNotifyStringList(pref.EventTypes)
	}
	identities := model.SystemUserNotifyIdentities(user)
	senderBindings := map[string]uint{}
	for _, channel := range notificationExternalChannelCodes() {
		senderBindings[channel] = model.EmployeeNotifySenderBinding(pref, channel)
	}
	gaps := []string{}
	readyMap := map[string]bool{}
	for _, channel := range employeeNotifyChannelOrder {
		readyMap[channel] = false
	}
	tid := s.tenantID(ctx)
	for _, channel := range channels {
		if isInternalLeadNotifyChannel(channel) {
			readyMap[channel] = true
			continue
		}
		if !isExternalLeadNotifyChannel(channel) {
			continue
		}
		accountID := senderBindings[channel]
		if accountID == 0 && senders[channel] != nil {
			accountID = senders[channel].PlatformAccountID
		}
		ready, gap := employeeNotifyExternalReadiness(ctx, tid, user, channel, accountID)
		readyMap[channel] = ready
		if !ready {
			gaps = append(gaps, gap)
		}
	}
	return &EmployeeNotifySettings{
		UserID:           user.ID,
		Configured:       configured,
		Channels:         channels,
		EventTypes:       eventTypes,
		NotifyIdentities: identities,
		SenderBindings:   senderBindings,
		ReadinessGaps:    gaps,
		ChannelReady:     readyMap,
	}
}

func employeeNotifySenderIDForChannel(pref *model.EmployeeNotifyPreference, channel string) uint {
	return leadNotifySenderID(pref, channel)
}

func containsEmployeeChannel(channels []string, channel string) bool {
	for _, item := range channels {
		if item == channel {
			return true
		}
	}
	return false
}

func employeeNotifyExternalReadiness(ctx context.Context, tid uint, user *model.SystemUser, channel string, senderAccountID uint) (bool, string) {
	label := notifyChannelDisplayLabel(channel)
	identity := leadNotifyUserIdentity(user, channel)
	if identity == "" {
		return false, fmt.Sprintf("%s：员工未配置通知身份", label)
	}
	if senderAccountID == 0 {
		return false, fmt.Sprintf("%s：未设置租户通知发送应用", label)
	}
	if err := validateLeadNotifyExternalCredential(ctx, tid, channel, senderAccountID); err != nil {
		return false, fmt.Sprintf("%s：通知发送应用不可用或已停用", label)
	}
	return true, ""
}

func notifyChannelDisplayLabel(channel string) string {
	return leadNotifyChannelDisplayLabel(channel)
}
