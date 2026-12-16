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

var employeeNotifyChannelOrder = []string{
	model.LeadNotifyChannelInApp,
	model.LeadNotifyChannelWeCom,
	model.LeadNotifyChannelFeishu,
	model.LeadNotifyChannelTelegram,
}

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
	UserID           uint     `json:"user_id"`
	Configured       bool     `json:"configured"`
	Channels         []string `json:"channels"`
	EventTypes       []string `json:"event_types"`
	WeComUserID      string   `json:"wecom_user_id"`
	FeishuOpenID     string   `json:"feishu_open_id"`
	TelegramChatID   string   `json:"telegram_chat_id"`
	WeComSenderID    uint     `json:"wecom_sender_id"`
	FeishuSenderID   uint     `json:"feishu_sender_id"`
	TelegramSenderID uint     `json:"telegram_sender_id"`
	ReadinessGaps    []string `json:"readiness_gaps"`
	InAppReady       bool     `json:"in_app_ready"`
	WeComReady       bool     `json:"wecom_ready"`
	FeishuReady      bool     `json:"feishu_ready"`
	TelegramReady    bool     `json:"telegram_ready"`
}

type UpdateEmployeeNotifySettingsRequest struct {
	Channels         []string `json:"channels"`
	EventTypes       []string `json:"event_types"`
	WeComUserID      *string  `json:"wecom_user_id"`
	FeishuOpenID     *string  `json:"feishu_open_id"`
	TelegramChatID   *string  `json:"telegram_chat_id"`
	WeComSenderID    *uint    `json:"wecom_sender_id"`
	FeishuSenderID   *uint    `json:"feishu_sender_id"`
	TelegramSenderID *uint    `json:"telegram_sender_id"`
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
	WeComID    uint                 `json:"wecom"`
	FeishuID   uint                 `json:"feishu"`
	TelegramID uint                 `json:"telegram"`
	Selected   map[string]uint      `json:"selected"`
	Options    []NotifySenderOption `json:"options"`
}

type UpdateTenantNotifySettingsRequest struct {
	WeCom    *uint `json:"wecom"`
	Feishu   *uint `json:"feishu"`
	Telegram *uint `json:"telegram"`
}

func normalizeEmployeeChannels(raw []string) ([]string, error) {
	selected := map[string]bool{}
	for _, item := range raw {
		channel := strings.ToLower(strings.TrimSpace(item))
		if channel == "" {
			continue
		}
		switch channel {
		case model.LeadNotifyChannelInApp, model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram:
			selected[channel] = true
		default:
			return nil, fmt.Errorf("不支持的通知渠道: %s: %w", item, ErrInvalidInput)
		}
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
		if channel != "" {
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
	if req.TelegramChatID != nil {
		if err := validateTelegramChatID(*req.TelegramChatID); err != nil {
			return nil, fmt.Errorf("%s: %w", err, ErrInvalidInput)
		}
	}
	existingPref, err := s.prefs.GetPreference(ctx, targetID)
	if err != nil {
		return nil, err
	}
	senderValues := map[string]uint{
		model.LeadNotifyChannelWeCom:    0,
		model.LeadNotifyChannelFeishu:   0,
		model.LeadNotifyChannelTelegram: 0,
	}
	if existingPref != nil {
		senderValues[model.LeadNotifyChannelWeCom] = existingPref.WeComSenderID
		senderValues[model.LeadNotifyChannelFeishu] = existingPref.FeishuSenderID
		senderValues[model.LeadNotifyChannelTelegram] = existingPref.TelegramSenderID
	}
	senderRequests := []struct {
		channel string
		id      *uint
	}{
		{channel: model.LeadNotifyChannelWeCom, id: req.WeComSenderID},
		{channel: model.LeadNotifyChannelFeishu, id: req.FeishuSenderID},
		{channel: model.LeadNotifyChannelTelegram, id: req.TelegramSenderID},
	}
	for _, item := range senderRequests {
		if item.id == nil {
			continue
		}
		if *item.id > 0 {
			if err := s.validateTenantSenderAccount(ctx, item.channel, *item.id); err != nil {
				return nil, err
			}
		}
		senderValues[item.channel] = *item.id
	}
	if req.WeComUserID != nil || req.FeishuOpenID != nil || req.TelegramChatID != nil {
		if err := s.users.UpdateGuarded(ctx, targetID, func(current *model.SystemUser) error {
			if req.WeComUserID != nil {
				current.WeComUserID = strings.TrimSpace(*req.WeComUserID)
			}
			if req.FeishuOpenID != nil {
				current.FeishuOpenID = strings.TrimSpace(*req.FeishuOpenID)
			}
			if req.TelegramChatID != nil {
				current.TelegramChatID = strings.TrimSpace(*req.TelegramChatID)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	pref := &model.EmployeeNotifyPreference{
		UserID:           targetID,
		Channels:         model.JSONStrings(channels),
		EventTypes:       model.JSONStrings(eventTypes),
		WeComSenderID:    senderValues[model.LeadNotifyChannelWeCom],
		FeishuSenderID:   senderValues[model.LeadNotifyChannelFeishu],
		TelegramSenderID: senderValues[model.LeadNotifyChannelTelegram],
		UpdatedBy:        actorID,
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
	if req != nil && (req.WeComSenderID != nil || req.FeishuSenderID != nil || req.TelegramSenderID != nil) {
		return nil, fmt.Errorf("仅管理员可修改线索接收平台账号: %w", ErrInvalidInput)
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
		selected[strings.ToLower(strings.TrimSpace(row.Channel))] = row.PlatformAccountID
	}
	options := make([]NotifySenderOption, 0)
	wecomAccounts, err := s.prefs.ListWeComAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range wecomAccounts {
		acc := &wecomAccounts[i]
		ready := leadNotifyWeComCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "企业微信应用认证信息不完整")
		name := strings.TrimSpace(acc.CorpID)
		if name == "" {
			name = fmt.Sprintf("企业微信 #%d", acc.ID)
		}
		name = fmt.Sprintf("%s / 应用 %d", name, acc.AgentID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: model.LeadNotifyChannelWeCom, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	feishuAccounts, err := s.prefs.ListFeishuAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range feishuAccounts {
		acc := &feishuAccounts[i]
		ready := leadNotifyFeishuCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "飞书应用凭据未配置完整")
		name := notifySenderAccountName(acc.AccountName, "飞书应用", acc.ID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: model.LeadNotifyChannelFeishu, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	telegramAccounts, err := s.prefs.ListTelegramAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range telegramAccounts {
		acc := &telegramAccounts[i]
		ready := leadNotifyTelegramCredentialReady(acc)
		reason := employeeNotifyCredentialReason(ready, acc.Status, "Telegram 机器人 Token 未配置")
		name := notifySenderAccountName(acc.AccountName, "Telegram 机器人", acc.ID)
		options = append(options, NotifySenderOption{ID: acc.ID, Channel: model.LeadNotifyChannelTelegram, Name: name, Ready: ready, Reason: reason, PlatformAccountID: acc.ID})
	}
	return &TenantNotifySettings{
		WeComID:    selected[model.LeadNotifyChannelWeCom],
		FeishuID:   selected[model.LeadNotifyChannelFeishu],
		TelegramID: selected[model.LeadNotifyChannelTelegram],
		Selected:   selected,
		Options:    options,
	}, nil
}

func employeeNotifyCredentialReason(ready bool, status int, missingReason string) string {
	if ready {
		return ""
	}
	if status != 1 {
		return "账号已停用"
	}
	return missingReason
}

func (s *EmployeeNotifyService) UpdateTenantSettings(ctx context.Context, actorID uint, req *UpdateTenantNotifySettingsRequest) (*TenantNotifySettings, error) {
	if req == nil {
		return nil, fmt.Errorf("请求不能为空: %w", ErrInvalidInput)
	}
	updates := []struct {
		channel string
		id      *uint
	}{
		{channel: model.LeadNotifyChannelWeCom, id: req.WeCom},
		{channel: model.LeadNotifyChannelFeishu, id: req.Feishu},
		{channel: model.LeadNotifyChannelTelegram, id: req.Telegram},
	}
	for _, item := range updates {
		if item.id == nil || *item.id == 0 {
			continue
		}
		if err := s.validateTenantSenderAccount(ctx, item.channel, *item.id); err != nil {
			return nil, err
		}
	}
	for _, item := range updates {
		if item.id == nil {
			continue
		}
		if *item.id == 0 {
			if err := s.prefs.DeleteTenantSender(ctx, item.channel); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.prefs.UpsertTenantSender(ctx, &model.TenantNotifySender{Channel: item.channel, PlatformAccountID: *item.id, UpdatedBy: actorID}); err != nil {
			return nil, err
		}
	}
	return s.GetTenantSettings(ctx)
}

func (s *EmployeeNotifyService) validateTenantSenderAccount(ctx context.Context, channel string, id uint) error {
	if id == 0 {
		return fmt.Errorf("发送应用不能为空: %w", ErrInvalidInput)
	}
	switch channel {
	case model.LeadNotifyChannelWeCom:
		accounts, err := s.prefs.ListWeComAccounts(ctx)
		if err != nil {
			return err
		}
		for i := range accounts {
			if accounts[i].ID == id {
				if !leadNotifyWeComCredentialReady(&accounts[i]) {
					return fmt.Errorf("企业微信发送应用不可用，请检查启用状态和认证信息: %w", ErrInvalidInput)
				}
				return nil
			}
		}
	case model.LeadNotifyChannelFeishu:
		accounts, err := s.prefs.ListFeishuAccounts(ctx)
		if err != nil {
			return err
		}
		for i := range accounts {
			if accounts[i].ID == id {
				if !leadNotifyFeishuCredentialReady(&accounts[i]) {
					return fmt.Errorf("飞书发送应用不可用，请检查启用状态和凭据: %w", ErrInvalidInput)
				}
				return nil
			}
		}
	case model.LeadNotifyChannelTelegram:
		accounts, err := s.prefs.ListTelegramAccounts(ctx)
		if err != nil {
			return err
		}
		for i := range accounts {
			if accounts[i].ID == id {
				if !leadNotifyTelegramCredentialReady(&accounts[i]) {
					return fmt.Errorf("Telegram 发送应用不可用，请检查启用状态和 Token: %w", ErrInvalidInput)
				}
				return nil
			}
		}
	default:
		return fmt.Errorf("不支持的发送渠道: %w", ErrInvalidInput)
	}
	return fmt.Errorf("发送应用不存在或不属于当前租户: %w", ErrInvalidInput)
}

func (s *EmployeeNotifyService) tenantSenderMap(ctx context.Context) (map[string]*model.TenantNotifySender, error) {
	rows, err := s.prefs.ListTenantSenders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*model.TenantNotifySender, len(rows))
	for i := range rows {
		row := rows[i]
		out[strings.ToLower(strings.TrimSpace(row.Channel))] = &row
	}
	return out, nil
}

func (s *EmployeeNotifyService) buildSettings(ctx context.Context, user *model.SystemUser, pref *model.EmployeeNotifyPreference, configured bool, senders map[string]*model.TenantNotifySender) EmployeeNotifySettings {
	return *s.buildSettingsPtr(ctx, user, pref, configured, senders)
}

func (s *EmployeeNotifyService) buildSettingsPtr(ctx context.Context, user *model.SystemUser, pref *model.EmployeeNotifyPreference, configured bool, senders map[string]*model.TenantNotifySender) *EmployeeNotifySettings {
	channels := []string{}
	eventTypes := []string{}
	weComSenderID := uint(0)
	feishuSenderID := uint(0)
	telegramSenderID := uint(0)
	if configured && pref != nil {
		channels = employeeNotifyChannelsFromStrings(pref.Channels)
		eventTypes = employeeNotifyStringList(pref.EventTypes)
		weComSenderID = pref.WeComSenderID
		feishuSenderID = pref.FeishuSenderID
		telegramSenderID = pref.TelegramSenderID
	}
	gaps := []string{}
	readyMap := map[string]bool{}
	tid := s.tenantID(ctx)
	for _, channel := range channels {
		switch channel {
		case model.LeadNotifyChannelInApp:
			readyMap[channel] = true
		case model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram:
			accountID := uint(0)
			if configured && pref != nil {
				accountID = employeeNotifySenderIDForChannel(pref, channel)
			}
			if accountID == 0 && senders[channel] != nil {
				accountID = senders[channel].PlatformAccountID
			}
			ready, gap := employeeNotifyExternalReadiness(ctx, tid, user, channel, accountID)
			readyMap[channel] = ready
			if !ready {
				gaps = append(gaps, gap)
			}
		}
	}
	result := &EmployeeNotifySettings{
		UserID:           user.ID,
		Configured:       configured,
		Channels:         channels,
		EventTypes:       eventTypes,
		WeComUserID:      user.WeComUserID,
		FeishuOpenID:     user.FeishuOpenID,
		TelegramChatID:   user.TelegramChatID,
		WeComSenderID:    weComSenderID,
		FeishuSenderID:   feishuSenderID,
		TelegramSenderID: telegramSenderID,
		ReadinessGaps:    gaps,
		InAppReady:       containsEmployeeChannel(channels, model.LeadNotifyChannelInApp),
		WeComReady:       readyMap[model.LeadNotifyChannelWeCom],
		FeishuReady:      readyMap[model.LeadNotifyChannelFeishu],
		TelegramReady:    readyMap[model.LeadNotifyChannelTelegram],
	}
	return result
}

func employeeNotifySenderIDForChannel(pref *model.EmployeeNotifyPreference, channel string) uint {
	if pref == nil {
		return 0
	}
	switch channel {
	case model.LeadNotifyChannelWeCom:
		return pref.WeComSenderID
	case model.LeadNotifyChannelFeishu:
		return pref.FeishuSenderID
	case model.LeadNotifyChannelTelegram:
		return pref.TelegramSenderID
	default:
		return 0
	}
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
	switch channel {
	case model.LeadNotifyChannelInApp:
		return "站内通知"
	case model.LeadNotifyChannelWeCom:
		return "企业微信"
	case model.LeadNotifyChannelFeishu:
		return "飞书"
	case model.LeadNotifyChannelTelegram:
		return "Telegram"
	default:
		return channel
	}
}
