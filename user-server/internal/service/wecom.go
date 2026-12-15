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
	"hivemtk-user/internal/pkg/utils/logger"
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
	accountRepo  *repository.WeComAccountRepository
	customerRepo *repository.WeComCustomerRepository
	groupRepo    *repository.WeComGroupRepository
	messageRepo  *repository.WeComMessageRepository
	tagRepo      *repository.WeComTagRepository
}

// NewWeComService 创建企业微信服务实例(无参,各仓储自取全局库)
func NewWeComService() *WeComService {
	return &WeComService{
		accountRepo:  repository.NewWeComAccountRepository(),
		customerRepo: repository.NewWeComCustomerRepository(),
		groupRepo:    repository.NewWeComGroupRepository(),
		messageRepo:  repository.NewWeComMessageRepository(),
		tagRepo:      repository.NewWeComTagRepositoryDefault(),
	}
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

func (s *WeComService) GetAccessToken(ctx context.Context, account *model.WeComAccount) (string, error) {
	return s.applicationToken(ctx, account, false)
}

func (s *WeComService) RefreshAccessToken(ctx context.Context, account *model.WeComAccount) error {
	_, err := s.applicationToken(ctx, account, true)
	return err
}

func (s *WeComService) applicationToken(ctx context.Context, account *model.WeComAccount, forceRefresh bool) (string, error) {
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
	if !forceRefresh && account.AccessToken != "" && time.Now().Before(account.TokenExpires) {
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

func validateWeComConfiguration(account *model.WeComAccount) error {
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

func (s *WeComService) CreateAccount(ctx context.Context, req *CreateAccountRequest) (*model.WeComAccount, error) {
	account := &model.WeComAccount{
		TenantID:       tenant.WriteTenantID(ctx),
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
func (s *WeComService) GetAccountList(ctx context.Context) ([]*model.WeComAccount, error) {
	return s.accountRepo.GetByMerchant(ctx)
}

// GetAccountByID 获取账号详情
func (s *WeComService) GetAccountByID(ctx context.Context, id uint) (*model.WeComAccount, error) {
	return s.accountRepo.GetByID(ctx, id)
}

// UpdateAccount 更新账号
func (s *WeComService) UpdateAccount(ctx context.Context, id uint, req *CreateAccountRequest) (*model.WeComAccount, error) {
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if account.TenantID == 0 || account.TenantID != tenant.WriteTenantID(ctx) {
		return nil, ErrWeComAccountNotFound
	}
	previous := *account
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
		account.AccessToken, account.TokenExpires = "", time.Time{}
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

// SyncCustomers 同步客户
func (s *WeComService) SyncCustomers(ctx context.Context, account *model.WeComAccount) (int, error) {
	token, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return 0, err
	}

	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/externalcontact/list?access_token=%s", token)
	resp, err := httpclient.Client.Get(url)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	var result struct {
		ErrCode        int      `json:"errcode"`
		ErrMsg         string   `json:"errmsg"`
		ExternalUserID []string `json:"external_userid_list"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}

	if result.ErrCode != 0 {
		return 0, wecomAPIError("external_userid_list", result.ErrCode, result.ErrMsg)
	}

	count := 0
	for _, userID := range result.ExternalUserID {
		customer, err := s.getCustomerDetail(ctx, token, userID)
		if err != nil {
			continue
		}
		customer.AccountID = account.ID

		existing, _ := s.customerRepo.GetByExternalUserID(ctx, userID)
		if existing != nil {
			customer.ID = existing.ID
			if e := s.customerRepo.Update(ctx, customer); e != nil {
				logger.Errorf("[WeCom] 客户更新失败 externalUserID=%s: %v", userID, e)
				continue
			}
		} else {
			if e := s.customerRepo.Create(ctx, customer); e != nil {
				logger.Errorf("[WeCom] 客户创建失败 externalUserID=%s: %v", userID, e)
				continue
			}
		}
		count++
	}

	if e := s.accountRepo.UpdateSyncTime(ctx, account.ID); e != nil {
		logger.Warnf("[WeCom] 更新同步时间失败 accountID=%d: %v", account.ID, e)
	}
	return count, nil
}

func (s *WeComService) getCustomerDetail(ctx context.Context, token, userID string) (*model.WeComCustomer, error) {
	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/externalcontact/get?access_token=%s&external_userid=%s", token, userID)
	resp, err := httpclient.Client.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result struct {
		ErrCode         int    `json:"errcode"`
		ErrMsg          string `json:"errmsg"`
		ExternalContact struct {
			ExternalUserID string `json:"external_userid"`
			Name           string `json:"name"`
			Avatar         string `json:"avatar"`
			Gender         int    `json:"gender"`
			UnionID        string `json:"union"`
			Type           int    `json:"type"`
		} `json:"external_contact"`
		FollowUser []struct {
			UserID   string `json:"userid"`
			Nickname string `json:"nickname"`
			AddTime  int64  `json:"add_time"`
		} `json:"follow_user"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	customer := &model.WeComCustomer{
		ExternalUserID: result.ExternalContact.ExternalUserID,
		Name:           result.ExternalContact.Name,
		Avatar:         result.ExternalContact.Avatar,
		Gender:         result.ExternalContact.Gender,
		UnionID:        result.ExternalContact.UnionID,
		Type:           result.ExternalContact.Type,
	}

	if len(result.FollowUser) > 0 {
		customer.EmployeeID = result.FollowUser[0].UserID
		customer.EmployeeName = result.FollowUser[0].Nickname
		customer.AddTime = time.Unix(result.FollowUser[0].AddTime, 0)
	}

	return customer, nil
}

// GetCustomerList 获取客户列表
func (s *WeComService) GetCustomerList(ctx context.Context, page, pageSize int) ([]*model.WeComCustomer, int64, error) {
	return s.customerRepo.GetByMerchant(ctx, page, pageSize)
}

// SyncGroups 同步客户群
func (s *WeComService) SyncGroups(ctx context.Context, account *model.WeComAccount) (int, error) {
	token, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return 0, err
	}

	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/externalcontact/groupchat/list?access_token=%s", token)

	reqBody := map[string]any{
		"status_filter": 0,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	resp, err := httpclient.Client.Post(url, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	var result struct {
		ErrCode       int    `json:"errcode"`
		ErrMsg        string `json:"errmsg"`
		GroupChatList []struct {
			ChatID string `json:"chat_id"`
			Status int    `json:"status"`
		} `json:"group_chat_list"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}

	if result.ErrCode != 0 {
		return 0, wecomAPIError("group_list", result.ErrCode, result.ErrMsg)
	}

	count := 0
	for _, g := range result.GroupChatList {
		group, err := s.getGroupDetail(ctx, token, g.ChatID)
		if err != nil {
			continue
		}
		group.AccountID = account.ID

		existing, _ := s.groupRepo.GetByChatID(ctx, g.ChatID)
		if existing != nil {
			group.ID = existing.ID
			if e := s.groupRepo.Update(ctx, group); e != nil {
				logger.Errorf("[WeCom] 群更新失败 chatID=%s: %v", g.ChatID, e)
				continue
			}
		} else {
			if e := s.groupRepo.Create(ctx, group); e != nil {
				logger.Errorf("[WeCom] 群创建失败 chatID=%s: %v", g.ChatID, e)
				continue
			}
		}
		count++
	}

	return count, nil
}

func (s *WeComService) getGroupDetail(ctx context.Context, token, chatID string) (*model.WeComGroup, error) {
	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/externalcontact/groupchat/get?access_token=%s", token)

	reqBody := map[string]any{
		"chat_id": chatID,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	resp, err := httpclient.Client.Post(url, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result struct {
		ErrCode   int    `json:"errcode"`
		ErrMsg    string `json:"errmsg"`
		GroupChat struct {
			ChatID      string `json:"chat_id"`
			Name        string `json:"name"`
			Owner       string `json:"owner"`
			MemberCount int    `json:"member_count"`
			CreateTime  int64  `json:"create_time"`
		} `json:"group_chat"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	group := &model.WeComGroup{
		ChatID:      result.GroupChat.ChatID,
		Name:        result.GroupChat.Name,
		OwnerID:     result.GroupChat.Owner,
		MemberCount: result.GroupChat.MemberCount,
		CreateTime:  time.Unix(result.GroupChat.CreateTime, 0),
		Status:      1,
	}

	return group, nil
}

// GetGroupList 获取群列表
func (s *WeComService) GetGroupList(ctx context.Context, page, pageSize int) ([]*model.WeComGroup, int64, error) {
	return s.groupRepo.GetByMerchant(ctx, page, pageSize)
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

func (s *WeComService) SendAppMessage(ctx context.Context, account *model.WeComAccount, req *WeComSendMessageRequest) (string, error) {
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

func (s *WeComService) SendAppChatMessage(ctx context.Context, account *model.WeComAccount, chatID, content string) (string, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" || strings.TrimSpace(content) == "" {
		return "", errors.New("chatid 与消息正文不能为空")
	}
	msgData := map[string]any{"chatid": chatID}
	return s.sendWeComMessagePayload(ctx, account, &WeComSendMessageRequest{MsgType: "text", Content: content}, "appchat/send", msgData, false)
}

func (s *WeComService) sendWeComMessage(ctx context.Context, account *model.WeComAccount, req *WeComSendMessageRequest, endpoint string, msgData map[string]any) (string, error) {
	return s.sendWeComMessagePayload(ctx, account, req, endpoint, msgData, true)
}

func (s *WeComService) sendWeComMessagePayload(ctx context.Context, account *model.WeComAccount, req *WeComSendMessageRequest, endpoint string, msgData map[string]any, includeAgent bool) (string, error) {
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

	now := time.Now()
	message := &model.WeComMessage{
		TenantID:  account.TenantID,
		AccountID: account.ID,
		MsgID:     result.MsgID,
		MsgType:   req.MsgType,
		ToUser:    req.ToUser,
		Content:   req.Content,
		Status:    1,
		SendTime:  &now,
	}
	settlementCtx, cancel := weComSettlementContext(ctx)
	defer cancel()
	if e := s.messageRepo.Create(settlementCtx, message); e != nil {
		logger.Warnf("[WeCom] 消息记录落库失败 msgID=%s: %v", result.MsgID, e)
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

func (s *WeComService) SendMessage(ctx context.Context, account *model.WeComAccount, req *WeComSendMessageRequest) (string, error) {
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

// GetMessageList 获取消息列表
func (s *WeComService) GetMessageList(ctx context.Context, page, pageSize int) ([]*model.WeComMessage, int64, error) {
	return s.messageRepo.GetByMerchant(ctx, page, pageSize)
}

// GetTagList 获取标签列表
func (s *WeComService) GetTagList(ctx context.Context) ([]*model.WeComTag, error) {
	return s.tagRepo.GetByMerchant(ctx)
}

// SyncTags 同步标签
func (s *WeComService) SyncTags(ctx context.Context, account *model.WeComAccount) (int, error) {
	token, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return 0, err
	}

	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/tag/list?access_token=%s", token)
	resp, err := httpclient.Client.Get(url)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		TagList []struct {
			TagID     int    `json:"tagid"`
			TagName   string `json:"tagname"`
			UserCount int    `json:"user_count"`
		} `json:"taglist"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}

	if result.ErrCode != 0 {
		return 0, wecomAPIError("tag_list", result.ErrCode, result.ErrMsg)
	}

	count := 0
	for _, t := range result.TagList {
		tag := &model.WeComTag{
			AccountID:     account.ID,
			TagID:         fmt.Sprintf("%d", t.TagID),
			TagName:       t.TagName,
			CustomerCount: t.UserCount,
		}
		if e := s.tagRepo.Create(ctx, tag); e != nil {
			logger.Errorf("[WeCom] 标签创建失败 tagID=%s: %v", tag.TagID, e)
			continue
		}
		count++
	}

	return count, nil
}
