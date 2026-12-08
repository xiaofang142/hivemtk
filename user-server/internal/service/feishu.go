package service

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/telegram"
	"hivemtk-user/internal/channelbot/whatsapp"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tgbot"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type FeishuService struct {
	accountRepo *repository.FeishuAccountRepository
}

func NewFeishuService(accountRepo *repository.FeishuAccountRepository) *FeishuService {
	return &FeishuService{accountRepo: accountRepo}
}

func (s *FeishuService) CreateAccount(ctx context.Context, input *model.FeishuAccount) (*model.FeishuAccount, error) {
	if input.AccountName == "" || input.AppID == "" || input.AppSecret == "" {
		return nil, errors.New("account_name, app_id, app_secret are required")
	}
	if input.Status == 0 {
		input.Status = 1
	}
	if err := s.accountRepo.Create(ctx, input); err != nil {
		return nil, err
	}
	return input, nil
}

func (s *FeishuService) UpdateAccount(ctx context.Context, acc *model.FeishuAccount) error {
	return s.accountRepo.Update(ctx, acc)
}

func (s *FeishuService) GetAccount(ctx context.Context, id uint) (*model.FeishuAccount, error) {
	return s.accountRepo.GetByID(ctx, id)
}

func (s *FeishuService) ListAccounts(ctx context.Context) ([]*model.FeishuAccount, error) {
	return s.accountRepo.GetAll(ctx)
}

func (s *FeishuService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accountRepo.Delete(ctx, id)
}

func (s *FeishuService) GetSecretsByAccountID(ctx context.Context, accountID string) (appID, token, encryptKey string, err error) {
	if s.accountRepo == nil {
		return "", "", "", errors.New("db nil")
	}

	acc, err := s.accountByID(ctx, accountID)
	if err != nil {
		return "", "", "", err
	}
	return acc.AppID, acc.VerificationToken, acc.EncryptKey, nil
}

// accountByID 严格按账号 ID 取飞书账号。
//
// 不回落「取第一个启用账号」：那是跨账号串号 —— A 的回调会用 B 的 AppSecret 去验签，
// 多租户下更是跨租户。查不到就报错，让上层的 401/404 如实暴露配置问题。
func (s *FeishuService) accountByID(ctx context.Context, accountID string) (*model.FeishuAccount, error) {
	var id uint
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr != nil || id == 0 {
		return nil, fmt.Errorf("%w: feishu account id %q", ErrChannelAccountNotFoundById, accountID)
	}
	acc, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, fmt.Errorf("%w: feishu account %d", ErrChannelAccountNotFoundById, id)
	}
	return acc, nil
}

// ErrChannelAccountNotFoundById 按账号 ID 查不到平台账号。
//
// 这是「配置/身份问题」，不是「库暂时不可用」：调用方应据此拒绝回调，
// 绝不能退化成「随便挑一个账号的密钥」。曾经的 GetFirstEnabled 兜底会让 A 的回调
// 用 B 的 AppSecret 验签，多租户下更是跨租户串号。
var ErrChannelAccountNotFoundById = errors.New("平台账号不存在")

type FeishuIntegrationService struct {
	feishu        *FeishuService
	hub           *MessageHubService
	inbox         *InboxService
	ingress       *InboxIngressService
	hubRepo       *repository.MessageHubRepository
	feishuMsgRepo *repository.FeishuMessageRepository
}

func NewFeishuIntegrationService(accountRepo *repository.FeishuAccountRepository, msgRepo *repository.FeishuMessageRepository) *FeishuIntegrationService {
	svc := &FeishuIntegrationService{
		feishu:        NewFeishuService(accountRepo),
		hub:           NewMessageHubService(),
		inbox:         NewInboxService(),
		ingress:       NewInboxIngressService(),
		hubRepo:       repository.NewMessageHubRepository(),
		feishuMsgRepo: msgRepo,
	}
	svc.ingress.SetInboxService(svc.inbox)
	return svc
}

type FeishuIngestRequest struct {
	AccountID uint
	OpenID    string
	UnionID   string
	UserID    string
	Name      string
	MsgType   string
	Content   string
	MsgID     string
	ChatID    string
	ChatType  string
}

func (s *FeishuIntegrationService) IngestMessage(ctx context.Context, req *FeishuIngestRequest) (*model.MessageHub, *model.InboxConversation, error) {
	if s.feishuMsgRepo == nil {
		return nil, nil, errors.New("db nil")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}
	if req.ChatType == "" {
		req.ChatType = "p2p"
	}
	if req.MsgID == "" {
		req.MsgID = fmt.Sprintf("feishu-%d", time.Now().UnixNano())
	}
	convID := req.ChatID
	if convID == "" {
		convID = fmt.Sprintf("feishu-%d-%s", req.AccountID, req.OpenID)
	}
	accountID := fmt.Sprintf("%d", req.AccountID)
	event := &model.MessageEvent{
		EventID:        req.MsgID,
		EventType:      model.EventTypeMessageReceived,
		Channel:        model.ChannelFeishu,
		SenderID:       req.OpenID,
		SenderName:     req.Name,
		SenderType:     "customer",
		ReceiverID:     accountID,
		ConversationID: convID,
		MsgType:        InboundHubMsgType(req.MsgType),
		Content:        req.Content,
		IsGroup:        req.ChatType == "group",
		GroupID:        req.ChatID,
		Timestamp:      time.Now(),
		Extra: map[string]any{
			"account_id": accountID,
		},
	}
	if s.ingress == nil {
		s.ingress = NewInboxIngressService()
	}
	result, err := s.ingress.HandleIngressMessage(ctx, event)
	if err != nil {
		return nil, nil, fmt.Errorf("feishu ingress: %w", err)
	}
	if result == nil || !result.Accepted || result.Duplicate {
		var hubMsg *model.MessageHub
		if s.hubRepo == nil {
			s.hubRepo = repository.NewMessageHubRepository()
		}
		if msg, lookupErr := s.hubRepo.GetByPlatformAccountMsgID(ctx, model.ChannelFeishu, accountID, req.MsgID); lookupErr == nil {
			hubMsg = msg
		}
		var conv *model.InboxConversation
		if hubMsg != nil && hubMsg.ConversationID != "" && s.inbox != nil && s.inbox.inboxRepo != nil {
			if c, cerr := s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, model.ChannelFeishu, accountID, req.OpenID); cerr == nil {
				conv = c
			}
		}
		return hubMsg, conv, nil
	}
	if s.hubRepo == nil {
		s.hubRepo = repository.NewMessageHubRepository()
	}
	hubMsg, _ := s.hubRepo.GetByPlatformAccountMsgID(ctx, model.ChannelFeishu, accountID, req.MsgID)
	var conv *model.InboxConversation
	if hubMsg != nil && s.inbox != nil && s.inbox.inboxRepo != nil {
		if c, cerr := s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, model.ChannelFeishu, accountID, req.OpenID); cerr == nil {
			conv = c
		}
	}
	return hubMsg, conv, nil
}

func (s *FeishuIntegrationService) SendInteractiveCard(ctx context.Context, accountID uint, openID, cardJSON, receiveIDType, conversationID string) error {
	_, err := s.SendInteractiveCardWithReceipt(ctx, accountID, openID, cardJSON, receiveIDType, conversationID)
	return err
}

func (s *FeishuIntegrationService) SendInteractiveCardWithReceipt(ctx context.Context, accountID uint, openID, cardJSON, receiveIDType, conversationID string) (string, error) {
	if strings.TrimSpace(cardJSON) == "" {
		return "", errors.New("feishu card content empty")
	}
	return s.sendMessageTypedEx(ctx, accountID, openID, "interactive", cardJSON, receiveIDType, conversationID)
}

func (s *FeishuIntegrationService) SendMessage(ctx context.Context, accountID uint, openID, content, receiveIDType, conversationID string) error {
	return s.sendMessageTyped(ctx, accountID, openID, "text", content, receiveIDType, conversationID)
}

const feishuRateLimitResetHeader = "x-ogw-ratelimit-reset"

func feishuCallError(status int, body []byte, rateLimitReset string) error {
	ce := &ChannelError{
		Channel:    string(ChannelFeishu),
		StatusCode: status,
		Raw:        fmt.Sprintf("feishu api status %d: %s", status, string(body)),
	}
	var r struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(body, &r) == nil && r.Code != 0 {
		ce.Code = strconv.Itoa(r.Code)
		if status == http.StatusOK {
			ce.Raw = fmt.Sprintf("feishu api code %d: %s", r.Code, r.Msg)
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(rateLimitReset)); err == nil && n > 0 {
		ce.RetryAfter = time.Duration(n) * time.Second
	}
	return ce
}

func (s *FeishuIntegrationService) sendMessageTyped(ctx context.Context, accountID uint, openID, msgType, content, receiveIDType, conversationID string) error {
	_, err := s.sendMessageTypedEx(ctx, accountID, openID, msgType, content, receiveIDType, conversationID)
	return err
}

func (s *FeishuIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, openID, content, receiveIDType, conversationID string) (string, error) {
	return s.sendMessageTypedEx(ctx, accountID, openID, "text", content, receiveIDType, conversationID)
}

func (s *FeishuIntegrationService) sendMessageTypedEx(ctx context.Context, accountID uint, openID, msgType, content, receiveIDType, conversationID string) (string, error) {
	if s.feishuMsgRepo == nil {
		return "", errors.New("db nil")
	}
	acc, err := s.feishu.GetAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("get feishu account: %w", err)
	}
	tk, err := s.getAccessToken(ctx, acc)
	if err != nil {
		logger.Errorf("[feishu] 拉 token 失败（accountID=%d）: %v", accountID, err)
		return "", &ChannelError{
			Channel:   string(ChannelFeishu),
			Category:  CategoryAuth,
			Retryable: false,
			Raw:       "get feishu access token failed: " + err.Error(),
		}
	}
	idType := receiveIDType
	if idType == "" {
		idType = "open_id"
	}
	chatType := "p2p"
	if idType == "open_chat_id" {
		chatType = "group"
	}
	wireIDType := idType
	if wireIDType == "open_chat_id" {
		wireIDType = "chat_id"
	}
	wireContent := content
	if msgType == "text" {
		wireContent = feishuTextContentJSON(content)
	}
	recordAccountError := func(msg string) {
		now := time.Now()
		acc.LastErrorAt = &now
		acc.LastErrorMsg = msg
		if uErr := s.feishu.UpdateAccount(ctx, acc); uErr != nil {
			logger.Warnf("[feishu] 账号错误状态持久化失败 account=%d: %v", acc.ID, uErr)
		}
	}

	body := map[string]any{
		"receive_id": openID,
		"msg_type":   msgType,
		"content":    wireContent,
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST",
		"https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type="+wireIDType,
		bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+tk)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := httpclient.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("send feishu msg: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respB, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		recordAccountError(string(respB))
		return "", feishuCallError(resp.StatusCode, respB, resp.Header.Get(feishuRateLimitResetHeader))
	}
	var apiResult struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respB, &apiResult); err != nil {
		recordAccountError(string(respB))
		return "", fmt.Errorf("parse feishu response: %w (body=%s)", err, string(respB))
	}
	if apiResult.Code != 0 {
		recordAccountError(string(respB))
		return "", feishuCallError(resp.StatusCode, respB, resp.Header.Get(feishuRateLimitResetHeader))
	}
	outMsg := &model.FeishuMessage{
		AccountID: accountID,
		MsgID:     feishuOutboundHubMsgID(accountID, apiResult.Data.MessageID),
		ChatID:    openID,
		ChatType:  chatType,
		SenderID:  openID,
		MsgType:   msgType,
		Content:   content,
		Direction: "outbound",
	}
	if err := s.feishuMsgRepo.Create(ctx, outMsg); err != nil {
		logger.Errorf("[Feishu] 出站消息落库失败 msg_id=%s: %v", outMsg.MsgID, err)
	}
	outConv := conversationID
	if outConv == "" {
		outConv = fmt.Sprintf("feishu-%d-%s", accountID, openID)
	}
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       "feishu",
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          outMsg.MsgID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        msgType,
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     openID,
		Content:        content,
		ConversationID: outConv,
		IsAIReply:      true,
		AIAgent:        "sales_engine",
		SentAt:         timePtr(time.Now()),
	})
	if hubMsg != nil {
		if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
			logger.Warnf("[feishu] upsert outbound to inbox failed: %v", err)
		}
	}
	return outMsg.MsgID, nil
}

func (s *FeishuIntegrationService) getAccessToken(ctx context.Context, acc *model.FeishuAccount) (string, error) {
	if acc.AccessToken != "" && acc.TokenExpires != nil && time.Now().Before(*acc.TokenExpires) {
		return acc.AccessToken, nil
	}
	body := map[string]string{
		"app_id":     acc.AppID,
		"app_secret": acc.AppSecret,
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST",
		"https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal",
		bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := httpclient.Client.Do(req)
	if err != nil {
		return "", bizerr.Wrap(bizerr.CodePlatformUnavail, "刷新飞书 Token 失败（飞书不可达）", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", bizerr.Wrap(bizerr.CodePlatformUnavail, "刷新飞书 Token 失败（返回内容无法解析）", err)
	}
	if out.Code != 0 {

		acc.AccessToken = ""
		acc.TokenExpires = nil
		logger.Errorf("[feishu] 拉 token 失败 code=%d msg=%s（已清空旧 token）", out.Code, out.Msg)
		return "", bizerr.New(bizerr.CodePlatformUnavail, fmt.Sprintf("刷新飞书 Token 失败：code=%d msg=%s", out.Code, out.Msg))
	}
	if out.TenantAccessToken == "" {
		return "", bizerr.New(bizerr.CodePlatformUnavail, fmt.Sprintf("刷新飞书 Token 失败：飞书未返回 token（code=%d msg=%s）", out.Code, out.Msg))
	}
	expires := time.Now().Add(time.Duration(out.Expire-300) * time.Second)
	acc.AccessToken = out.TenantAccessToken
	acc.TokenExpires = &expires
	acc.AccessToken = out.TenantAccessToken
	acc.TokenExpires = &expires
	if uErr := s.feishu.UpdateAccount(ctx, acc); uErr != nil {
		logger.Warnf("[feishu] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
	}
	return out.TenantAccessToken, nil
}

func (s *FeishuIntegrationService) RefreshAccessToken(ctx context.Context, acc *model.FeishuAccount) error {
	if acc == nil {
		return errors.New("account nil")
	}
	acc.AccessToken = ""
	acc.TokenExpires = nil
	_, err := s.getAccessToken(ctx, acc)
	return err
}

type TelegramService struct {
	accRepo *repository.TelegramAccountRepository
}

func NewTelegramService(accRepo *repository.TelegramAccountRepository) *TelegramService {
	if accRepo == nil {
		accRepo = repository.NewTelegramAccountRepository()
	}
	return &TelegramService{accRepo: accRepo}
}

var (
	tgGetBotUsernameFn = tgbot.GetBotUsername
	tgSetWebhookFn     = tgbot.SetWebhook
)

func (s *TelegramService) CreateAccount(ctx context.Context, acc *model.TelegramAccount) (*model.TelegramAccount, error) {
	if acc.AccountName == "" || acc.BotToken == "" {
		return nil, errors.New("account_name and bot_token are required")
	}
	if acc.Status == 0 {
		acc.Status = 1
	}

	if err := s.accRepo.Create(ctx, acc); err != nil {
		return nil, err
	}

	if acc.BotUsername == "" {
		if uname, gerr := tgGetBotUsernameFn(acc.BotToken); gerr == nil && uname != "" {
			acc.BotUsername = uname
		}
	}

	if acc.WebhookSecret == "" {
		acc.WebhookSecret = GenTGWebhookSecret()
	}

	resolvedURL, hasPublic := ResolveTelegramWebhookURLFor(ctx, acc)
	if resolvedURL != "" {
		acc.WebhookURL = resolvedURL
		acc.WebhookEnabled = true
		acc.AIAgentEnabled = true
	}

	if err := s.accRepo.Update(ctx, acc); err != nil {
		logger.Warnf("[TG] 账号 %d(%s) 回写自动填充字段失败: %v", acc.ID, acc.AccountName, err)
	}

	if resolvedURL != "" && hasPublic {
		setWebhookFn := tgSetWebhookFn
		utils.SafeGo(context.Background(), "telegram.async_set_webhook", func(ctx context.Context) {
			if err := setWebhookFn(acc.BotToken, acc.WebhookURL, acc.WebhookSecret); err != nil {
				logger.Warnf("[TG] 账号 %d(%s) 异步 setWebhook 失败: %v (可在 UI 手动重试)", acc.ID, acc.AccountName, err)
				now := time.Now()
				acc.LastErrorAt = &now
				acc.LastErrorMsg = err.Error()
				_ = s.accRepo.Update(tenant.WithTenantID(context.Background(), acc.TenantID), acc)
			} else {
				logger.Infof("[TG] 账号 %d(%s) 异步 setWebhook 成功: %s", acc.ID, acc.AccountName, acc.WebhookURL)
				now := time.Now()
				acc.LastSyncAt = &now
				acc.LastErrorAt = nil
				acc.LastErrorMsg = ""
				_ = s.accRepo.Update(tenant.WithTenantID(context.Background(), acc.TenantID), acc)
			}
		})
	} else {
		utils.SafeGo(context.Background(), "telegram.async_polling_fallback", func(ctx context.Context) {
			StartTelegramPolling(acc)
			logger.Infof("[TG] 账号 %d(%s) 无 public_base_url / 显式 webhook_url，自动降级为 polling 模式", acc.ID, acc.AccountName)
		})
	}

	return acc, nil
}

func (s *TelegramService) GetAccount(ctx context.Context, id uint) (*model.TelegramAccount, error) {
	return s.accRepo.GetByID(ctx, id)
}

func (s *TelegramService) ListAccounts(ctx context.Context) ([]*model.TelegramAccount, error) {
	return s.accRepo.GetAll(ctx)
}

func (s *TelegramService) UpdateAccount(ctx context.Context, acc *model.TelegramAccount) error {
	return s.accRepo.Update(ctx, acc)
}

func (s *TelegramService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accRepo.Delete(ctx, id)
}

func (s *TelegramService) GetSecretsByAccountID(ctx context.Context, accountID string) (botToken, webhookSecret string, err error) {
	if s.accRepo == nil {
		return "", "", errors.New("db nil")
	}
	var id uint
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr != nil || id == 0 {
		return "", "", fmt.Errorf("%w: telegram account id %q", ErrChannelAccountNotFoundById, accountID)
	}
	acc, err := s.accRepo.GetByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	if acc == nil {
		return "", "", fmt.Errorf("%w: telegram account %d", ErrChannelAccountNotFoundById, id)
	}
	return acc.BotToken, acc.WebhookSecret, nil
}

type TelegramIntegrationService struct {
	tg      *TelegramService
	hub     *MessageHubService
	inbox   *InboxService
	ingress *InboxIngressService
	hubRepo *repository.MessageHubRepository
}

func NewTelegramIntegrationService(accRepo *repository.TelegramAccountRepository) *TelegramIntegrationService {
	svc := &TelegramIntegrationService{
		tg:      NewTelegramService(accRepo),
		hub:     NewMessageHubService(),
		inbox:   NewInboxService(),
		ingress: NewInboxIngressService(),
		hubRepo: repository.NewMessageHubRepository(),
	}
	svc.ingress.SetInboxService(svc.inbox)
	return svc
}

type TelegramIngestRequest struct {
	AccountID  uint
	ChatID     int64
	FromID     int64
	FromName   string
	Username   string
	MsgType    string
	Content    string
	MsgID      int64
	IsGroup    bool
	GroupTitle string
}

func (s *TelegramIntegrationService) IngestMessage(ctx context.Context, req *TelegramIngestRequest) (*model.MessageHub, *model.InboxConversation, error) {
	if s.tg == nil {
		return nil, nil, errors.New("db nil")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}
	chatIDStr := fmt.Sprintf("%d", req.ChatID)
	fromIDStr := fmt.Sprintf("%d", req.FromID)
	msgIDStr := fmt.Sprintf("tg_%d", req.MsgID)
	convID := chatIDStr
	accountID := fmt.Sprintf("%d", req.AccountID)
	event := &model.MessageEvent{
		EventID:        msgIDStr,
		EventType:      model.EventTypeMessageReceived,
		Channel:        model.ChannelTelegram,
		SenderID:       fromIDStr,
		SenderName:     req.FromName,
		SenderType:     "customer",
		ReceiverID:     accountID,
		ConversationID: convID,
		MsgType:        InboundHubMsgType(req.MsgType),
		Content:        req.Content,
		IsGroup:        req.IsGroup,
		GroupID:        chatIDStr,
		Timestamp:      time.Now(),
		Extra: map[string]any{
			"account_id": accountID,
		},
	}
	if s.ingress == nil {
		s.ingress = NewInboxIngressService()
	}
	result, err := s.ingress.HandleIngressMessage(ctx, event)
	if err != nil {
		return nil, nil, fmt.Errorf("telegram ingress: %w", err)
	}
	var hubMsg *model.MessageHub
	var conv *model.InboxConversation
	if s.hubRepo != nil {
		hubMsg, _ = s.hubRepo.GetByPlatformAccountMsgID(ctx, "telegram", accountID, msgIDStr)
	}
	if s.inbox != nil && s.inbox.inboxRepo != nil {
		conv, _ = s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, "telegram", accountID, fromIDStr)
	}
	if result == nil || !result.Accepted || result.Duplicate {
		return hubMsg, conv, nil
	}
	return hubMsg, conv, nil
}

func (s *TelegramIntegrationService) SendMessage(ctx context.Context, accountID uint, chatID int64, content string) error {
	return s.SendMessageEx(ctx, accountID, chatID, content, telegram.SendMessageOptions{})
}

func telegramOutboundHubMsgID(accountID uint, messageID int64) string {
	if messageID > 0 {
		return fmt.Sprintf("tg-out-%d-%d", accountID, messageID)
	}
	return fmt.Sprintf("tg-out-%d", time.Now().UnixNano())
}

func feishuOutboundHubMsgID(accountID uint, messageID string) string {
	if messageID != "" {
		return fmt.Sprintf("feishu-out-%d-%s", accountID, messageID)
	}
	return fmt.Sprintf("feishu-out-%d", time.Now().UnixNano())
}

func (s *TelegramIntegrationService) SendMessageEx(ctx context.Context, accountID uint, chatID int64, content string, opts telegram.SendMessageOptions) error {
	_, err := s.SendMessageWithReceipt(ctx, accountID, chatID, content, opts)
	return err
}

func (s *TelegramIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, chatID int64, content string, opts telegram.SendMessageOptions) (string, error) {
	if s.tg == nil {
		return "", errors.New("db nil")
	}
	acc, err := s.tg.GetAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("get tg account: %w", err)
	}
	cli := telegram.NewTelegramClient(acc.BotToken, core.WithHTTPClient(httpclient.Client))

	messageID, err := cli.SendMessage(ctx, chatID, content, opts)
	if err != nil {
		now := time.Now()
		acc.LastErrorAt = &now
		acc.LastErrorMsg = err.Error()
		if uErr := s.tg.UpdateAccount(ctx, acc); uErr != nil {
			logger.Warnf("[tg] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
		}
		s.pushTelegramSendFailureTrace(ctx, accountID, chatID, content, err)
		return "", fmt.Errorf("send tg msg: %w", err)
	}
	chatIDStr := fmt.Sprintf("%d", chatID)
	msgID := telegramOutboundHubMsgID(accountID, messageID)
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       "telegram",
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          msgID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        "text",
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     chatIDStr,
		Content:        content,
		ConversationID: chatIDStr,
		IsAIReply:      true,
		AIAgent:        extractAgentIDFromCtx(ctx),
		SentAt:         timePtr(time.Now()),
	})
	if hubMsg != nil {
		if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
			logger.Warnf("[feishu] upsert outbound to inbox failed: %v", err)
		}
	}
	return msgID, nil
}

func (s *TelegramIntegrationService) pushTelegramSendFailureTrace(ctx context.Context, accountID uint, chatID int64, content string, sendErr error) {
	if s.hub == nil {
		return
	}
	chatIDStr := fmt.Sprintf("%d", chatID)
	reason := "send tg msg"
	if sendErr != nil {
		reason = sendErr.Error()
	}
	if _, err := s.hub.PushSendFailureTrace(ctx, &PushMessageRequest{
		Platform:       "telegram",
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          telegramOutboundHubMsgID(accountID, 0),
		Direction:      "outbound",
		MsgType:        "text",
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     chatIDStr,
		Content:        content,
		ConversationID: chatIDStr,
		IsAIReply:      true,
		AIAgent:        extractAgentIDFromCtx(ctx),
		SentAt:         timePtr(time.Now()),
	}, reason); err != nil {
		logger.Warnf("[tg] 投递失败轨迹落库失败 account=%d chat=%d: %v", accountID, chatID, err)
	}
}

func (s *TelegramIntegrationService) SendCard(ctx context.Context, accountID uint, chatID int64, card *model.RichCard) error {
	_, err := s.SendCardInteractive(ctx, accountID, chatID, card, "")
	return err
}

func (s *TelegramIntegrationService) SendCardInteractive(ctx context.Context, accountID uint, chatID int64, card *model.RichCard, interactionID string) (string, error) {
	if s.tg == nil {
		return "", errors.New("db nil")
	}
	if card == nil {
		return "", errors.New("card 为空")
	}
	acc, err := s.tg.GetAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("get tg account: %w", err)
	}
	cli := telegram.NewTelegramClient(acc.BotToken, core.WithHTTPClient(httpclient.Client))
	text := buildTelegramCardText(card)
	kb := buildTelegramCardKeyboard(card, interactionID)
	tgMsgID, err := cli.SendMessage(ctx, chatID, text, telegram.SendMessageOptions{
		ParseMode:                 "HTML",
		DisableMarkdownConversion: true,
		InlineKeyboard:            kb,
	})
	if err != nil {
		now := time.Now()
		acc.LastErrorAt = &now
		acc.LastErrorMsg = err.Error()
		if uErr := s.tg.UpdateAccount(ctx, acc); uErr != nil {
			logger.Warnf("[tg] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
		}
		return "", fmt.Errorf("send tg card: %w", err)
	}
	chatIDStr := fmt.Sprintf("%d", chatID)
	receiptID := strconv.FormatInt(tgMsgID, 10)
	if tgMsgID == 0 {
		receiptID = fmt.Sprintf("tg-card-out-%d", time.Now().UnixNano())
	}
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       "telegram",
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          receiptID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        "card",
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     chatIDStr,
		Content:        card.Title,
		ConversationID: chatIDStr,
		IsAIReply:      true,
		AIAgent:        "sales_engine",
		SentAt:         timePtr(time.Now()),
	})
	if hubMsg != nil {
		if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
			logger.Warnf("[feishu] upsert outbound to inbox failed: %v", err)
		}
	}
	return receiptID, nil
}

func buildTelegramCardText(card *model.RichCard) string {
	var b strings.Builder
	b.WriteString("<b>")
	b.WriteString(escapeHTML(card.Title))
	b.WriteString("</b>")
	if card.Subtitle != "" {
		b.WriteString("\n")
		b.WriteString(escapeHTML(card.Subtitle))
	}
	if card.Description != "" {
		b.WriteString("\n\n")
		b.WriteString(escapeHTML(card.Description))
	}
	if len(card.Fields) > 0 {
		b.WriteString("\n")
		for k, v := range card.Fields {
			b.WriteString("\n• ")
			b.WriteString(escapeHTML(k))
			b.WriteString(": ")
			b.WriteString(escapeHTML(v))
		}
	}
	return b.String()
}

func buildTelegramCardKeyboard(card *model.RichCard, interactionID string) [][]telegram.InlineButton {
	if len(card.Buttons) == 0 {
		return nil
	}
	rows := make([][]telegram.InlineButton, 0, len(card.Buttons))
	for _, btn := range card.Buttons {
		if btn.Text == "" {
			continue
		}
		ib := telegram.InlineButton{Text: btn.Text, URL: btn.URL}
		if interactionID != "" && btn.URL == "" && btn.Action != "" {
			ib.CallbackData = interactionID
		}
		rows = append(rows, []telegram.InlineButton{ib})
	}
	if len(rows) == 0 {
		return nil
	}
	return rows
}

func escapeHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func subtleConstantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	res := 0
	for i := 0; i < len(a); i++ {
		res |= int(a[i]) ^ int(b[i])
	}
	return res == 0
}

type WhatsAppCloudService struct {
	accRepo *repository.WhatsAppCloudAccountRepository
}

func NewWhatsAppCloudService(accRepo *repository.WhatsAppCloudAccountRepository) *WhatsAppCloudService {
	return &WhatsAppCloudService{accRepo: accRepo}
}

func (s *WhatsAppCloudService) CreateAccount(ctx context.Context, acc *model.WhatsAppCloudAccount) (*model.WhatsAppCloudAccount, error) {
	if acc.AccountName == "" || acc.PhoneNumberID == "" || acc.AccessToken == "" {
		return nil, errors.New("account_name, phone_number_id, access_token are required")
	}
	if acc.Status == 0 {
		acc.Status = 1
	}
	if err := s.accRepo.Create(ctx, acc); err != nil {
		return nil, err
	}
	return acc, nil
}

func (s *WhatsAppCloudService) GetAccount(ctx context.Context, id uint) (*model.WhatsAppCloudAccount, error) {
	return s.accRepo.GetByID(ctx, id)
}

func (s *WhatsAppCloudService) GetAccountByPhone(ctx context.Context, phoneID string) (*model.WhatsAppCloudAccount, error) {
	return s.accRepo.GetByPhoneNumberID(ctx, phoneID)
}

func (s *WhatsAppCloudService) ListAccounts(ctx context.Context) ([]*model.WhatsAppCloudAccount, error) {
	return s.accRepo.GetAll(ctx)
}

func (s *WhatsAppCloudService) UpdateAccount(ctx context.Context, acc *model.WhatsAppCloudAccount) error {
	return s.accRepo.Update(ctx, acc)
}

func (s *WhatsAppCloudService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accRepo.Delete(ctx, id)
}

func (s *WhatsAppCloudService) GetSecretsByAccountID(ctx context.Context, accountID string) (token, appSecret string, err error) {
	if s.accRepo == nil {
		return "", "", errors.New("db nil")
	}
	var id uint
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr != nil || id == 0 {
		return "", "", fmt.Errorf("%w: whatsapp account id %q", ErrChannelAccountNotFoundById, accountID)
	}
	acc, err := s.accRepo.GetByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	if acc == nil {
		return "", "", fmt.Errorf("%w: whatsapp account %d", ErrChannelAccountNotFoundById, id)
	}
	return acc.AccessToken, acc.AppSecret, nil
}

func VerifyWhatsAppSignature(appSecret string, body []byte, signature string) bool {
	if appSecret == "" {
		return true
	}
	signature = strings.TrimPrefix(signature, "sha256=")
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtleConstantTimeEqual(expected, signature)
}

type WhatsAppCloudIntegrationService struct {
	wa      *WhatsAppCloudService
	hub     *MessageHubService
	inbox   *InboxService
	ingress *InboxIngressService
	hubRepo *repository.MessageHubRepository
}

func NewWhatsAppCloudIntegrationService(accRepo *repository.WhatsAppCloudAccountRepository) *WhatsAppCloudIntegrationService {
	svc := &WhatsAppCloudIntegrationService{
		wa:      NewWhatsAppCloudService(accRepo),
		hub:     NewMessageHubService(),
		inbox:   NewInboxService(),
		ingress: NewInboxIngressService(),
		hubRepo: repository.NewMessageHubRepository(),
	}
	svc.ingress.SetInboxService(svc.inbox)
	return svc
}

type WhatsAppIngestRequest struct {
	AccountID    uint
	PhoneFrom    string
	CustomerName string
	MsgType      string
	Content      string
	MsgID        string
	ChatID       string
}

func (s *WhatsAppCloudIntegrationService) IngestMessage(ctx context.Context, req *WhatsAppIngestRequest) (*model.MessageHub, *model.InboxConversation, error) {
	if s.wa == nil {
		return nil, nil, errors.New("db nil")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}
	if req.ChatID == "" {
		req.ChatID = req.PhoneFrom
	}
	if req.MsgID == "" {
		req.MsgID = fmt.Sprintf("whatsapp-%d", time.Now().UnixNano())
	}
	accountID := fmt.Sprintf("%d", req.AccountID)
	event := &model.MessageEvent{
		EventID:        req.MsgID,
		EventType:      model.EventTypeMessageReceived,
		Channel:        model.ChannelWhatsApp,
		SenderID:       req.PhoneFrom,
		SenderName:     req.CustomerName,
		SenderType:     "customer",
		ReceiverID:     accountID,
		ConversationID: req.ChatID,
		MsgType:        InboundHubMsgType(req.MsgType),
		Content:        req.Content,
		Timestamp:      time.Now(),
		Extra: map[string]any{
			"account_id": accountID,
		},
	}
	if s.ingress == nil {
		s.ingress = NewInboxIngressService()
	}
	result, err := s.ingress.HandleIngressMessage(ctx, event)
	if err != nil {
		return nil, nil, fmt.Errorf("whatsapp ingress: %w", err)
	}
	var hubMsg *model.MessageHub
	var conv *model.InboxConversation
	if s.hubRepo != nil {
		hubMsg, _ = s.hubRepo.GetByPlatformAccountMsgID(ctx, "whatsapp", accountID, req.MsgID)
	}
	if s.inbox != nil && s.inbox.inboxRepo != nil {
		conv, _ = s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, "whatsapp", accountID, req.PhoneFrom)
	}
	if result == nil || !result.Accepted || result.Duplicate {
		return hubMsg, conv, nil
	}
	return hubMsg, conv, nil
}

func (s *WhatsAppCloudIntegrationService) SendMessage(ctx context.Context, accountID uint, toPhone, content string) error {
	return s.SendMessageWithTemplate(ctx, accountID, toPhone, content, "", nil)
}

type WhatsAppTemplatePayload struct {
	TemplateName string
	Language     string
	BodyParams   []string
}

func (s *WhatsAppCloudIntegrationService) SendTemplateMessage(ctx context.Context, accountID uint, toPhone, content string, tpl *WhatsAppTemplatePayload) error {
	_, err := s.SendMessageWithReceipt(ctx, accountID, toPhone, content, tpl.TemplateName, tpl)
	return err
}

func (s *WhatsAppCloudIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, toPhone, content, templateName string, tpl *WhatsAppTemplatePayload) (string, error) {
	return s.sendMessageWithTemplate(ctx, accountID, toPhone, content, templateName, tpl)
}

func (s *WhatsAppCloudIntegrationService) SendMessageWithTemplate(ctx context.Context, accountID uint, toPhone, content, templateName string, tpl *WhatsAppTemplatePayload) error {
	_, err := s.sendMessageWithTemplate(ctx, accountID, toPhone, content, templateName, tpl)
	return err
}

func (s *WhatsAppCloudIntegrationService) sendMessageWithTemplate(ctx context.Context, accountID uint, toPhone, content, templateName string, tpl *WhatsAppTemplatePayload) (string, error) {
	if s.wa == nil {
		return "", errors.New("db nil")
	}
	acc, err := s.wa.GetAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("get wa account: %w", err)
	}
	cli := whatsapp.NewCloudClient(acc.PhoneNumberID, acc.AccessToken, core.WithHTTPClient(httpclient.Client))

	var wamid string
	if templateName != "" && tpl != nil {
		lang := tpl.Language
		if lang == "" {
			lang = "zh_CN"
		}
		var components []core.TemplateComponent
		if len(tpl.BodyParams) > 0 {
			params := make([]core.TemplateParameter, 0, len(tpl.BodyParams))
			for _, v := range tpl.BodyParams {
				params = append(params, core.TemplateParameter{Type: "text", Text: v})
			}
			components = append(components, core.TemplateComponent{Type: "body", Parameters: params})
		}
		wamid, err = cli.SendTemplate(ctx, toPhone, templateName, lang, components)
	} else {
		wamid, err = cli.SendText(ctx, toPhone, content)
	}
	if err != nil {
		now := time.Now()
		acc.LastErrorAt = &now
		acc.LastErrorMsg = err.Error()
		if uErr := s.wa.UpdateAccount(ctx, acc); uErr != nil {
			logger.Warnf("[wa] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
		}
		return "", fmt.Errorf("send wa msg: %w", err)
	}
	outType := "text"
	if templateName != "" {
		outType = "template"
	}
	msgID := wamid
	if msgID == "" {
		msgID = fmt.Sprintf("wa-out-%d", time.Now().UnixNano())
	}
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       "whatsapp",
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          msgID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        outType,
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     toPhone,
		Content:        content,
		ConversationID: toPhone,
		IsAIReply:      true,
		AIAgent:        "sales_engine",
		SentAt:         timePtr(time.Now()),
	})
	if hubMsg != nil {
		if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
			logger.Warnf("[feishu] upsert outbound to inbox failed: %v", err)
		}
	}
	return msgID, nil
}

func DecryptFeishuEvent(encryptKey, encrypted string) ([]byte, error) {
	if encryptKey == "" {
		return nil, errors.New("encrypt_key empty")
	}
	enc, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, errors.New("invalid encrypted payload")
	}
	if len(enc) <= aes.BlockSize || len(enc)%aes.BlockSize != 0 {
		return nil, errors.New("invalid encrypted length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := enc[:aes.BlockSize]
	ciphertext := enc[aes.BlockSize:]
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(ciphertext))
	mode.CryptBlocks(plain, ciphertext)
	padLen := int(plain[len(plain)-1])
	if padLen < 1 || padLen > aes.BlockSize || padLen > len(plain) {
		return nil, errors.New("invalid padding")
	}
	for _, b := range plain[len(plain)-padLen:] {
		if int(b) != padLen {
			return nil, errors.New("invalid padding")
		}
	}
	plain = plain[:len(plain)-padLen]

	if len(plain) > 20 {
		n := binary.BigEndian.Uint32(plain[16:20])
		if int(n) == len(plain)-20 {
			return plain[20:], nil
		}
	}
	return plain, nil
}

func timePtr(t time.Time) *time.Time { return &t }

func feishuTextContentJSON(text string) string {
	b, _ := json.Marshal(map[string]string{"text": text})
	return string(b)
}

func feishuCardToInteractiveJSON(card *model.RichCard) (string, error) {
	if card == nil || strings.TrimSpace(card.Title) == "" {
		return "", errors.New("feishu card: title required")
	}
	elements := []map[string]any{}
	if desc := strings.TrimSpace(card.Description); desc != "" {
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": desc,
		})
	}
	for k, v := range card.Fields {
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": fmt.Sprintf("**%s**: %s", k, v),
		})
	}
	buttons := []map[string]any{}
	for _, b := range card.Buttons {
		if b.URL == "" {
			continue
		}
		buttons = append(buttons, map[string]any{
			"tag": "button",
			"text": map[string]any{
				"tag":     "plain_text",
				"content": b.Text,
			},
			"type": "default",
			"url":  b.URL,
		})
	}
	if len(buttons) > 0 {
		elements = append(elements, map[string]any{
			"tag":     "action",
			"actions": buttons,
		})
	}
	cardMap := map[string]any{
		"config": map[string]any{"wide_screen_mode": true},
		"header": map[string]any{
			"title": map[string]any{
				"tag":     "plain_text",
				"content": card.Title,
			},
		},
		"i18n_elements": map[string]any{
			"zh_cn": elements,
		},
	}
	b, err := json.Marshal(cardMap)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
