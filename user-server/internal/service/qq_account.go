package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/qq"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// QQService QQ 机器人账号 CRUD 服务
type QQService struct {
	accRepo *repository.QQAccountRepository
}

// NewQQService 创建 QQ 账号服务。
//
// 五层架构 §3.2：构造器不接 DB 句柄——账号仓储用 repository 的全局构造器装配。
func NewQQService() *QQService {
	return &QQService{accRepo: repository.NewQQAccountRepository()}
}

// CreateAccount 创建账号
func (s *QQService) CreateAccount(ctx context.Context, acc *model.QQAccount) (*model.QQAccount, error) {
	if acc.AccountName == "" || acc.AppID == "" || acc.AppSecret == "" {
		return nil, errors.New("account_name, app_id and app_secret are required")
	}
	if acc.Status == 0 {
		acc.Status = 1
	}
	if err := s.accRepo.Create(ctx, acc); err != nil {
		return nil, err
	}
	return acc, nil
}

// GetAccount 查询账号
func (s *QQService) GetAccount(ctx context.Context, id uint) (*model.QQAccount, error) {
	return s.accRepo.GetByID(ctx, id)
}

// ListAccounts 列出账号
func (s *QQService) ListAccounts(ctx context.Context) ([]*model.QQAccount, error) {
	return s.accRepo.GetAll(ctx)
}

// UpdateAccount 更新账号
func (s *QQService) UpdateAccount(ctx context.Context, acc *model.QQAccount) error {
	return s.accRepo.Update(ctx, acc)
}

// DeleteAccount 删除账号
func (s *QQService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accRepo.Delete(ctx, id)
}

// UpdateErrorOnly 只写错误状态字段（避免全量 Save 在并发下覆盖他处更新的字段）
func (s *QQService) UpdateErrorOnly(ctx context.Context, accountID uint, errAt time.Time, errMsg string) error {
	acc, err := s.accRepo.GetByID(ctx, accountID)
	if err != nil {
		return err
	}
	acc.LastErrorAt = &errAt
	acc.LastErrorMsg = errMsg
	return s.accRepo.Update(ctx, acc)
}

// getWebhookSecret 取账号的 webhook 验签 secret（供 WebhookService.Verify 使用）
func (s *QQService) getWebhookSecret(ctx context.Context, accountID string) string {
	if s.accRepo == nil {
		return ""
	}
	id, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || id == 0 {
		return ""
	}
	acc, err := s.accRepo.GetByID(ctx, uint(id))
	if err != nil || acc == nil {
		return ""
	}
	return acc.WebhookSecret
}

// VerifyQQCallbackChallenge Op13 回调地址验证：用派生私钥签名 event_ts + plain_token。
// 由 webhook controller 在验签阶段同步调用，直接返回官方要求的应答 JSON。
func (s *QQService) VerifyQQCallbackChallenge(ctx context.Context, accountID string, e *qq.Event) (plainToken, signature string, ok bool) {
	secret := s.getWebhookSecret(ctx, accountID)
	if secret == "" || e.PlainToken == "" {
		return "", "", false
	}
	sig, err := qq.GenerateCallbackTestSignature(secret, e.EventTS, e.PlainToken)
	if err != nil {
		logger.Errorf("[QQ] op13 callback verify failed account=%s: %v", accountID, err)
		return "", "", false
	}
	return e.PlainToken, sig, true
}

// ---------------------------------------------------------------------------
// QQIntegrationService 入站 Ingest + 出站 SendMessage
// ---------------------------------------------------------------------------

// QQIntegrationService QQ 消息集成服务（与 TelegramIntegrationService 同构）
type QQIntegrationService struct {
	qqSvc   *QQService
	hub     *MessageHubService
	inbox   *InboxService
	ingress *InboxIngressService
	hubRepo *repository.MessageHubRepository

	// msgSeq 同一 msg_id 的被动回复 msg_seq 递增（QQ 被动回复 5 分钟限 5 条，
	// 同一 msg_id 重发必须递增 msg_seq，否则平台静默丢弃）。
	// 带 TTL 淘汰：条目 10 分钟未访问即清理（被动窗口仅 5 分钟），防 map 无界增长。
	msgSeqMu    sync.Mutex
	msgSeqMap   map[string]*qqSeqEntry
	msgSeqCount int
}

type qqSeqEntry struct {
	seq      int
	lastUsed time.Time
}

const (
	qqSeqTTL        = 10 * time.Minute
	qqSeqMaxEntries = 4096
)

// NewQQIntegrationService 创建 QQ 集成服务
func NewQQIntegrationService() *QQIntegrationService {
	return &QQIntegrationService{
		qqSvc:     NewQQService(),
		hub:       NewMessageHubService(),
		inbox:     NewInboxService(),
		ingress:   NewInboxIngressService(),
		hubRepo:   repository.NewMessageHubRepository(),
		msgSeqMap: make(map[string]*qqSeqEntry),
	}
}

// QQIngestRequest 入站消息落库请求
type QQIngestRequest struct {
	AccountID uint
	ConvID    string // 群 openid / 单聊 openid
	SenderID  string
	MsgID     string
	Content   string
	IsGroup   bool
}

// IngestMessage 入站消息落 message_hub + upsert inbox（与 TG IngestMessage 同构）
func (s *QQIntegrationService) IngestMessage(ctx context.Context, req *QQIngestRequest) (*model.MessageHub, error) {
	if req.MsgID == "" {
		return nil, errors.New("qq ingest: empty msg id")
	}
	convID := req.ConvID
	event := &model.MessageEvent{
		EventID:        req.MsgID,
		EventType:      model.EventTypeMessageReceived,
		Channel:        model.ChannelQQ,
		SenderID:       req.SenderID,
		SenderType:     "customer",
		ReceiverID:     fmt.Sprintf("%d", req.AccountID),
		MsgType:        model.MsgTypeText,
		Content:        req.Content,
		ConversationID: convID,
		IsGroup:        req.IsGroup,
		GroupID:        req.ConvID,
		Timestamp:      time.Now(),
		Extra: map[string]any{
			"account_id": req.AccountID,
		},
	}
	if s.ingress == nil {
		s.ingress = NewInboxIngressService()
	}
	result, err := s.ingress.HandleIngressMessage(ctx, event)
	if err != nil {
		return nil, fmt.Errorf("qq ingress: %w", err)
	}
	if result == nil || !result.Accepted || result.Duplicate {
		if s.hubRepo == nil {
			s.hubRepo = repository.NewMessageHubRepository()
		}
		if hubMsg, lookupErr := s.hubRepo.GetByPlatformAccountMsgID(ctx, model.ChannelQQ, fmt.Sprintf("%d", req.AccountID), req.MsgID); lookupErr == nil {
			return hubMsg, nil
		}
		return nil, nil
	}
	if s.hubRepo == nil {
		s.hubRepo = repository.NewMessageHubRepository()
	}
	hubMsg, _ := s.hubRepo.GetByPlatformAccountMsgID(ctx, model.ChannelQQ, fmt.Sprintf("%d", req.AccountID), req.MsgID)
	return hubMsg, nil
}

// NextMsgSeq 同一 msg_id 的 msg_seq 自增（平台要求相同 msg_id+msg_seq 视为重复发送）。
// 主动消息（msgID 为空）走随机 seq；被动回复按 msg_id 计数递增，
// 条目带 TTL 惰性淘汰防无界增长。
func (s *QQIntegrationService) NextMsgSeq(msgID string) int {
	if msgID == "" {
		return 1 + int(time.Now().UnixNano()%1000) // 主动消息随机 seq
	}
	s.msgSeqMu.Lock()
	defer s.msgSeqMu.Unlock()
	now := time.Now()
	if e, ok := s.msgSeqMap[msgID]; ok && now.Sub(e.lastUsed) < qqSeqTTL {
		e.seq++
		e.lastUsed = now
		return e.seq
	}
	// 新条目或过期条目重建（被动窗口外重置 seq 从 1 起，安全）
	if _, existed := s.msgSeqMap[msgID]; !existed {
		s.msgSeqCount++
	}
	s.msgSeqMap[msgID] = &qqSeqEntry{seq: 1, lastUsed: now}
	// 惰性清扫：条目数超阈值时剔除过期项
	if s.msgSeqCount > qqSeqMaxEntries {
		for k, v := range s.msgSeqMap {
			if now.Sub(v.lastUsed) >= qqSeqTTL {
				delete(s.msgSeqMap, k)
				s.msgSeqCount--
			}
		}
		if s.msgSeqCount > qqSeqMaxEntries {
			// 极端场景（高频活跃 msg_id 超阈值）：放弃追踪，整体重置
			s.msgSeqMap = make(map[string]*qqSeqEntry)
			s.msgSeqCount = 0
		}
	}
	return 1
}

// QQ 出站防线（F-S079-02）：qq_api_base_url 是部署级出站端点，写口按平台级拦截，
// 但存量租户覆盖行可能绕过写口直接落库，所以读口必须再校一次。
// 两个包级变量是测试缝（模拟平台多在 127.0.0.1），**生产默认必须是严格档**：
// validator 用 ValidateEgressHTTPURL（比配置期更严：拒 userinfo/fragment/反斜杠），
// client 用 GuardedTransport（拨号期复校，挡 DNS rebinding）+ 禁跟随重定向。
var validateQQAPIBaseURL = urlguard.ValidateEgressHTTPURL

var newQQAPIHTTPClient = func() *http.Client {
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: urlguard.GuardedTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// qqAPIHTTPClient 是全进程共用的出站 client：SendMessage 高频调用，若在每条消息里
// 调工厂就会每条重建一次 http.Transport、丢掉连接池与 keep-alive（性能回归）。
// 严格档由工厂保证，测试通过替换本单例指向 httptest，不在热路径上做装配。
var qqAPIHTTPClient = newQQAPIHTTPClient()

// qqAPIBaseOverride 覆盖官方 API 域名（SaaS 配置面改造 B13，2026-11-17：
// QQ_API_BASE_URL 环境变量退役，入参数中心 channelbot.qq_api_base_url）。
// 生产留空走官方 https://api.bot.qq.com；测试经 QQAPIBaseURLOverrideForTest 指向模拟平台。
// 非空值一律运行期复校，非法值 fail-closed 回官方域名，不把出站目标交给参数中心的值。
func qqAPIBaseOverride(ctx context.Context) string {
	base := strings.TrimSpace(GlobalConfigParam().GetString(ctx, "channelbot", "qq_api_base_url", ""))
	if base == "" {
		return ""
	}
	if err := validateQQAPIBaseURL(base); err != nil {
		logger.Warnf("[QQ] 忽略非法 API 基址，回退官方域名: %v", err)
		return ""
	}
	return base
}

// QQAPIBaseURLOverrideForTest 测试装配口（跨包测试用，与 DisableAIQuietHoursForTest 同先例）。
// 除参数中心缓存外，还临时放宽两道缝（validator 放行、client 单例换成无 Transport
// 守卫的普通 client），以便指向 httptest 的 127.0.0.1；工厂本身不动。
// cleanup 必须把生产严格档恢复回去，否则后续用例会在"测试缝已软"的状态下跑。
func QQAPIBaseURLOverrideForTest(base string) func() {
	svc := &ConfigParamService{
		cache:  map[string]paramEntry{"channelbot.qq_api_base_url": {value: base, expiresAt: time.Now().Add(time.Hour)}},
		loaded: map[string]bool{},
		nowFn:  time.Now,
	}
	SetGlobalForTest(svc)
	origValidate := validateQQAPIBaseURL
	origClient := qqAPIHTTPClient
	validateQQAPIBaseURL = func(string) error { return nil }
	qqAPIHTTPClient = &http.Client{Timeout: 15 * time.Second}
	return func() {
		validateQQAPIBaseURL = origValidate
		qqAPIHTTPClient = origClient
		SetGlobalForTest(nil)
	}
}

// SendMessage 出站发送 AI 回复。
// convID 为群 openid（群聊回复）或单聊 openid；msgID 为被回复的原消息 ID（被动回复关联）；
// isGroup 由调用方从入站事件携带（优先于启发式判定）。
func (s *QQIntegrationService) SendMessage(ctx context.Context, accountID uint, convID, msgID, content string, isGroup ...bool) error {
	acc, err := s.qqSvc.GetAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("get qq account: %w", err)
	}
	opts := []core.ClientOption{core.WithHTTPClient(qqAPIHTTPClient)}
	if base := qqAPIBaseOverride(ctx); base != "" {
		opts = append(opts, core.WithBaseURL(base))
	}
	cli := qq.NewClient(acc.AppID, acc.AppSecret, opts...)
	target := qq.SendTarget{MsgID: msgID, MsgSeq: s.NextMsgSeq(msgID)}
	// 群/单聊判定：优先用调用方传入的结构化标记，缺省回退 openid 前缀启发式
	group := len(isGroup) > 0 && isGroup[0]
	if len(isGroup) == 0 {
		group = isQQGroupConversation(convID)
	}
	if group {
		target.GroupOpenID = convID
	} else {
		target.UserOpenID = convID
	}
	if _, err := cli.SendMessage(ctx, target, content); err != nil {
		_ = s.qqSvc.UpdateErrorOnly(ctx, accountID, time.Now(), err.Error())
		// 渠道原文常带 "not found"（app_id/密钥无效时 QQ 就回这类话），裸 fmt 包上去
		// 会被 response.ErrorFromDB 按文本翻成 404「记录不存在」——现场实测把"凭据错了"
		// 说成"账号没了"。这里显式声明上游失败（5xxx ⇒ 502），保留渠道真因。
		return bizerr.Wrap(bizerr.CodePlatformUnavail, "发送 QQ 消息失败（渠道不可达或凭据无效）", err)
	}
	// 成功后记录出站消息到 message_hub + inbox（与 TG 出站落库一致）
	outMsgID := "qq_out_" + fmt.Sprintf("%d_%d", accountID, time.Now().UnixNano())
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       model.ChannelQQ,
		AccountID:      fmt.Sprintf("%d", accountID),
		MsgID:          outMsgID,
		Direction:      "outbound",
		Status:         model.BridgeAckStatusDelivered,
		MsgType:        model.MsgTypeText,
		SenderID:       fmt.Sprintf("%d", accountID),
		ReceiverID:     convID,
		Content:        content,
		ConversationID: convID,
		IsGroup:        isQQGroupConversation(convID),
		GroupID:        convID,
		IsAIReply:      true,
		AIAgent:        "sales_engine",
		SentAt:         timePtr(time.Now()),
	})
	if hubMsg != nil && s.inbox != nil {
		if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
			logger.Warnf("[QQ] upsert outbound inbox failed conv=%s: %v", convID, err)
		}
	}
	return nil
}

// isQQGroupConversation 判断会话 ID 是否为群 openid。
// 群 openid 以 "G" 开头、单聊/用户 openid 以 "C"/其他开头（官方命名惯例，仅作启发式）。
func isQQGroupConversation(convID string) bool {
	return len(convID) > 0 && (convID[0] == 'G')
}

// GenQQWebhookSecret 生成随机 webhook secret 备用（官方 BotSecret 由管理端下发，本函数仅测试用）
func GenQQWebhookSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
