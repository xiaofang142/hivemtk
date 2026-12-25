package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var (
	ErrWeComCSConfiguration = errors.New("微信客服配置无效")
	ErrWeComCSVerification  = errors.New("微信客服账号验证失败")
	ErrWeComCSDuplicate     = repository.ErrAdapterAccountConflict
	ErrWeComCSNotFound      = repository.ErrAdapterAccountNotFound
	ErrWeComCSIdentity      = repository.ErrPlatformAccountIdentity
	ErrWeComCSUnavailable   = repository.ErrChannelAccountChannelUnavailable
)

var (
	weComCSAccountClientFactoryMu sync.RWMutex
	weComCSAccountClientFactory   func() *wecomcs.Client
)

func SetWeComCSAccountClientFactoryForTest(fn func() *wecomcs.Client) {
	weComCSAccountClientFactoryMu.Lock()
	weComCSAccountClientFactory = fn
	weComCSAccountClientFactoryMu.Unlock()
}

func newWeComCSAccountClient() *wecomcs.Client {
	weComCSAccountClientFactoryMu.RLock()
	factory := weComCSAccountClientFactory
	weComCSAccountClientFactoryMu.RUnlock()
	if factory != nil {
		return factory()
	}
	return wecomcs.NewClient()
}

type WeComCSAccountService struct {
	accounts *repository.AdapterAccountRepository
	linker   *PlatformAccountLinker
}

func NewWeComCSAccountService() *WeComCSAccountService {
	return NewWeComCSAccountServiceWithDeps(nil, nil)
}

func NewWeComCSAccountServiceWithDeps(accounts *repository.AdapterAccountRepository, linker *PlatformAccountLinker) *WeComCSAccountService {
	if accounts == nil {
		accounts = repository.NewAdapterAccountRepository("wecomcs")
	}
	if linker == nil {
		linker = NewPlatformAccountLinker()
	}
	return &WeComCSAccountService{accounts: accounts, linker: linker}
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
	AccountName    *string `json:"account_name"`
	OpenKfID       *string `json:"open_kfid"`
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

func weComCSAccountView(account *model.AdapterAccount, channelAccountID uint, code string) WeComCSAccountView {
	view := WeComCSAccountView{ID: account.ID, AccountName: account.AccountName, CorpID: account.CorpID, OpenKfID: account.OpenKfID,
		Status: account.Status, AIAgentEnabled: account.AIAgentEnabled, ChannelAccountID: channelAccountID, CursorUpdated: account.CursorUpdated}
	if channelAccountID != 0 && code != "" {
		view.CallbackPath = fmt.Sprintf("/api/webhook/wecomcs/%d?identify_code=%s", account.ID, url.QueryEscape(code))
	}
	return view
}

func (s *WeComCSAccountService) linkedView(ctx context.Context, account *model.AdapterAccount) WeComCSAccountView {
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

func verifyWeComCSAccount(ctx context.Context, corpID, secret, openKfID string) error {
	client := newWeComCSAccountClient()
	token, err := client.GetToken(ctx, corpID, secret)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWeComCSVerification, err)
	}
	accounts, err := client.ListAccounts(ctx, token)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWeComCSVerification, err)
	}
	for _, account := range accounts {
		if account.OpenKfID == openKfID {
			return nil
		}
	}
	return ErrWeComCSVerification
}

func (s *WeComCSAccountService) Create(ctx context.Context, ownerID uint, input WeComCSAccountInput) (*WeComCSAccountView, error) {
	if !validWeComCSField(input.AccountName, 100) || !validWeComCSField(input.CorpID, 100) || !validWeComCSField(input.OpenKfID, 100) ||
		!validWeComCSField(input.Secret, 200) || !validWeComCSField(input.CallbackToken, 200) || !validWeComCSKey(input.EncodingAESKey) {
		return nil, ErrWeComCSConfiguration
	}
	if err := verifyWeComCSAccount(ctx, input.CorpID, input.Secret, input.OpenKfID); err != nil {
		return nil, err
	}
	account := &model.AdapterAccount{OwnerUserID: ownerID, AccountName: input.AccountName, CorpID: input.CorpID, OpenKfID: input.OpenKfID,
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
	if input.AccountName != nil {
		if !validWeComCSField(*input.AccountName, 100) {
			return nil, ErrWeComCSConfiguration
		}
		changes["account_name"] = *input.AccountName
	}
	if input.OpenKfID != nil && !validWeComCSField(*input.OpenKfID, 100) {
		return nil, ErrWeComCSConfiguration
	}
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
	if input.OpenKfID != nil {
		existing, err := s.accounts.GetConfigured(ctx, id)
		if err != nil {
			return nil, err
		}
		secret := existing.Secret
		if input.Secret != nil {
			secret = *input.Secret
		}
		if err := verifyWeComCSAccount(ctx, existing.CorpID, secret, *input.OpenKfID); err != nil {
			return nil, err
		}
		if *input.OpenKfID != existing.OpenKfID {
			changes["open_kfid"] = *input.OpenKfID
			changes["sync_cursor"] = ""
			changes["cursor_updated_at"] = nil
		}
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

func (s *WeComCSAccountService) Delete(ctx context.Context, id uint) error {
	return s.accounts.DeleteConfigured(ctx, id)
}
