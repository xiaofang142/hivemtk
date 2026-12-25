package service

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tgbot"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

var (
	ErrAdapterAccountInvalid           = errors.New("适配器账号配置无效")
	ErrAdapterAccountUnsupportedGroup  = errors.New("不支持的适配器分组")
	ErrAdapterAccountUnsupportedAction = errors.New("当前适配器分组不支持该操作")
	ErrAdapterAccountNotFound          = errors.New("平台应用账号不存在")
	ErrAdapterAccountConflict          = repository.ErrAdapterAccountConflict
	ErrAdapterAccountVerification      = errors.New("平台应用账号验证失败")
	ErrAdapterAccountActionFailed      = errors.New("平台应用操作失败")
	ErrAdapterAccountForbidden         = errors.New("当前租户无法使用该平台分组")
)

var supportedAdapterGroups = []string{"feishu", "wecom", "wecomcs", "telegram"}

var supportedAdapterGroupSet = map[string]bool{
	"feishu":   true,
	"wecom":    true,
	"wecomcs":  true,
	"telegram": true,
}

func normalizeAdapterGroup(groupCode string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(groupCode))
	if !supportedAdapterGroupSet[normalized] {
		return "", ErrAdapterAccountUnsupportedGroup
	}
	return normalized, nil
}

type AdapterAccountListQuery struct {
	GroupCode string
	Keyword   string
	Status    *int
	Page      int
	PageSize  int
}

type AdapterAccountRequest struct {
	GroupCode      string  `json:"group_code"`
	AccountName    *string `json:"account_name"`
	Status         *int    `json:"status"`
	WebhookEnabled *bool   `json:"webhook_enabled"`
	AIAgentEnabled *bool   `json:"ai_agent_enabled"`

	AppID             *string `json:"app_id"`
	AppSecret         *string `json:"app_secret"`
	VerificationToken *string `json:"verification_token"`
	EncryptKey        *string `json:"encrypt_key"`

	CorpID         *string `json:"corp_id"`
	CorpSecret     *string `json:"corp_secret"`
	AgentID        *int    `json:"agent_id"`
	AgentSecret    *string `json:"agent_secret"`
	CallbackToken  *string `json:"callback_token"`
	EncodingAESKey *string `json:"encoding_aes_key"`
	WebhookPath    *string `json:"webhook_path"`

	Secret   *string `json:"secret"`
	OpenKfID *string `json:"open_kfid"`
	Token    *string `json:"token"`
	AESKey   *string `json:"aes_key"`

	BotToken      *string `json:"bot_token"`
	BotUsername   *string `json:"bot_username"`
	WebhookURL    *string `json:"webhook_url"`
	WebhookSecret *string `json:"webhook_secret"`
}

type AdapterTestSendInput struct {
	OpenID  string `json:"open_id"`
	Content string `json:"content"`
	ChatID  int64  `json:"chat_id"`
	Text    string `json:"text"`
	ToUser  string `json:"to_user"`
	ToParty string `json:"to_party"`
	ToType  string `json:"to_type"`
	MsgType string `json:"msg_type"`
	MediaID string `json:"media_id"`
	Title   string `json:"title"`
	Desc    string `json:"desc"`
	URL     string `json:"url"`
	PicURL  string `json:"pic_url"`
}

type AdapterAccountView struct {
	ID             uint   `json:"id"`
	GroupCode      string `json:"group_code"`
	AccountName    string `json:"account_name"`
	Status         int    `json:"status"`
	WebhookEnabled bool   `json:"webhook_enabled"`
	AIAgentEnabled bool   `json:"ai_agent_enabled"`
	OwnerUserID    uint   `json:"owner_user_id,omitempty"`

	AppID       string `json:"app_id,omitempty"`
	CorpID      string `json:"corp_id,omitempty"`
	AgentID     int    `json:"agent_id,omitempty"`
	OpenKfID    string `json:"open_kfid,omitempty"`
	BotUsername string `json:"bot_username,omitempty"`
	WebhookURL  string `json:"webhook_url,omitempty"`
	WebhookPath string `json:"webhook_path,omitempty"`

	AppSecretMasked         string `json:"app_secret_masked,omitempty"`
	VerificationTokenMasked string `json:"verification_token_masked,omitempty"`
	EncryptKeyMasked        string `json:"encrypt_key_masked,omitempty"`
	CorpSecretMasked        string `json:"corp_secret_masked,omitempty"`
	AgentSecretMasked       string `json:"agent_secret_masked,omitempty"`
	CallbackTokenMasked     string `json:"callback_token_masked,omitempty"`
	EncodingAESKeyMasked    string `json:"encoding_aes_key_masked,omitempty"`
	SecretMasked            string `json:"secret_masked,omitempty"`
	TokenMasked             string `json:"token_masked,omitempty"`
	AESKeyMasked            string `json:"aes_key_masked,omitempty"`
	BotTokenMasked          string `json:"bot_token_masked,omitempty"`
	WebhookSecretMasked     string `json:"webhook_secret_masked,omitempty"`
	AccessTokenMasked       string `json:"access_token_masked,omitempty"`

	ChannelAccountID uint       `json:"channel_account_id,omitempty"`
	IdentifyCode     string     `json:"identify_code,omitempty"`
	CallbackPath     string     `json:"callback_path,omitempty"`
	LastSyncAt       *time.Time `json:"last_sync_at,omitempty"`
	LastErrorAt      *time.Time `json:"last_error_at,omitempty"`
	LastErrorMsg     string     `json:"last_error_msg,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type AdapterAccountService interface {
	List(ctx context.Context, tenantID uint, query AdapterAccountListQuery) ([]AdapterAccountView, int64, error)
	Get(ctx context.Context, tenantID uint, groupCode string, id uint) (*AdapterAccountView, error)
	Create(ctx context.Context, tenantID, ownerID uint, groupCode string, req AdapterAccountRequest) (*AdapterAccountView, error)
	Update(ctx context.Context, tenantID uint, groupCode string, id uint, req AdapterAccountRequest) (*AdapterAccountView, error)
	Delete(ctx context.Context, tenantID uint, groupCode string, id uint) error
	SetStatus(ctx context.Context, tenantID uint, groupCode string, id uint, status int) (*AdapterAccountView, error)
	TestSend(ctx context.Context, tenantID uint, groupCode string, id uint, input AdapterTestSendInput) error
	RefreshToken(ctx context.Context, tenantID uint, groupCode string, id uint) (*AdapterAccountView, error)
	RegisterWebhook(ctx context.Context, tenantID uint, groupCode string, id uint, webhookURL, fallbackURL string) (*AdapterAccountView, error)
}

type adapterAccountService struct {
	repos             map[string]*repository.AdapterAccountRepository
	linker            *PlatformAccountLinker
	notify            *EmployeeNotifyService
	feishu            *FeishuService
	feishuIntegration *FeishuIntegrationService
	wecom             *WeComService
	wecomcs           *WeComCSAccountService
	telegram          *TelegramService
}

func NewAdapterAccountService() AdapterAccountService {
	repos := map[string]*repository.AdapterAccountRepository{
		"feishu":   repository.NewAdapterAccountRepository("feishu"),
		"wecom":    repository.NewAdapterAccountRepository("wecom"),
		"wecomcs":  repository.NewAdapterAccountRepository("wecomcs"),
		"telegram": repository.NewAdapterAccountRepository("telegram"),
	}
	return newAdapterAccountService(repos, NewPlatformAccountLinker(), NewEmployeeNotifyService())
}

func NewAdapterAccountServiceWithDB(db *gorm.DB) AdapterAccountService {
	repos := map[string]*repository.AdapterAccountRepository{
		"feishu":   repository.NewAdapterAccountRepositoryWithDB("feishu", db),
		"wecom":    repository.NewAdapterAccountRepositoryWithDB("wecom", db),
		"wecomcs":  repository.NewAdapterAccountRepositoryWithDB("wecomcs", db),
		"telegram": repository.NewAdapterAccountRepositoryWithDB("telegram", db),
	}
	linker := NewPlatformAccountLinkerWithDeps(
		repository.NewChannelAccountRepositoryWithDB(db),
		repository.NewPlatformChannelAccountRepositoryWithDB(db),
		NewChannelIdentifyServiceWithRepos(repository.NewChannelAccountRepositoryWithDB(db)),
	)
	notify := NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(db), nil)
	return newAdapterAccountService(repos, linker, notify)
}

func newAdapterAccountService(repos map[string]*repository.AdapterAccountRepository, linker *PlatformAccountLinker, notify *EmployeeNotifyService) *adapterAccountService {
	feishuRepo := repos["feishu"]
	return &adapterAccountService{
		repos:             repos,
		linker:            linker,
		notify:            notify,
		feishu:            NewFeishuService(feishuRepo),
		feishuIntegration: NewFeishuIntegrationService(feishuRepo),
		wecom:             NewWeComServiceWithRepo(repos["wecom"]),
		wecomcs:           NewWeComCSAccountServiceWithDeps(repos["wecomcs"], linker),
		telegram:          NewTelegramService(repos["telegram"]),
	}
}

func adapterTenantContext(ctx context.Context, tenantID uint) (context.Context, error) {
	if tenantID == 0 {
		return nil, ErrAdapterAccountForbidden
	}
	return tenant.WithTenantID(ctx, tenantID), nil
}

func maskAdapterCredential(value string) string {
	if value == "" {
		return ""
	}
	if len(value) <= 4 {
		return WeComSecretMask
	}
	return WeComSecretMask + value[len(value)-4:]
}

func credentialChanged(input, existing string) (string, bool) {
	value := strings.TrimSpace(input)
	if value == "" {
		return "", false
	}
	if value == maskAdapterCredential(existing) || strings.HasPrefix(value, WeComSecretMask) {
		return "", false
	}
	return value, true
}

func optionalString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func firstProvidedString(canonical, alias *string) (string, bool) {
	if canonical != nil {
		return strings.TrimSpace(*canonical), true
	}
	if alias != nil {
		return strings.TrimSpace(*alias), true
	}
	return "", false
}

func boolOr(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func adapterStatusValue(status *int) (int, error) {
	if status == nil {
		return 1, nil
	}
	if *status != 0 && *status != 1 {
		return 0, ErrAdapterAccountInvalid
	}
	return *status, nil
}

func (s *adapterAccountService) getAccountModel(ctx context.Context, tenantID uint, groupCode string, id uint) (*model.AdapterAccount, error) {
	if id == 0 {
		return nil, ErrAdapterAccountInvalid
	}
	repo := s.repos[groupCode]
	if repo == nil {
		return nil, ErrAdapterAccountUnsupportedGroup
	}
	account, err := repo.GetConfigured(ctx, id)
	if err != nil {
		return nil, normalizeAdapterError(err)
	}
	if account == nil || account.TenantID != tenantID {
		return nil, ErrAdapterAccountNotFound
	}
	return account, nil
}

func normalizeAdapterError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, repository.ErrAdapterAccountConflict), errors.Is(err, ErrWeComCSDuplicate):
		return ErrAdapterAccountConflict
	case errors.Is(err, repository.ErrAdapterAccountNotFound), errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, ErrWeComAccountNotFound):
		return ErrAdapterAccountNotFound
	case errors.Is(err, ErrWeComConfiguration), errors.Is(err, ErrWeComCSConfiguration):
		return ErrAdapterAccountInvalid
	case errors.Is(err, ErrWeComCSVerification):
		return ErrAdapterAccountVerification
	case errors.Is(err, ErrWeComCSIdentity), errors.Is(err, repository.ErrPlatformAccountIdentity), errors.Is(err, ErrWeComCSUnavailable), errors.Is(err, repository.ErrChannelAccountChannelUnavailable):
		return ErrAdapterAccountForbidden
	}
	return err
}

func adapterCallbackPath(groupCode string, accountID uint, identifyCode string) string {
	if identifyCode == "" {
		return ""
	}
	return "/api/webhook/" + groupCode + "/" + strconv.FormatUint(uint64(accountID), 10) + "?identify_code=" + url.QueryEscape(identifyCode)
}

func (s *adapterAccountService) buildView(ctx context.Context, tenantID uint, groupCode string, account *model.AdapterAccount) *AdapterAccountView {
	view := &AdapterAccountView{
		ID:             account.ID,
		GroupCode:      groupCode,
		AccountName:    account.AccountName,
		Status:         account.Status,
		WebhookEnabled: account.WebhookEnabled,
		AIAgentEnabled: account.AIAgentEnabled,
		OwnerUserID:    account.OwnerUserID,
		LastSyncAt:     account.LastSyncAt,
		LastErrorAt:    account.LastErrorAt,
		LastErrorMsg:   account.LastErrorMsg,
		CreatedAt:      account.CreatedAt,
		UpdatedAt:      account.UpdatedAt,
	}
	if account.GroupCode != "" {
		view.GroupCode = account.GroupCode
	}
	view.AccessTokenMasked = maskAdapterCredential(account.AccessToken)
	switch groupCode {
	case "feishu":
		view.AppID = account.AppID
		view.AppSecretMasked = maskAdapterCredential(account.AppSecret)
		view.VerificationTokenMasked = maskAdapterCredential(account.VerificationToken)
		view.EncryptKeyMasked = maskAdapterCredential(account.EncryptKey)
	case "wecom":
		view.CorpID = account.CorpID
		view.AgentID = account.AgentID
		view.WebhookPath = account.WebhookPath
		view.CorpSecretMasked = maskAdapterCredential(account.CorpSecret)
		view.AgentSecretMasked = maskAdapterCredential(account.AgentSecret)
		view.CallbackTokenMasked = maskAdapterCredential(account.CallbackToken)
		view.EncodingAESKeyMasked = maskAdapterCredential(account.EncodingAESKey)
	case "wecomcs":
		view.CorpID = account.CorpID
		view.OpenKfID = account.OpenKfID
		view.SecretMasked = maskAdapterCredential(account.Secret)
		view.TokenMasked = maskAdapterCredential(account.Token)
		view.AESKeyMasked = maskAdapterCredential(account.AESKey)
	case "telegram":
		view.BotUsername = account.BotUsername
		view.WebhookURL = account.WebhookURL
		view.BotTokenMasked = maskAdapterCredential(account.BotToken)
		view.WebhookSecretMasked = maskAdapterCredential(account.WebhookSecret)
	}
	if s.linker != nil {
		view.ChannelAccountID, view.IdentifyCode = s.linker.IdentityFor(ctx, tenantID, groupCode, account.ID)
	}
	if view.IdentifyCode != "" {
		view.CallbackPath = adapterCallbackPath(groupCode, account.ID, view.IdentifyCode)
	}
	if groupCode == "telegram" {
		view.WebhookURL = WithIdentifyCode(account.WebhookURL, view.IdentifyCode)
	}
	return view
}

func adapterViewMatchesKeyword(view *AdapterAccountView, keyword string) bool {
	if view == nil {
		return false
	}
	haystacks := []string{
		view.GroupCode,
		view.AccountName,
		view.AppID,
		view.CorpID,
		view.OpenKfID,
		view.BotUsername,
		view.WebhookURL,
		view.CallbackPath,
		view.IdentifyCode,
		strconv.FormatUint(uint64(view.ID), 10),
		strconv.FormatUint(uint64(view.ChannelAccountID), 10),
	}
	for _, item := range haystacks {
		if item != "" && strings.Contains(strings.ToLower(item), keyword) {
			return true
		}
	}
	if view.AgentID > 0 && strings.Contains(strconv.Itoa(view.AgentID), keyword) {
		return true
	}
	return false
}

func (s *adapterAccountService) List(ctx context.Context, tenantID uint, query AdapterAccountListQuery) ([]AdapterAccountView, int64, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, 0, err
	}
	if query.Status != nil && *query.Status != 0 && *query.Status != 1 {
		return nil, 0, ErrAdapterAccountInvalid
	}
	groups := supportedAdapterGroups
	if strings.TrimSpace(query.GroupCode) != "" {
		group, gerr := normalizeAdapterGroup(query.GroupCode)
		if gerr != nil {
			return nil, 0, gerr
		}
		groups = []string{group}
	}
	keyword := strings.ToLower(strings.TrimSpace(query.Keyword))
	views := make([]AdapterAccountView, 0)
	for _, group := range groups {
		repo := s.repos[group]
		if repo == nil {
			continue
		}
		rows, err := repo.ListConfigured(ctx)
		if err != nil {
			return nil, 0, normalizeAdapterError(err)
		}
		for i := range rows {
			if rows[i].TenantID != tenantID {
				continue
			}
			if query.Status != nil && rows[i].Status != *query.Status {
				continue
			}
			view := s.buildView(ctx, tenantID, group, &rows[i])
			if keyword != "" && !adapterViewMatchesKeyword(view, keyword) {
				continue
			}
			views = append(views, *view)
		}
	}
	total := int64(len(views))
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	start := (page - 1) * pageSize
	if start >= len(views) {
		return []AdapterAccountView{}, total, nil
	}
	end := start + pageSize
	if end > len(views) {
		end = len(views)
	}
	return views[start:end], total, nil
}

func (s *adapterAccountService) Get(ctx context.Context, tenantID uint, groupCode string, id uint) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	account, err := s.getAccountModel(ctx, tenantID, group, id)
	if err != nil {
		return nil, err
	}
	return s.buildView(ctx, tenantID, group, account), nil
}

func (s *adapterAccountService) Create(ctx context.Context, tenantID, ownerID uint, groupCode string, req AdapterAccountRequest) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GroupCode) != "" {
		bodyGroup, gerr := normalizeAdapterGroup(req.GroupCode)
		if gerr != nil || bodyGroup != group {
			return nil, ErrAdapterAccountInvalid
		}
	}
	accountName := optionalString(req.AccountName)
	if accountName == "" || utf8.RuneCountInString(accountName) > 100 {
		return nil, ErrAdapterAccountInvalid
	}
	status, err := adapterStatusValue(req.Status)
	if err != nil {
		return nil, err
	}
	var createdID uint
	switch group {
	case "feishu":
		appID := optionalString(req.AppID)
		appSecret := optionalString(req.AppSecret)
		if appID == "" || appSecret == "" {
			return nil, ErrAdapterAccountInvalid
		}
		account := &model.AdapterAccount{
			TenantID:          tenantID,
			GroupCode:         group,
			OwnerUserID:       ownerID,
			AccountName:       accountName,
			Status:            1,
			AppID:             appID,
			AppSecret:         appSecret,
			VerificationToken: optionalString(req.VerificationToken),
			EncryptKey:        optionalString(req.EncryptKey),
			WebhookEnabled:    boolOr(req.WebhookEnabled, false),
			AIAgentEnabled:    boolOr(req.AIAgentEnabled, false),
		}
		created, cerr := s.feishu.CreateAccount(ctx, account)
		if cerr != nil {
			return nil, normalizeAdapterError(cerr)
		}
		createdID = created.ID
	case "wecom":
		createReq := &CreateAccountRequest{
			AccountName:    accountName,
			OwnerUserID:    ownerID,
			CorpID:         optionalString(req.CorpID),
			CorpSecret:     optionalString(req.CorpSecret),
			AgentID:        intValue(req.AgentID),
			AgentSecret:    optionalString(req.AgentSecret),
			CallbackToken:  optionalString(req.CallbackToken),
			EncodingAESKey: optionalString(req.EncodingAESKey),
			WebhookEnabled: boolOr(req.WebhookEnabled, false),
			AIAgentEnabled: boolOr(req.AIAgentEnabled, false),
			WebhookPath:    optionalString(req.WebhookPath),
		}
		account, cerr := s.wecom.CreateAccount(ctx, createReq)
		if cerr != nil {
			return nil, normalizeAdapterError(cerr)
		}
		createdID = account.ID
	case "wecomcs":
		token, _ := firstProvidedString(req.Token, req.CallbackToken)
		aesKey, _ := firstProvidedString(req.AESKey, req.EncodingAESKey)
		input := WeComCSAccountInput{
			AccountName:    accountName,
			CorpID:         optionalString(req.CorpID),
			OpenKfID:       optionalString(req.OpenKfID),
			Secret:         optionalString(req.Secret),
			CallbackToken:  token,
			EncodingAESKey: aesKey,
			AIAgentEnabled: boolOr(req.AIAgentEnabled, false),
		}
		view, cerr := s.wecomcs.Create(ctx, ownerID, input)
		if cerr != nil {
			return nil, normalizeAdapterError(cerr)
		}
		if view == nil || view.ID == 0 {
			return nil, ErrAdapterAccountInvalid
		}
		createdID = view.ID
	case "telegram":
		botToken := optionalString(req.BotToken)
		if botToken == "" || tgbot.ValidateBotToken(botToken) != nil {
			return nil, ErrAdapterAccountInvalid
		}
		account := &model.AdapterAccount{
			TenantID:       tenantID,
			GroupCode:      group,
			OwnerUserID:    ownerID,
			AccountName:    accountName,
			Status:         1,
			BotToken:       botToken,
			BotUsername:    optionalString(req.BotUsername),
			WebhookURL:     optionalString(req.WebhookURL),
			WebhookSecret:  optionalString(req.WebhookSecret),
			WebhookEnabled: boolOr(req.WebhookEnabled, false),
			AIAgentEnabled: boolOr(req.AIAgentEnabled, false),
		}
		created, cerr := s.telegram.CreateAccount(ctx, account)
		if cerr != nil {
			return nil, normalizeAdapterError(cerr)
		}
		createdID = created.ID
	}
	if group != "wecomcs" {
		if s.linker == nil {
			_ = s.repos[group].Delete(ctx, createdID)
			return nil, ErrPlatformAccountLink
		}
		if _, _, linkErr := s.linkAccount(ctx, tenantID, group, accountName, createdID); linkErr != nil {
			_ = s.repos[group].Delete(ctx, createdID)
			return nil, linkErr
		}
	}
	if status == 0 {
		if err := s.repos[group].UpdateFields(ctx, createdID, map[string]any{"status": 0}); err != nil {
			return nil, normalizeAdapterError(err)
		}
	}
	fresh, err := s.getAccountModel(ctx, tenantID, group, createdID)
	if err != nil {
		return nil, err
	}
	return s.buildView(ctx, tenantID, group, fresh), nil
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func (s *adapterAccountService) linkAccount(ctx context.Context, tenantID uint, groupCode, accountName string, accountID uint) (uint, string, error) {
	result, err := s.linker.LinkOnCreate(ctx, tenantID, groupCode, accountName, accountID)
	if err != nil {
		return 0, "", errors.Join(ErrPlatformAccountLink, err)
	}
	return result.ChannelAccountID, result.IdentifyCode, nil
}

func (s *adapterAccountService) Update(ctx context.Context, tenantID uint, groupCode string, id uint, req AdapterAccountRequest) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GroupCode) != "" && strings.ToLower(strings.TrimSpace(req.GroupCode)) != group {
		return nil, ErrAdapterAccountInvalid
	}
	account, err := s.getAccountModel(ctx, tenantID, group, id)
	if err != nil {
		return nil, err
	}
	if req.Status != nil {
		if _, serr := adapterStatusValue(req.Status); serr != nil {
			return nil, serr
		}
	}
	switch group {
	case "feishu":
		if req.AccountName != nil {
			name := optionalString(req.AccountName)
			if name == "" || utf8.RuneCountInString(name) > 100 {
				return nil, ErrAdapterAccountInvalid
			}
			account.AccountName = name
		}
		if req.AppID != nil {
			appID := optionalString(req.AppID)
			if appID == "" || appID != account.AppID {
				return nil, ErrAdapterAccountInvalid
			}
		}
		if req.AppSecret != nil {
			if secret, changed := credentialChanged(*req.AppSecret, account.AppSecret); changed {
				account.AppSecret = secret
				account.AccessToken = ""
				account.TokenExpires = nil
			}
		}
		if req.VerificationToken != nil {
			if token, changed := credentialChanged(*req.VerificationToken, account.VerificationToken); changed {
				account.VerificationToken = token
			}
		}
		if req.EncryptKey != nil {
			if key, changed := credentialChanged(*req.EncryptKey, account.EncryptKey); changed {
				account.EncryptKey = key
			}
		}
		if req.WebhookEnabled != nil {
			account.WebhookEnabled = *req.WebhookEnabled
		}
		if req.AIAgentEnabled != nil {
			account.AIAgentEnabled = *req.AIAgentEnabled
		}
		if req.Status != nil {
			account.Status = *req.Status
		}
		if strings.TrimSpace(account.AccountName) == "" || strings.TrimSpace(account.AppID) == "" || strings.TrimSpace(account.AppSecret) == "" {
			return nil, ErrAdapterAccountInvalid
		}
		if err := s.feishu.UpdateAccount(ctx, account); err != nil {
			return nil, normalizeAdapterError(err)
		}
	case "wecom":
		accountName := account.AccountName
		if req.AccountName != nil {
			accountName = optionalString(req.AccountName)
			if accountName == "" || utf8.RuneCountInString(accountName) > 100 {
				return nil, ErrAdapterAccountInvalid
			}
		}
		corpID := account.CorpID
		if req.CorpID != nil {
			corpID = optionalString(req.CorpID)
			if corpID == "" {
				return nil, ErrAdapterAccountInvalid
			}
		}
		agentID := account.AgentID
		if req.AgentID != nil {
			agentID = *req.AgentID
		}
		corpSecret := account.CorpSecret
		if req.CorpSecret != nil {
			if value, changed := credentialChanged(*req.CorpSecret, account.CorpSecret); changed {
				corpSecret = value
			}
		}
		agentSecret := account.AgentSecret
		if req.AgentSecret != nil {
			if value, changed := credentialChanged(*req.AgentSecret, account.AgentSecret); changed {
				agentSecret = value
			}
		}
		callbackToken := account.CallbackToken
		if req.CallbackToken != nil {
			if value, changed := credentialChanged(*req.CallbackToken, account.CallbackToken); changed {
				callbackToken = value
			}
		}
		aesKey := account.EncodingAESKey
		if req.EncodingAESKey != nil {
			if value, changed := credentialChanged(*req.EncodingAESKey, account.EncodingAESKey); changed {
				aesKey = value
			}
		}
		webhookPath := account.WebhookPath
		if req.WebhookPath != nil {
			if value := optionalString(req.WebhookPath); value != "" {
				webhookPath = value
			}
		}
		webhookEnabled := account.WebhookEnabled
		if req.WebhookEnabled != nil {
			webhookEnabled = *req.WebhookEnabled
		}
		aiAgentEnabled := account.AIAgentEnabled
		if req.AIAgentEnabled != nil {
			aiAgentEnabled = *req.AIAgentEnabled
		}
		status := account.Status
		if req.Status != nil {
			status = *req.Status
		}
		updateReq := &CreateAccountRequest{
			AccountName:    accountName,
			CorpID:         corpID,
			AgentID:        agentID,
			CorpSecret:     corpSecret,
			AgentSecret:    agentSecret,
			CallbackToken:  callbackToken,
			EncodingAESKey: aesKey,
			WebhookEnabled: webhookEnabled,
			AIAgentEnabled: aiAgentEnabled,
			WebhookPath:    webhookPath,
			Status:         &status,
		}
		if _, err := s.wecom.UpdateAccount(ctx, id, updateReq); err != nil {
			return nil, normalizeAdapterError(err)
		}
	case "wecomcs":
		update := WeComCSAccountUpdate{}
		touched := false
		if req.AccountName != nil {
			name := optionalString(req.AccountName)
			if name == "" || utf8.RuneCountInString(name) > 100 {
				return nil, ErrAdapterAccountInvalid
			}
			update.AccountName = &name
			touched = true
		}
		if req.CorpID != nil {
			corpID := optionalString(req.CorpID)
			if corpID == "" || corpID != account.CorpID {
				return nil, ErrAdapterAccountInvalid
			}
		}
		if req.OpenKfID != nil {
			openKfID := optionalString(req.OpenKfID)
			if openKfID == "" {
				return nil, ErrAdapterAccountInvalid
			}
			update.OpenKfID = &openKfID
			touched = true
		}
		if req.Secret != nil {
			if value, changed := credentialChanged(*req.Secret, account.Secret); changed {
				update.Secret = &value
				touched = true
			}
		}
		if token, provided := firstProvidedString(req.Token, req.CallbackToken); provided {
			if value, changed := credentialChanged(token, account.Token); changed {
				update.CallbackToken = &value
				touched = true
			}
		}
		if aesKey, provided := firstProvidedString(req.AESKey, req.EncodingAESKey); provided {
			if value, changed := credentialChanged(aesKey, account.AESKey); changed {
				update.EncodingAESKey = &value
				touched = true
			}
		}
		if req.Status != nil {
			update.Status = req.Status
			touched = true
		}
		if req.AIAgentEnabled != nil {
			update.AIAgentEnabled = req.AIAgentEnabled
			touched = true
		}
		if !touched {
			return nil, ErrAdapterAccountInvalid
		}
		if _, err := s.wecomcs.Update(ctx, id, update); err != nil {
			return nil, normalizeAdapterError(err)
		}
	case "telegram":
		if req.AccountName != nil {
			name := optionalString(req.AccountName)
			if name == "" || utf8.RuneCountInString(name) > 100 {
				return nil, ErrAdapterAccountInvalid
			}
			account.AccountName = name
		}
		if req.BotToken != nil {
			if token, changed := credentialChanged(*req.BotToken, account.BotToken); changed {
				if tgbot.ValidateBotToken(token) != nil {
					return nil, ErrAdapterAccountInvalid
				}
				account.BotToken = token
			}
		}
		if req.BotUsername != nil {
			if username := optionalString(req.BotUsername); username != "" {
				account.BotUsername = username
			}
		}
		if req.WebhookURL != nil {
			if webhookURL := optionalString(req.WebhookURL); webhookURL != "" {
				account.WebhookURL = webhookURL
			}
		}
		if req.WebhookSecret != nil {
			if secret, changed := credentialChanged(*req.WebhookSecret, account.WebhookSecret); changed {
				account.WebhookSecret = secret
			}
		}
		if req.WebhookEnabled != nil {
			account.WebhookEnabled = *req.WebhookEnabled
		}
		if req.AIAgentEnabled != nil {
			account.AIAgentEnabled = *req.AIAgentEnabled
		}
		if req.Status != nil {
			account.Status = *req.Status
		}
		if strings.TrimSpace(account.AccountName) == "" || strings.TrimSpace(account.BotToken) == "" {
			return nil, ErrAdapterAccountInvalid
		}
		if err := s.telegram.UpdateAccount(ctx, account); err != nil {
			return nil, normalizeAdapterError(err)
		}
	}
	return s.Get(ctx, tenantID, group, id)
}

func (s *adapterAccountService) Delete(ctx context.Context, tenantID uint, groupCode string, id uint) error {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return err
	}
	if _, err := s.getAccountModel(ctx, tenantID, group, id); err != nil {
		return err
	}
	if err := s.repos[group].Delete(ctx, id); err != nil {
		return normalizeAdapterError(err)
	}
	if s.linker != nil {
		if err := s.linker.UnlinkOnDelete(ctx, tenantID, group, id); err != nil {
			logger.Warnf("[adapter-account] 清理 %s 平台账号 %d 的渠道账号关联失败（不阻断删除）: %v", group, id, err)
		}
	}
	if group != "wecomcs" && s.notify != nil {
		if err := s.notify.ClearSenderReferences(ctx, group, id); err != nil {
			logger.Warnf("[adapter-account] 清理 %s 平台账号 %d 的通知引用失败（不阻断删除）: %v", group, id, err)
		}
	}
	return nil
}

func (s *adapterAccountService) SetStatus(ctx context.Context, tenantID uint, groupCode string, id uint, status int) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	if status != 0 && status != 1 {
		return nil, ErrAdapterAccountInvalid
	}
	if _, err := s.getAccountModel(ctx, tenantID, group, id); err != nil {
		return nil, err
	}
	if err := s.repos[group].UpdateFields(ctx, id, map[string]any{"status": status}); err != nil {
		return nil, normalizeAdapterError(err)
	}
	return s.Get(ctx, tenantID, group, id)
}

func normalizeAdapterActionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrWeComConfiguration) {
		return ErrAdapterAccountInvalid
	}
	if errors.Is(err, ErrWeComAccountNotFound) {
		return ErrAdapterAccountNotFound
	}
	return err
}

func (s *adapterAccountService) TestSend(ctx context.Context, tenantID uint, groupCode string, id uint, input AdapterTestSendInput) error {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return err
	}
	account, err := s.getAccountModel(ctx, tenantID, group, id)
	if err != nil {
		return err
	}
	switch group {
	case "feishu":
		openID := strings.TrimSpace(input.OpenID)
		if openID == "" || strings.TrimSpace(input.Content) == "" {
			return ErrAdapterAccountInvalid
		}
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := s.feishuIntegration.SendMessage(sendCtx, account.ID, openID, input.Content, "open_id", ""); err != nil {
			return normalizeAdapterActionError(err)
		}
		return nil
	case "wecom":
		req := &WeComSendMessageRequest{
			ToUser:  strings.TrimSpace(input.ToUser),
			ToParty: strings.TrimSpace(input.ToParty),
			ToType:  strings.TrimSpace(input.ToType),
			MsgType: strings.TrimSpace(input.MsgType),
			Content: input.Content,
			MediaID: input.MediaID,
			Title:   input.Title,
			Desc:    input.Desc,
			URL:     input.URL,
			PicURL:  input.PicURL,
		}
		if req.MsgType == "" {
			req.MsgType = "text"
		}
		if req.ToUser == "" && req.ToParty == "" {
			return ErrAdapterAccountInvalid
		}
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		var sendErr error
		if strings.EqualFold(req.ToType, "external") {
			_, sendErr = s.wecom.SendMessage(sendCtx, account, req)
		} else {
			_, sendErr = s.wecom.SendAppMessage(sendCtx, account, req)
		}
		if sendErr != nil {
			return normalizeAdapterActionError(sendErr)
		}
		return nil
	case "telegram":
		if input.ChatID == 0 || strings.TrimSpace(input.Text) == "" {
			return ErrAdapterAccountInvalid
		}
		if err := tgbot.SendMessage(account.BotToken, input.ChatID, input.Text); err != nil {
			return ErrAdapterAccountActionFailed
		}
		return nil
	default:
		return ErrAdapterAccountUnsupportedAction
	}
}

func (s *adapterAccountService) RefreshToken(ctx context.Context, tenantID uint, groupCode string, id uint) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	account, err := s.getAccountModel(ctx, tenantID, group, id)
	if err != nil {
		return nil, err
	}
	refreshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	switch group {
	case "feishu":
		if err := s.feishuIntegration.RefreshAccessToken(refreshCtx, account); err != nil {
			return nil, normalizeAdapterActionError(err)
		}
	case "wecom":
		if err := s.wecom.RefreshAccessToken(refreshCtx, account); err != nil {
			return nil, normalizeAdapterActionError(err)
		}
	default:
		return nil, ErrAdapterAccountUnsupportedAction
	}
	return s.Get(ctx, tenantID, group, id)
}

func (s *adapterAccountService) RegisterWebhook(ctx context.Context, tenantID uint, groupCode string, id uint, webhookURL, fallbackURL string) (*AdapterAccountView, error) {
	ctx, err := adapterTenantContext(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	group, err := normalizeAdapterGroup(groupCode)
	if err != nil {
		return nil, err
	}
	if group != "telegram" {
		return nil, ErrAdapterAccountUnsupportedAction
	}
	account, err := s.getAccountModel(ctx, tenantID, group, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(account.BotToken) == "" {
		return nil, ErrAdapterAccountInvalid
	}
	target := strings.TrimSpace(webhookURL)
	if target == "" {
		target = strings.TrimSpace(account.WebhookURL)
	}
	if target == "" {
		target = strings.TrimSpace(fallbackURL)
	}
	if target == "" {
		return nil, ErrAdapterAccountInvalid
	}
	if s.linker != nil {
		if _, identifyCode := s.linker.IdentityFor(ctx, tenantID, group, account.ID); identifyCode != "" {
			target = WithIdentifyCode(target, identifyCode)
		}
	}
	account.WebhookURL = target
	if ValidateTelegramWebhookURL(target) != nil {
		now := time.Now()
		account.LastErrorAt = &now
		account.LastErrorMsg = "webhook URL 校验失败"
		_ = s.telegram.UpdateAccount(ctx, account)
		return nil, ErrAdapterAccountInvalid
	}
	if strings.TrimSpace(account.WebhookSecret) == "" {
		account.WebhookSecret = GenTGWebhookSecret()
	}
	if err := tgSetWebhookFn(account.BotToken, account.WebhookURL, account.WebhookSecret); err != nil {
		now := time.Now()
		account.LastErrorAt = &now
		account.LastErrorMsg = "webhook 注册失败"
		_ = s.telegram.UpdateAccount(ctx, account)
		return nil, ErrAdapterAccountActionFailed
	}
	now := time.Now()
	account.LastSyncAt = &now
	account.LastErrorAt = nil
	account.LastErrorMsg = ""
	account.WebhookEnabled = true
	if strings.TrimSpace(account.BotUsername) == "" {
		if username, uerr := tgGetBotUsernameFn(account.BotToken); uerr == nil && strings.TrimSpace(username) != "" {
			account.BotUsername = strings.TrimSpace(username)
		}
	}
	if err := s.telegram.UpdateAccount(ctx, account); err != nil {
		return nil, normalizeAdapterError(err)
	}
	StopTelegramPolling(account.ID)
	return s.Get(ctx, tenantID, group, id)
}
