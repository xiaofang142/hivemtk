package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var (
	ErrWeComCSConfiguration = errors.New("微信客服配置无效")
	ErrWeComCSDuplicate     = repository.ErrWeComCSAccountExists
	ErrWeComCSNotFound      = repository.ErrWeComCSAccountMissing
	ErrWeComCSIdentity      = repository.ErrPlatformAccountIdentity
	ErrWeComCSUnavailable   = repository.ErrChannelAccountChannelUnavailable
)

type WeComCSAccountService struct {
	accounts *repository.WeComCSAccountRepository
	linker   *PlatformAccountLinker
}

func NewWeComCSAccountService() *WeComCSAccountService {
	return &WeComCSAccountService{accounts: repository.NewWeComCSAccountRepository(), linker: NewPlatformAccountLinker()}
}

type WeComCSAccountInput struct {
	AccountName    string `json:"account_name"`
	CorpID         string `json:"corp_id"`
	OpenKfID       string `json:"open_kfid"`
	Secret         string `json:"secret"`
	CallbackToken  string `json:"callback_token"`
	EncodingAESKey string `json:"encoding_aes_key"`
	AIAgentEnabled bool   `json:"ai_agent_enabled"`
}

type WeComCSAccountUpdate struct {
	Secret         *string `json:"secret"`
	CallbackToken  *string `json:"callback_token"`
	EncodingAESKey *string `json:"encoding_aes_key"`
	AIAgentEnabled *bool   `json:"ai_agent_enabled"`
	Status         *int    `json:"status"`
}

type WeComCSAccountView struct {
	ID               uint       `json:"id"`
	AccountName      string     `json:"account_name"`
	CorpID           string     `json:"corp_id"`
	OpenKfID         string     `json:"open_kfid"`
	AIAgentEnabled   bool       `json:"ai_agent_enabled"`
	Status           int        `json:"status"`
	ChannelAccountID uint       `json:"channel_account_id"`
	CallbackPath     string     `json:"callback_path"`
	CursorUpdated    *time.Time `json:"cursor_updated_at"`
}

func weComCSAccountView(account *model.WeComCSAccount, channelAccountID uint, code string) WeComCSAccountView {
	view := WeComCSAccountView{ID: account.ID, AccountName: account.AccountName, CorpID: account.CorpID, OpenKfID: account.OpenKfID,
		Status: account.Status, AIAgentEnabled: account.AIAgentEnabled, ChannelAccountID: channelAccountID, CursorUpdated: account.CursorUpdated}
	if channelAccountID != 0 && code != "" {
		view.CallbackPath = fmt.Sprintf("/api/webhook/wecomcs/%d?identify_code=%s", account.ID, url.QueryEscape(code))
	}
	return view
}

func (s *WeComCSAccountService) linkedView(ctx context.Context, account *model.WeComCSAccount) WeComCSAccountView {
	channelAccountID, code := s.linker.IdentityFor(ctx, account.TenantID, model.ChannelWeComCS, account.ID)
	return weComCSAccountView(account, channelAccountID, code)
}

func (s *WeComCSAccountService) List(ctx context.Context) ([]WeComCSAccountView, error) {
	accounts, err := s.accounts.ListConfigured(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]WeComCSAccountView, 0, len(accounts))
	for i := range accounts {
		views = append(views, s.linkedView(ctx, &accounts[i]))
	}
	return views, nil
}

func validWeComCSField(value string, maxLength int) bool {
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n\x00") && utf8.RuneCountInString(value) <= maxLength
}

func validWeComCSKey(key string) bool {
	if len(key) != 43 {
		return false
	}
	decoded, err := base64.RawStdEncoding.DecodeString(key)
	return err == nil && len(decoded) == 32
}

func (s *WeComCSAccountService) Create(ctx context.Context, ownerID uint, input WeComCSAccountInput) (*WeComCSAccountView, error) {
	if !validWeComCSField(input.AccountName, 100) || !validWeComCSField(input.CorpID, 100) || !validWeComCSField(input.OpenKfID, 100) ||
		!validWeComCSField(input.Secret, 200) || !validWeComCSField(input.CallbackToken, 200) || !validWeComCSKey(input.EncodingAESKey) {
		return nil, ErrWeComCSConfiguration
	}
	account := &model.WeComCSAccount{OwnerUserID: ownerID, AccountName: input.AccountName, CorpID: input.CorpID, OpenKfID: input.OpenKfID,
		Secret: input.Secret, Token: input.CallbackToken, AESKey: input.EncodingAESKey, AIAgentEnabled: input.AIAgentEnabled, Status: 1}
	linked, err := s.accounts.CreateLinked(ctx, account)
	if err != nil {
		return nil, err
	}
	view := weComCSAccountView(account, linked.ID, linked.IdentifyCode)
	return &view, nil
}

func (s *WeComCSAccountService) Update(ctx context.Context, id uint, input WeComCSAccountUpdate) (*WeComCSAccountView, error) {
	changes := make(map[string]any)
	for column, value := range map[string]*string{"secret": input.Secret, "token": input.CallbackToken} {
		if value != nil {
			if !validWeComCSField(*value, 200) {
				return nil, ErrWeComCSConfiguration
			}
			changes[column] = *value
		}
	}
	if input.EncodingAESKey != nil {
		if !validWeComCSKey(*input.EncodingAESKey) {
			return nil, ErrWeComCSConfiguration
		}
		changes["aes_key"] = *input.EncodingAESKey
	}
	if input.Status != nil {
		if *input.Status != 0 && *input.Status != 1 {
			return nil, ErrWeComCSConfiguration
		}
		changes["status"] = *input.Status
	}
	if input.AIAgentEnabled != nil {
		changes["ai_agent_enabled"] = *input.AIAgentEnabled
	}
	if len(changes) == 0 {
		return nil, ErrWeComCSConfiguration
	}
	account, err := s.accounts.UpdateConfiguration(ctx, id, changes)
	if err != nil {
		return nil, err
	}
	view := s.linkedView(ctx, account)
	return &view, nil
}
