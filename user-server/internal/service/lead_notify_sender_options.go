package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

var ErrInvalidLeadNotifySenderChannel = fmt.Errorf("%w: 不支持的线索通知发送渠道", utils.ErrInvalidInput)

type LeadNotifySenderOption struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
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
	channel = strings.TrimSpace(channel)
	var options []LeadNotifySenderOption
	switch channel {
	case model.LeadNotifyChannelWeCom:
		accounts, err := s.repository.ListWeCom(ctx)
		if err != nil {
			return nil, err
		}
		options = make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, LeadNotifySenderOption{
				ID:   accounts[i].ID,
				Name: fmt.Sprintf("%s / 应用 %d", strings.TrimSpace(accounts[i].CorpID), accounts[i].AgentID),
			})
		}
	case model.LeadNotifyChannelFeishu:
		accounts, err := s.repository.ListFeishu(ctx)
		if err != nil {
			return nil, err
		}
		options = make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, LeadNotifySenderOption{
				ID:   accounts[i].ID,
				Name: notifySenderAccountName(accounts[i].AccountName, "飞书应用", accounts[i].ID),
			})
		}
	case model.LeadNotifyChannelTelegram:
		accounts, err := s.repository.ListTelegram(ctx)
		if err != nil {
			return nil, err
		}
		options = make([]LeadNotifySenderOption, 0, len(accounts))
		for i := range accounts {
			options = append(options, LeadNotifySenderOption{
				ID:   accounts[i].ID,
				Name: notifySenderAccountName(accounts[i].AccountName, "Telegram 应用", accounts[i].ID),
			})
		}
	default:
		return nil, ErrInvalidLeadNotifySenderChannel
	}
	return options, nil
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
		strings.TrimSpace(account.CorpSecret) != "" && account.AgentID > 0
}

func leadNotifyFeishuCredentialReady(account *model.FeishuAccount) bool {
	return account != nil && account.Status == 1 && strings.TrimSpace(account.AppID) != "" &&
		strings.TrimSpace(account.AppSecret) != ""
}

func leadNotifyTelegramCredentialReady(account *model.TelegramAccount) bool {
	return account != nil && account.Status == 1 && strings.TrimSpace(account.BotToken) != ""
}
