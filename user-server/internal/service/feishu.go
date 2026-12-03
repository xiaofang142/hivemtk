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

// NewFeishuService 构造：账号仓储由装配点注入（service 不再握 DB 句柄，见五层架构 §3.2）。
// 传 nil 表示"没有账号仓储"：读写口会以明确错误拒绝，而不是 panic 在某个空指针上。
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

	var id uint
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr == nil && id > 0 {
		if acc, gerr := s.accountRepo.GetByID(ctx, id); gerr == nil && acc != nil {
			return acc.AppID, acc.VerificationToken, acc.EncryptKey, nil
		}
	}
	if acc, gerr := s.accountRepo.GetFirstEnabled(ctx); gerr == nil && acc != nil {
		return acc.AppID, acc.VerificationToken, acc.EncryptKey, nil
	}
	acc, err := s.accountRepo.GetFirst(ctx)
	if err != nil {
		return "", "", "", err
	}
	return acc.AppID, acc.VerificationToken, acc.EncryptKey, nil
}

type FeishuIntegrationService struct {
	feishu        *FeishuService
	hub           *MessageHubService
	inbox         *InboxService
	ingress       *InboxIngressService
	hubRepo       *repository.MessageHubRepository
	feishuMsgRepo *repository.FeishuMessageRepository
}

// NewFeishuIntegrationService 构造：账号仓储 + 消息仓储都由装配点注入（不握 DB 句柄）。
func NewFeishuIntegrationService(accountRepo *repository.FeishuAccountRepository, msgRepo *repository.FeishuMessageRepository) *FeishuIntegrationService {
	return &FeishuIntegrationService{
		feishu:        NewFeishuService(accountRepo),
		hub:           NewMessageHubService(),
		inbox:         NewInboxService(),
		ingress:       NewInboxIngressService(),
		hubRepo:       repository.NewMessageHubRepository(),
		feishuMsgRepo: msgRepo,
	}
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

// SendInteractiveCard 发送飞书 interactive 卡片消息（msg_type=interactive）。
// cardJSON 为卡片 JSON 字符串（元素层，不含外层 msg_type/receive_id 包装）；
// 卡片 JSON 2.0 需在卡内声明 "schema":"2.0"，≤30KB。
// conversationID 语义与 SendMessage 一致：非空时出站记录落同一会话。
func (s *FeishuIntegrationService) SendInteractiveCard(ctx context.Context, accountID uint, openID, cardJSON, receiveIDType, conversationID string) error {
	_, err := s.SendInteractiveCardWithReceipt(ctx, accountID, openID, cardJSON, receiveIDType, conversationID)
	return err
}

// SendInteractiveCardWithReceipt 同 SendInteractiveCard，成功时返回平台回执 id
// （飞书 message_id；specs/024 T211 用它登记卡片交互上下文）。
func (s *FeishuIntegrationService) SendInteractiveCardWithReceipt(ctx context.Context, accountID uint, openID, cardJSON, receiveIDType, conversationID string) (string, error) {
	if strings.TrimSpace(cardJSON) == "" {
		return "", errors.New("feishu card content empty")
	}
	return s.sendMessageTypedEx(ctx, accountID, openID, "interactive", cardJSON, receiveIDType, conversationID)
}

// SendMessage 发送飞书文本消息。
// conversationID：入站会话 ID（chat_id，oc_ 开头）。非空时出站记录落同一会话，
// 保证钩子3 方向判定/去重/Recheck 与入站一致；为空时回退旧格式 feishu-{account}-{openID}。
func (s *FeishuIntegrationService) SendMessage(ctx context.Context, accountID uint, openID, content, receiveIDType, conversationID string) error {
	return s.sendMessageTyped(ctx, accountID, openID, "text", content, receiveIDType, conversationID)
}

// feishuRateLimitResetHeader 官方限流口径："失败的响应头中包含 x-ogw-ratelimit-reset，
// 使用该响应头延迟请求是解除限频的最好方法" ⇒ 等待值在 HTTP 头里，
// 只看状态码与响应体文案的判据结构上取不到它。
const feishuRateLimitResetHeader = "x-ogw-ratelimit-reset"

// feishuCallError 飞书出站失败的构造点：HTTP 状态码、业务码（99991400 一类）、
// 限流响应头一次取全。错误串与引入本函数之前的两种形态保持一致。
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

// sendMessageTyped 按 msg_type 发送飞书消息（text/interactive 等）并统一落库。
// 委托 sendMessageTypedEx 并丢弃回执 id，老调用方签名零影响。
func (s *FeishuIntegrationService) sendMessageTyped(ctx context.Context, accountID uint, openID, msgType, content, receiveIDType, conversationID string) error {
	_, err := s.sendMessageTypedEx(ctx, accountID, openID, msgType, content, receiveIDType, conversationID)
	return err
}

// SendMessageWithReceipt 同 SendMessage，成功时返回出站回执 id（message_hub 键
// `feishu-out-{account}-{平台message_id}`：可与 message_hub 行 join，运营台
// _tracking.message_id 不再是查无此行的占位假号；失败返回空串）。
func (s *FeishuIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, openID, content, receiveIDType, conversationID string) (string, error) {
	return s.sendMessageTypedEx(ctx, accountID, openID, "text", content, receiveIDType, conversationID)
}

// sendMessageTypedEx 按 msg_type 发送飞书消息并统一落库，返回出站回执 id。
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
		// 真实原因必须跟着返回：只给一句常量会让授权类失败在归一层落进 unknown+retryable，
		// 于是该 fail-fast 的失败被无限重试（N-11③）。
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
	// 上线前的两处契约归一（open_chat_id 是服务内部的群聊标记，官方取值只有
	// open_id|union_id|user_id|email|chat_id；content 必须是序列化后的 JSON 字符串）：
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
	// 飞书业务错误走 HTTP 200 + 非零 code（如 230013 出联系人范围），
	// 只看状态码会把「没送达」记成「已送达」，持久化重试通道也就永不触发。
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
	// 仓内五处同类腿（TG/企微/公众号/WhatsApp/钉钉）都是「err != nil 或 token 为空」双保险，飞书是漏判的第六处：
	// 少了这一句会把 ""连同未来过期时间写回账号行，调用方再拿空 token 真发一次请求，
	// 现场只剩平台侧的鉴权错误码，根因（上一跳就没给凭证）丢掉。守卫必须在写缓存之前。
	if out.TenantAccessToken == "" {
		return "", bizerr.New(bizerr.CodePlatformUnavail, fmt.Sprintf("刷新飞书 Token 失败：飞书未返回 token（code=%d msg=%s）", out.Code, out.Msg))
	}
	expires := time.Now().Add(time.Duration(out.Expire-300) * time.Second)
	acc.AccessToken = out.TenantAccessToken
	acc.TokenExpires = &expires
	acc.AccessToken = out.TenantAccessToken
	acc.TokenExpires = &expires
	if uErr := s.feishu.UpdateAccount(ctx, acc); uErr != nil {
		// 持久化失败只影响下次重启前的自愈，记日志留痕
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

// NewTelegramService 构造：账号仓储由装配点注入。
//
// nil 的语义保留历史行为——退到进程全局句柄（控制器/用例里 `NewTelegramService(nil)`
// 表达的是"没注入，用默认那一份"）。要复用同一个连接请显式传
// repository.NewTelegramAccountRepositoryWithDB(db)。
func NewTelegramService(accRepo *repository.TelegramAccountRepository) *TelegramService {
	if accRepo == nil {
		accRepo = repository.NewTelegramAccountRepository()
	}
	return &TelegramService{accRepo: accRepo}
}

// TelegramService.CreateAccount 的两条外部 IO 腿以函数变量注入（与飞书媒体三条腿同一手法，
// 见 webhook_channel_feishu.go 的 feishuTenantTokenFn）：getMe 与 setWebhook 都要访问
// api.telegram.org，而建号用例断言的是落库与取回，把红权利交给官方站点的可用性没有意义。
// 生产指向实现本身；测试装"只会报错"的替身，替身被走到的次数就是这两条分支的覆盖证据。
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

	// 1. 先落库，拿到自增 ID（后续推导 webhook_url 需要 acc.ID）
	if err := s.accRepo.Create(ctx, acc); err != nil {
		return nil, err
	}

	// 2. 自动获取 bot_username（异步尝试，失败不阻断创建）
	if acc.BotUsername == "" {
		if uname, gerr := tgGetBotUsernameFn(acc.BotToken); gerr == nil && uname != "" {
			acc.BotUsername = uname
		}
	}

	// 3. 自动生成 webhook_secret（无需用户填写）
	if acc.WebhookSecret == "" {
		acc.WebhookSecret = GenTGWebhookSecret()
	}

	// 4. 推导 webhook_url：优先用户显式填写，其次 public_base_url（按本租户解析）
	resolvedURL, hasPublic := ResolveTelegramWebhookURLFor(ctx, acc)
	if resolvedURL != "" {
		acc.WebhookURL = resolvedURL
		acc.WebhookEnabled = true
		acc.AIAgentEnabled = true
	}

	// 5. 回写自动填充的字段（bot_username / webhook_secret / webhook_url / webhook_enabled / ai_agent_enabled）
	if err := s.accRepo.Update(ctx, acc); err != nil {
		logger.Warnf("[TG] 账号 %d(%s) 回写自动填充字段失败: %v", acc.ID, acc.AccountName, err)
	}

	// 6. 异步注册 webhook 或降级 polling（goroutine 不阻断 HTTP 响应）
	if resolvedURL != "" && hasPublic {
		// 包级注入点进协程前先快照成本地值：上一条用例残留的协程若直读包级变量，会和下一条用例装替身的写撞成 DATA RACE。
		setWebhookFn := tgSetWebhookFn
		utils.SafeGo(context.Background(), "telegram.async_set_webhook", func(ctx context.Context) {
			if err := setWebhookFn(acc.BotToken, acc.WebhookURL, acc.WebhookSecret); err != nil {
				logger.Warnf("[TG] 账号 %d(%s) 异步 setWebhook 失败: %v (可在 UI 手动重试)", acc.ID, acc.AccountName, err)
				now := time.Now()
				acc.LastErrorAt = &now
				acc.LastErrorMsg = err.Error()
				// 行自证（specs/001-saas-multi-tenant T027）：本协程是 HTTP 建号请求的收尾，
				// 脱离了请求 ctx，但账号行刚创建、acc.TenantID 已由 on 模式隔离 callback 填好
				// （off 模式为 0 → WithTenantID 原样返回，行为与旧版本等价）。裸
				// context.Background() 在 TENANT_MODE=on 下这次 Update 会被 fail-closed 拒绝。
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
		// 无公网域名 → 自动降级 polling（StartTelegramPolling 内部会抢占分布式锁，幂等）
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
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr == nil && id > 0 {
		if acc, gerr := s.accRepo.GetByID(ctx, id); gerr == nil && acc != nil {
			return acc.BotToken, acc.WebhookSecret, nil
		}
	}
	if acc, gerr := s.accRepo.GetFirstEnabled(ctx); gerr == nil && acc != nil {
		return acc.BotToken, acc.WebhookSecret, nil
	}
	acc, err := s.accRepo.GetFirst(ctx)
	if err != nil {
		return "", "", err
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
	return &TelegramIntegrationService{
		tg:      NewTelegramService(accRepo),
		hub:     NewMessageHubService(),
		inbox:   NewInboxService(),
		ingress: NewInboxIngressService(),
		hubRepo: repository.NewMessageHubRepository(),
	}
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

// telegramOutboundHubMsgID 出站消息在 message_hub 的 msg_id。
//
// 必须含 accountID：message_hub 唯一键是 (platform,msg_id,conversation_id)，不含账号，
// 而 TG 的 message_id 是「每个 bot 每个 chat 各自计数」——两个 bot 服务同一个客户时
// 必然产生相同编号，只写 tg-<message_id> 会撞唯一键，导致发送已成功却落库失败，
// 上层据「无出站记录」误判未回复并重复生成投递。
func telegramOutboundHubMsgID(accountID uint, messageID int64) string {
	if messageID > 0 {
		return fmt.Sprintf("tg-out-%d-%d", accountID, messageID)
	}
	return fmt.Sprintf("tg-out-%d", time.Now().UnixNano())
}

// feishuOutboundHubMsgID 出站消息在 message_hub 的 msg_id（I29：键含平台真实
// message_id，可与回执/撤回反查对齐；旧 feishu-out-{纳秒} 无平台号可寻址）。
// 含 accountID 理由同 telegramOutboundHubMsgID（唯一键不含账号，防跨账号撞键）。
func feishuOutboundHubMsgID(accountID uint, messageID string) string {
	if messageID != "" {
		return fmt.Sprintf("feishu-out-%d-%s", accountID, messageID)
	}
	return fmt.Sprintf("feishu-out-%d", time.Now().UnixNano())
}

// SendMessageEx 带完整 SendMessageOptions（ParseMode / ReplyToMessageID / DisableWebPreview 等）
//
// 委托 SendMessageWithReceipt 并丢弃回执 id，老调用方签名零影响。
func (s *TelegramIntegrationService) SendMessageEx(ctx context.Context, accountID uint, chatID int64, content string, opts telegram.SendMessageOptions) error {
	_, err := s.SendMessageWithReceipt(ctx, accountID, chatID, content, opts)
	return err
}

// SendMessageWithReceipt 同 SendMessageEx，成功时返回出站回执 id（message_hub 键
// `tg-out-{account}-{平台消息号}`：可与 message_hub 行 join，运营台 _tracking.message_id
// 不再是查无此行的占位假号；失败返回空串）。
func (s *TelegramIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, chatID int64, content string, opts telegram.SendMessageOptions) (string, error) {
	if s.tg == nil {
		return "", errors.New("db nil")
	}
	acc, err := s.tg.GetAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("get tg account: %w", err)
	}
	cli := telegram.NewTelegramClient(acc.BotToken, core.WithHTTPClient(httpclient.Client))

	// Client.SendMessage 内部已按分片做 3 次退避重试（传输错误/429/5xx，4xx 直接失败），
	// 服务层不再叠第二层重试，否则一次抖动最多放大成 12 个 sendMessage 请求。
	messageID, err := cli.SendMessage(ctx, chatID, content, opts)
	if err != nil {
		now := time.Now()
		acc.LastErrorAt = &now
		acc.LastErrorMsg = err.Error()
		if uErr := s.tg.UpdateAccount(ctx, acc); uErr != nil {
			logger.Warnf("[tg] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
		}
		// 失败也要留出站轨迹：否则会话里只剩客户入站行，事后既看不出 AI 生成过回复、
		// 也看不出投递失败。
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

// pushTelegramSendFailureTrace 投递失败时补一条 send_failed 出站轨迹（只落库，不进 inbox 镜像）。
//
// 不落轨迹的后果不是"少一行数据"：会话最后一条永远是客户入站行，补触发链路只能靠日志
// 猜"到底发没发过"，事后复盘也无法区分"没生成回复"与"生成了但没投出去"。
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

// SendCardInteractive 发送富卡并返回平台回执 id（message_id）。
//
// interactionID 非空时，带 Action 的按钮写成 callback_data=interactionID（specs/024 T211）：
// 客户点击后平台把该 id 回传，中台据 channel_interactions 反查「哪张卡、哪个动作」。
// 按钮本身不逐颗分配 id —— 一张卡一行，动作集合在 Payload.actions 里，
// 这样 callback_data 只有 19 字节，稳在 Telegram 64 字节上限内。
//
// SendCard 保持原签名（错误丢弃回执 id），老调用方零改动。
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
			// 持久化失败只影响下次重启前的自愈，记日志留痕
			logger.Warnf("[tg] 新 token 持久化失败 account=%d: %v", acc.ID, uErr)
		}
		return "", fmt.Errorf("send tg card: %w", err)
	}
	chatIDStr := fmt.Sprintf("%d", chatID)
	// 回执键用真实 message_id（此前是 tg-card-out-<nano> 假号，无法与平台 join）；
	// 平台没给 id（异常回包）才退回时间戳假号，保证 message_hub 主键非空。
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
		// 有 Action 无 URL 的按钮本来是裸按钮（Telegram 会拒收无 url/callback 的内联按钮）；
		// 有了交互上下文后统一写成 callback_data，客户点击才有回执可回。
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
	if _, scanErr := fmt.Sscanf(accountID, "%d", &id); scanErr == nil && id > 0 {
		if acc, gerr := s.accRepo.GetByID(ctx, id); gerr == nil && acc != nil {
			return acc.AccessToken, acc.AppSecret, nil
		}
	}
	if acc, gerr := s.accRepo.GetFirstEnabled(ctx); gerr == nil && acc != nil {
		return acc.AccessToken, acc.AppSecret, nil
	}
	acc, err := s.accRepo.GetFirst(ctx)
	if err != nil {
		return "", "", err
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
	return &WhatsAppCloudIntegrationService{
		wa:      NewWhatsAppCloudService(accRepo),
		hub:     NewMessageHubService(),
		inbox:   NewInboxService(),
		ingress: NewInboxIngressService(),
		hubRepo: repository.NewMessageHubRepository(),
	}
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

// WhatsAppTemplatePayload 超出 24h 客服窗口时的模板兜底参数。
// TemplateName/Language 必填；BodyParams 按序填充模板 {{1}} {{2}} 占位符。
type WhatsAppTemplatePayload struct {
	TemplateName string
	Language     string
	BodyParams   []string
}

// SendTemplateMessage 通过 Cloud API 发送模板消息（窗外合规触达路径）。
// 成功后与 SendMessage 一致落 feishu_messages 之外的 hub/inbox 出站记录。
// 委托 SendMessageWithReceipt 并丢弃回执 id，老调用方签名零影响。
func (s *WhatsAppCloudIntegrationService) SendTemplateMessage(ctx context.Context, accountID uint, toPhone, content string, tpl *WhatsAppTemplatePayload) error {
	_, err := s.SendMessageWithReceipt(ctx, accountID, toPhone, content, tpl.TemplateName, tpl)
	return err
}

// SendMessageWithReceipt 发送 WA 消息并返回出站回执 id（message_hub 键=平台 wamid
// `wamid.xxx`，与 Meta 状态回执、hub 行同一取值；I29：适配器不再自造 wa-{账号}-{纳秒}
// 占位假号。模板名语义同 SendMessageWithTemplate）。
func (s *WhatsAppCloudIntegrationService) SendMessageWithReceipt(ctx context.Context, accountID uint, toPhone, content, templateName string, tpl *WhatsAppTemplatePayload) (string, error) {
	return s.sendMessageWithTemplate(ctx, accountID, toPhone, content, templateName, tpl)
}

// SendMessageWithTemplate 发送 WA 消息：模板名为空走自由文本（仅 24h 客服窗口内），
// 非空走预审批模板（窗外唯一合规路径）。
// 委托 sendMessageWithTemplate 并丢弃回执 id，老调用方签名零影响。
func (s *WhatsAppCloudIntegrationService) SendMessageWithTemplate(ctx context.Context, accountID uint, toPhone, content, templateName string, tpl *WhatsAppTemplatePayload) error {
	_, err := s.sendMessageWithTemplate(ctx, accountID, toPhone, content, templateName, tpl)
	return err
}

// sendMessageWithTemplate 发送 WA 消息并返回出站回执 id（hub 键=平台 wamid）。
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
			// 持久化失败只影响下次重启前的自愈，记日志留痕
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

// DecryptFeishuEvent 按飞书/Lark 官方事件加密规范解密：AES-256-CBC，
// 密钥 = sha256(EncryptKey)，IV 为 base64 解码后密文的前 16 字节，PKCS#7 填充。
// 参考：飞书开放平台「事件订阅 Encrypt Key 加密配置案例」。
func DecryptFeishuEvent(encryptKey, encrypted string) ([]byte, error) {
	if encryptKey == "" {
		return nil, errors.New("encrypt_key empty")
	}
	enc, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, errors.New("invalid encrypted payload")
	}
	// IV 占 16 字节，至少还需要一个完整密文块；16 字节的载荷会让后续索引空切片。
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
	// 完整校验 PKCS#7 填充，避免只信末字节把截断/伪造载荷当成有效明文。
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

// feishuCardToInteractiveJSON 把内部 RichCard 映射为飞书 interactive 卡片 content JSON。
// 采用卡片 JSON 1.0 的 i18n_elements（兼容面最大）；按钮仅映射带 URL 的跳转项。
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
