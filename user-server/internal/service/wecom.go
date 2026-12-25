package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var wecomTokenLocks sync.Map
var ErrWeComConfiguration = errors.New("企业微信应用配置无效")
var errWeComReceiptUnknown = errors.New("企业微信应用消息未取得明确回执")

func wecomTokenLock(accountID uint) *sync.Mutex {
	v, _ := wecomTokenLocks.LoadOrStore(accountID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

type WeComService struct {
	accountRepo *repository.AdapterAccountRepository
}

// NewWeComService 创建企业微信服务实例(无参,各仓储自取全局库)
func NewWeComService() *WeComService {
	return NewWeComServiceWithRepo(nil)
}

func NewWeComServiceWithRepo(accountRepo *repository.AdapterAccountRepository) *WeComService {
	if accountRepo == nil {
		accountRepo = repository.NewAdapterAccountRepository("wecom")
	}
	return &WeComService{accountRepo: accountRepo}
}

// WeComTokenResponse 获取访问令牌响应
type WeComTokenResponse struct {
	ErrCode     *int   `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

// wecomAPIError 企微各接口的失败构造点：errcode 必须同时留在错误串与结构里（N-11③）。
// 官方把 45009（接口调用超过限制，"频率拦截时长一般与调用的限制时长相同…1分钟后自动解除"）
// 这类可恢复码和参数错误类混在同一个 errmsg 文案族里，只留 errmsg 就无从分档。
func wecomAPIError(op string, errcode int, errmsg string) error {
	return &ChannelError{
		Channel: string(ChannelWeCom),
		Code:    strconv.Itoa(errcode),
		Raw:     fmt.Sprintf("wecom %s errcode=%d errmsg=%s", op, errcode, errmsg),
	}
}

func (s *WeComService) GetAccessToken(ctx context.Context, account *model.AdapterAccount) (string, error) {
	return s.applicationToken(ctx, account, false)
}

func (s *WeComService) RefreshAccessToken(ctx context.Context, account *model.AdapterAccount) error {
	_, err := s.applicationToken(ctx, account, true)
	return err
}

func (s *WeComService) applicationToken(ctx context.Context, account *model.AdapterAccount, forceRefresh bool) (string, error) {
	if account == nil {
		return "", errors.New("账户不能为空")
	}

	if account.ID == 0 || account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) {
		return "", ErrWeComAccountNotFound
	}

	lock := wecomTokenLock(account.ID)
	lock.Lock()
	defer lock.Unlock()

	current, err := s.accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		return "", err
	}
	if current.Status != 1 || current.LoginState == WeComLoginBanned || current.CorpID != account.CorpID || current.AgentID != account.AgentID || current.AgentSecret != account.AgentSecret || current.CorpSecret != account.CorpSecret {
		return "", ErrWeComConfiguration
	}
	account = current
	if !forceRefresh && account.AccessToken != "" && account.TokenExpires != nil && time.Now().Before(*account.TokenExpires) {
		return account.AccessToken, nil
	}

	secret := account.AgentSecret
	if secret == "" {
		secret = account.CorpSecret
	}
	if strings.TrimSpace(secret) == "" || strings.TrimSpace(account.CorpID) == "" {
		return "", ErrWeComConfiguration
	}
	query := url.Values{"corpid": {account.CorpID}, "corpsecret": {secret}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://qyapi.weixin.qq.com/cgi-bin/gettoken?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := httpclient.Client.Do(request)
	if err != nil {
		return "", errors.New("企业微信令牌请求失败")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("企业微信令牌请求返回 HTTP %d", resp.StatusCode)
	}
	var tokenResp WeComTokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResp); err != nil || tokenResp.ErrCode == nil {
		return "", errors.New("企业微信令牌响应无效")
	}
	if *tokenResp.ErrCode != 0 {
		return "", wecomAPIError("token", *tokenResp.ErrCode, tokenResp.ErrMsg)
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" || tokenResp.ExpiresIn <= 0 {
		return "", errors.New("企业微信未返回有效令牌")
	}

	expiresTime := time.Now().Add(time.Duration(tokenResp.ExpiresIn-600) * time.Second)
	if e := s.accountRepo.StoreApplicationToken(ctx, account, tokenResp.AccessToken, expiresTime); e != nil {
		return "", fmt.Errorf("企业微信应用令牌保存失败: %w", e)
	}

	return tokenResp.AccessToken, nil
}

// CreateAccountRequest 创建账号请求
type CreateAccountRequest struct {
	AccountName    string `json:"account_name"`
	OwnerUserID    uint   `json:"-"`
	CorpID         string `json:"corp_id" binding:"required"`
	CorpSecret     string `json:"corp_secret"`
	AgentID        int    `json:"agent_id"`
	AgentSecret    string `json:"agent_secret"`
	CallbackToken  string `json:"callback_token"`
	EncodingAESKey string `json:"encoding_aes_key"`
	WebhookEnabled bool   `json:"webhook_enabled"`
	AIAgentEnabled bool   `json:"ai_agent_enabled"`
	WebhookPath    string `json:"webhook_path"`
	Status         *int   `json:"status,omitempty"`
}

func validateWeComConfiguration(account *model.AdapterAccount) error {
	if len([]rune(account.AccountName)) > 100 {
		return ErrWeComConfiguration
	}
	for _, credential := range []string{account.CorpSecret, account.AgentSecret, account.CallbackToken, account.EncodingAESKey} {
		if strings.HasPrefix(credential, WeComSecretMask) {
			return ErrWeComConfiguration
		}
	}
	if account.TenantID == 0 || account.CorpID == "" || len(account.CorpID) > 100 || account.AgentID <= 0 || account.AgentID > 2147483647 || account.Status != 0 && account.Status != 1 || account.AgentSecret == "" && account.CorpSecret == "" || len(account.AgentSecret) > 200 || len(account.CorpSecret) > 200 || len(account.CallbackToken) > 100 {
		return ErrWeComConfiguration
	}
	if account.WebhookEnabled && (account.CallbackToken == "" || account.EncodingAESKey == "") || account.AIAgentEnabled && !account.WebhookEnabled {
		return ErrWeComConfiguration
	}
	if account.EncodingAESKey != "" {
		key, err := base64.RawStdEncoding.DecodeString(account.EncodingAESKey)
		if err != nil || len(account.EncodingAESKey) != 43 || len(key) != 32 {
			return ErrWeComConfiguration
		}
	}
	return nil
}

func (s *WeComService) CreateAccount(ctx context.Context, req *CreateAccountRequest) (*model.AdapterAccount, error) {
	account := &model.AdapterAccount{
		TenantID:       tenant.WriteTenantID(ctx),
		OwnerUserID:    req.OwnerUserID,
		AccountName:    strings.TrimSpace(req.AccountName),
		CorpID:         strings.TrimSpace(req.CorpID),
		CorpSecret:     strings.TrimSpace(req.CorpSecret),
		AgentID:        req.AgentID,
		AgentSecret:    strings.TrimSpace(req.AgentSecret),
		CallbackToken:  strings.TrimSpace(req.CallbackToken),
		EncodingAESKey: strings.TrimSpace(req.EncodingAESKey),
		WebhookEnabled: req.WebhookEnabled,
		AIAgentEnabled: req.AIAgentEnabled,
		WebhookPath:    req.WebhookPath,
		Status:         1,
	}

	if err := validateWeComConfiguration(account); err != nil || req.Status != nil && *req.Status != 1 {
		return nil, ErrWeComConfiguration
	}
	if err := s.accountRepo.Create(ctx, account); err != nil {
		return nil, err
	}

	return account, nil
}

// GetAccountList 获取账号列表
func (s *WeComService) GetAccountList(ctx context.Context) ([]*model.AdapterAccount, error) {
	return s.accountRepo.GetByMerchant(ctx)
}

// GetAccountByID 获取账号详情
func (s *WeComService) GetAccountByID(ctx context.Context, id uint) (*model.AdapterAccount, error) {
	return s.accountRepo.GetByID(ctx, id)
}

// UpdateAccount 更新账号
func (s *WeComService) UpdateAccount(ctx context.Context, id uint, req *CreateAccountRequest) (*model.AdapterAccount, error) {
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) {
		return nil, ErrWeComAccountNotFound
	}
	previous := *account
	if req.AccountName != "" {
		account.AccountName = strings.TrimSpace(req.AccountName)
	}
	account.CorpID = strings.TrimSpace(req.CorpID)
	account.AgentID = req.AgentID
	if previous.CorpID != account.CorpID || previous.AgentID != account.AgentID {
		_, lookupErr := repository.NewPlatformChannelAccountRepository().ChannelAccountIDFor(tenant.WithTenantID(ctx, account.TenantID), model.ChannelWeCom, account.ID)
		if lookupErr == nil {
			return nil, ErrWeComConfiguration
		}
		if !errors.Is(lookupErr, repository.ErrPlatformAccountUnmapped) {
			return nil, lookupErr
		}
	}
	if req.Status != nil {
		account.Status = *req.Status
	}
	for field, value := range map[*string]string{
		&account.CorpSecret: req.CorpSecret, &account.AgentSecret: req.AgentSecret,
		&account.CallbackToken: req.CallbackToken, &account.EncodingAESKey: req.EncodingAESKey,
	} {
		if credential := strings.TrimSpace(value); credential != "" && !strings.HasPrefix(credential, WeComSecretMask) {
			*field = credential
		}
	}
	account.WebhookEnabled = req.WebhookEnabled
	account.AIAgentEnabled = req.AIAgentEnabled
	if req.WebhookPath != "" {
		account.WebhookPath = req.WebhookPath
	}

	if err := validateWeComConfiguration(account); err != nil {
		return nil, err
	}
	resetToken := previous.CorpID != account.CorpID || previous.AgentID != account.AgentID || previous.AgentSecret != account.AgentSecret || previous.CorpSecret != account.CorpSecret
	if resetToken {
		account.AccessToken, account.TokenExpires = "", nil
	}
	if err := s.accountRepo.UpdateApplication(ctx, account, resetToken); err != nil {
		return nil, err
	}

	return account, nil
}

// DeleteAccount 删除账号
func (s *WeComService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accountRepo.Delete(ctx, id)
}

// WeComSendMessageRequest 发送消息请求
type WeComSendMessageRequest struct {
	ToUser  string `json:"to_user"`
	ToParty string `json:"to_party"`
	ToType  string `json:"to_type"`
	MsgType string `json:"msg_type" binding:"required"`
	Content string `json:"content"`
	MediaID string `json:"media_id"`
	Title   string `json:"title"`
	Desc    string `json:"desc"`
	URL     string `json:"url"`
	PicURL  string `json:"pic_url"`
}

func (s *WeComService) SendAppMessage(ctx context.Context, account *model.AdapterAccount, req *WeComSendMessageRequest) (string, error) {
	if req == nil || strings.TrimSpace(req.ToUser) == "" && strings.TrimSpace(req.ToParty) == "" {
		return "", errors.New("touser 与 toparty 至少填一个")
	}
	msgData := map[string]any{}
	if v := strings.TrimSpace(req.ToUser); v != "" {
		msgData["touser"] = v
	}
	if v := strings.TrimSpace(req.ToParty); v != "" {
		msgData["toparty"] = v
	}
	return s.sendWeComMessage(ctx, account, req, "message/send", msgData)
}

func (s *WeComService) SendAppChatMessage(ctx context.Context, account *model.AdapterAccount, chatID, content string) (string, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" || strings.TrimSpace(content) == "" {
		return "", errors.New("chatid 与消息正文不能为空")
	}
	msgData := map[string]any{"chatid": chatID}
	return s.sendWeComMessagePayload(ctx, account, &WeComSendMessageRequest{MsgType: "text", Content: content}, "appchat/send", msgData, false)
}

func (s *WeComService) sendWeComMessage(ctx context.Context, account *model.AdapterAccount, req *WeComSendMessageRequest, endpoint string, msgData map[string]any) (string, error) {
	return s.sendWeComMessagePayload(ctx, account, req, endpoint, msgData, true)
}

func (s *WeComService) sendWeComMessagePayload(ctx context.Context, account *model.AdapterAccount, req *WeComSendMessageRequest, endpoint string, msgData map[string]any, includeAgent bool) (string, error) {
	if account == nil || account.AgentID <= 0 || account.Status != 1 || account.LoginState == WeComLoginBanned || account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) || weComOutboundDisabled() || account.AgentSecret == "" && account.CorpSecret == "" {
		return "", ErrWeComConfiguration
	}
	msgData["msgtype"] = req.MsgType
	if includeAgent {
		msgData["agentid"] = account.AgentID
	}
	if err := fillWeComMsgBody(msgData, req); err != nil {
		return "", err
	}

	token, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return "", err
	}
	bodyBytes, err := json.Marshal(msgData)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://qyapi.weixin.qq.com/cgi-bin/"+endpoint+"?access_token="+url.QueryEscape(token), bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	resp, err := httpclient.Client.Do(request)
	if err != nil {
		return "", errWeComReceiptUnknown
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w (HTTP %d)", errWeComReceiptUnknown, resp.StatusCode)
	}

	var result struct {
		ErrCode        *int   `json:"errcode"`
		ErrMsg         string `json:"errmsg"`
		MsgID          string `json:"msgid"`
		InvalidUser    string `json:"invaliduser"`
		InvalidParty   string `json:"invalidparty"`
		UnlicensedUser string `json:"unlicenseduser"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || json.Unmarshal(body, &result) != nil || result.ErrCode == nil {
		return "", errWeComReceiptUnknown
	}
	if *result.ErrCode != 0 {
		return "", wecomAPIError(endpoint, *result.ErrCode, result.ErrMsg)
	}
	if result.InvalidUser != "" || result.InvalidParty != "" || result.UnlicensedUser != "" {
		return "", &ChannelError{Channel: string(ChannelWeCom), Category: CategoryBadRequest, Raw: "企业微信应用收件人无效或未授权"}
	}
	if strings.TrimSpace(result.MsgID) == "" {
		return "", errWeComReceiptUnknown
	}

	return result.MsgID, nil
}

// fillWeComMsgBody 按 msgtype 填充消息体（两种发送路径共用）。
func fillWeComMsgBody(msgData map[string]any, req *WeComSendMessageRequest) error {
	switch req.MsgType {
	case "text":
		msgData["text"] = map[string]string{"content": req.Content}
	case "markdown":
		msgData["markdown"] = map[string]string{"content": req.Content}
	case "textcard":
		card := map[string]any{
			"title":       req.Title,
			"description": req.Content,
			"url":         req.URL,
			"btntxt":      "查看详情",
		}
		if req.PicURL != "" {
			card["picurl"] = req.PicURL
		}
		msgData["textcard"] = card
	case "image":
		msgData["image"] = map[string]string{"media_id": req.MediaID}
	case "link":
		msgData["link"] = map[string]string{
			"title":  req.Title,
			"desc":   req.Desc,
			"url":    req.URL,
			"picurl": req.PicURL,
		}
	default:
		return fmt.Errorf("不支持的 msg_type: %s", req.MsgType)
	}
	return nil
}

func (s *WeComService) SendMessage(ctx context.Context, account *model.AdapterAccount, req *WeComSendMessageRequest) (string, error) {
	if req == nil || strings.TrimSpace(req.ToUser) == "" {
		return "", ErrWeComConfiguration
	}

	externalUserIDs := []string{}
	if v := strings.TrimSpace(req.ToUser); v != "" {
		for _, id := range strings.Split(v, "|") {
			if t := strings.TrimSpace(id); t != "" {
				externalUserIDs = append(externalUserIDs, t)
			}
		}
	}

	if len(externalUserIDs) == 0 {
		return "", ErrWeComConfiguration
	}
	return s.sendWeComMessage(ctx, account, req, "externalcontact/message/send", map[string]any{"external_userid": externalUserIDs})
}
