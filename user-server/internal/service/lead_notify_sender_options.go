package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

var ErrInvalidLeadNotifySenderChannel = fmt.Errorf("%w: 不支持的线索通知发送渠道", utils.ErrInvalidInput)

type LeadNotifySenderOption struct {
	ID                uint   `json:"id"`
	Name              string `json:"name"`
	Platform          string `json:"platform"`
	PlatformAccountID uint   `json:"platform_account_id"`
	ChannelAccountID  uint   `json:"channel_account_id,omitempty"`
	Ready             bool   `json:"ready"`
}

type LeadNotifySenderOptionsService interface {
	List(ctx context.Context, channel string) ([]LeadNotifySenderOption, error)
}

type leadNotifySenderOptionsService struct {
	repository repository.LeadNotifySenderOptionsRepository
}

func NewLeadNotifySenderOptionsService() LeadNotifySenderOptionsService {
	return NewLeadNotifySenderOptionsServiceWithRepository(repository.NewLeadNotifySenderOptionsRepository(nil))
}

func NewLeadNotifySenderOptionsServiceWithRepository(repository repository.LeadNotifySenderOptionsRepository) LeadNotifySenderOptionsService {
	return &leadNotifySenderOptionsService{repository: repository}
}

func (s *leadNotifySenderOptionsService) List(ctx context.Context, channel string) ([]LeadNotifySenderOption, error) {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	profile, ok := leadNotifyChannelProfileOf(normalized)
	if !ok || isInternalLeadNotifyChannel(normalized) {
		return nil, ErrInvalidLeadNotifySenderChannel
	}
	mappings, err := s.repository.ListMappings(ctx, profile.code)
	if err != nil {
		return nil, err
	}
	channelAccountByPlatformID := make(map[uint]uint, len(mappings))
	for i := range mappings {
		channelAccountByPlatformID[mappings[i].PlatformAccountID] = mappings[i].ChannelAccountID
	}
	loader, ok := leadNotifySenderOptionLoaders[profile.code]
	if !ok {
		return nil, ErrInvalidLeadNotifySenderChannel
	}
	return loader(s, ctx, profile.code, channelAccountByPlatformID)
}

var leadNotifySenderOptionLoaders = map[string]func(s *leadNotifySenderOptionsService, ctx context.Context, channel string, channelAccountByPlatformID map[uint]uint) ([]LeadNotifySenderOption, error){
	channelgroup.CodeWeCom: func(s *leadNotifySenderOptionsService, ctx context.Context, channel string, channelAccountByPlatformID map[uint]uint) ([]LeadNotifySenderOption, error) {
		accounts, err := s.repository.ListWeCom(ctx)
		if err != nil {
			return nil, err
		}
		options := make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, newLeadNotifySenderOption(channel, accounts[i].ID,
				fmt.Sprintf("%s / 应用 %d", strings.TrimSpace(accounts[i].CorpID), accounts[i].AgentID),
				channelAccountByPlatformID[accounts[i].ID]))
		}
		return options, nil
	},
	channelgroup.CodeFeishu: func(s *leadNotifySenderOptionsService, ctx context.Context, channel string, channelAccountByPlatformID map[uint]uint) ([]LeadNotifySenderOption, error) {
		accounts, err := s.repository.ListFeishu(ctx)
		if err != nil {
			return nil, err
		}
		options := make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, newLeadNotifySenderOption(channel, accounts[i].ID,
				notifySenderAccountName(accounts[i].AccountName, "飞书应用", accounts[i].ID),
				channelAccountByPlatformID[accounts[i].ID]))
		}
		return options, nil
	},
	channelgroup.CodeTelegram: func(s *leadNotifySenderOptionsService, ctx context.Context, channel string, channelAccountByPlatformID map[uint]uint) ([]LeadNotifySenderOption, error) {
		accounts, err := s.repository.ListTelegram(ctx)
		if err != nil {
			return nil, err
		}
		options := make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, newLeadNotifySenderOption(channel, accounts[i].ID,
				notifySenderAccountName(accounts[i].AccountName, "Telegram 应用", accounts[i].ID),
				channelAccountByPlatformID[accounts[i].ID]))
		}
		return options, nil
	},
}

func newLeadNotifySenderOption(platform string, platformAccountID uint, name string, channelAccountID uint) LeadNotifySenderOption {
	return LeadNotifySenderOption{
		ID:                platformAccountID,
		Name:              name,
		Platform:          platform,
		PlatformAccountID: platformAccountID,
		ChannelAccountID:  channelAccountID,
		Ready:             true,
	}
}

func notifySenderAccountName(name, fallback string, id uint) string {
	name = strings.TrimSpace(name)
	if name != "" {
		return name
	}
	return fmt.Sprintf("%s #%d", fallback, id)
}

func leadNotifyWeComCredentialReady(account *model.WeComAccount) bool {
	return account != nil && account.Status == 1 && strings.TrimSpace(account.CorpID) != "" &&
		(strings.TrimSpace(account.AgentSecret) != "" || strings.TrimSpace(account.CorpSecret) != "") && account.AgentID > 0
}

func leadNotifyFeishuCredentialReady(account *model.FeishuAccount) bool {
	return account != nil && account.Status == 1 && strings.TrimSpace(account.AppID) != "" &&
		strings.TrimSpace(account.AppSecret) != ""
}

func leadNotifyTelegramCredentialReady(account *model.TelegramAccount) bool {
	return account != nil && account.Status == 1 && strings.TrimSpace(account.BotToken) != ""
}
