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

type QQService struct {
	accRepo *repository.AdapterAccountRepository
}

func NewQQService() *QQService {
	return &QQService{accRepo: repository.NewAdapterAccountRepository("sagex")}
}

func (s *QQService) CreateAccount(ctx context.Context, acc *model.AdapterAccount) (*model.AdapterAccount, error) {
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

func (s *QQService) GetAccount(ctx context.Context, id uint) (*model.AdapterAccount, error) {
	return s.accRepo.GetByID(ctx, id)
}

func (s *QQService) ListAccounts(ctx context.Context) ([]*model.AdapterAccount, error) {
	return s.accRepo.GetAll(ctx)
}

func (s *QQService) UpdateAccount(ctx context.Context, acc *model.AdapterAccount) error {
	return s.accRepo.Update(ctx, acc)
}

func (s *QQService) DeleteAccount(ctx context.Context, id uint) error {
	return s.accRepo.Delete(ctx, id)
}

func (s *QQService) UpdateErrorOnly(ctx context.Context, accountID uint, errAt time.Time, errMsg string) error {
	acc, err := s.accRepo.GetByID(ctx, accountID)
	if err != nil {
		return err
	}
	acc.LastErrorAt = &errAt
	acc.LastErrorMsg = errMsg
	return s.accRepo.Update(ctx, acc)
}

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

type QQIntegrationService struct {
	qqSvc   *QQService
	hub     *MessageHubService
	inbox   *InboxService
	ingress *InboxIngressService
	hubRepo *repository.MessageHubRepository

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

func NewQQIntegrationService() *QQIntegrationService {
	svc := &QQIntegrationService{
		qqSvc:     NewQQService(),
		hub:       NewMessageHubService(),
		inbox:     NewInboxService(),
		ingress:   NewInboxIngressService(),
		hubRepo:   repository.NewMessageHubRepository(),
		msgSeqMap: make(map[string]*qqSeqEntry),
	}
	svc.ingress.SetInboxService(svc.inbox)
	return svc
}

type QQIngestRequest struct {
	AccountID uint
	ConvID    string
	SenderID  string
	MsgID     string
	Content   string
	IsGroup   bool
}

func (s *QQIntegrationService) IngestMessage(ctx context.Context, req *QQIngestRequest) (*model.MessageHub, error) {
	if req.MsgID == "" {
		return nil, errors.New("qq ingest: empty msg id")
	}
	convID := req.ConvID
	event := &model.MessageEvent{
		EventID:        req.MsgID,
		EventType:      model.EventTypeMessageReceived,
		GroupCode:      model.ChannelQQ,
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
			"account_id": fmt.Sprintf("%d", req.AccountID),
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

func (s *QQIntegrationService) NextMsgSeq(msgID string) int {
	if msgID == "" {
		return 1 + int(time.Now().UnixNano()%1000)
	}
	s.msgSeqMu.Lock()
	defer s.msgSeqMu.Unlock()
	now := time.Now()
	if e, ok := s.msgSeqMap[msgID]; ok && now.Sub(e.lastUsed) < qqSeqTTL {
		e.seq++
		e.lastUsed = now
		return e.seq
	}
	if _, existed := s.msgSeqMap[msgID]; !existed {
		s.msgSeqCount++
	}
	s.msgSeqMap[msgID] = &qqSeqEntry{seq: 1, lastUsed: now}
	if s.msgSeqCount > qqSeqMaxEntries {
		for k, v := range s.msgSeqMap {
			if now.Sub(v.lastUsed) >= qqSeqTTL {
				delete(s.msgSeqMap, k)
				s.msgSeqCount--
			}
		}
		if s.msgSeqCount > qqSeqMaxEntries {
			s.msgSeqMap = make(map[string]*qqSeqEntry)
			s.msgSeqCount = 0
		}
	}
	return 1
}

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

var qqAPIHTTPClient = newQQAPIHTTPClient()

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

func (s *QQIntegrationService) SendMessage(ctx context.Context, accountID uint, convID, msgID, content string, isGroup ...bool) error {
	if _, err := s.SendMessageWithReceipts(ctx, accountID, convID, msgID, content, isGroup...); err != nil {
		return err
	}
	if outboundCanonicalFromContext(ctx) != nil {
		return nil
	}
	return s.recordDirectOutbound(ctx, accountID, convID, content)
}

func (s *QQIntegrationService) SendMessageWithReceipts(ctx context.Context, accountID uint, convID, msgID, content string, isGroup ...bool) (qq.MessageSendResult, error) {
	acc, err := s.qqSvc.GetAccount(ctx, accountID)
	if err != nil {
		return qq.MessageSendResult{}, fmt.Errorf("get qq account: %w", err)
	}
	opts := []core.ClientOption{core.WithHTTPClient(qqAPIHTTPClient)}
	if base := qqAPIBaseOverride(ctx); base != "" {
		opts = append(opts, core.WithBaseURL(base))
	}
	cli := qq.NewClient(acc.AppID, acc.AppSecret, opts...)
	target := qq.SendTarget{MsgID: msgID, MsgSeq: s.NextMsgSeq(msgID)}
	group := len(isGroup) > 0 && isGroup[0]
	if len(isGroup) == 0 {
		group = isQQGroupConversation(convID)
	}
	if group {
		target.GroupOpenID = convID
	} else {
		target.UserOpenID = convID
	}
	result, err := cli.SendMessageWithReceipts(ctx, target, content)
	if err != nil {
		_ = s.qqSvc.UpdateErrorOnly(ctx, accountID, time.Now(), err.Error())
		return result, bizerr.Wrap(bizerr.CodePlatformUnavail, "发送 QQ 消息失败（渠道不可达或凭据无效）", err)
	}
	return result, nil
}

func (s *QQIntegrationService) recordDirectOutbound(ctx context.Context, accountID uint, convID, content string) error {
	outMsgID := "qq_out_" + fmt.Sprintf("%d_%d", accountID, time.Now().UnixNano())
	hubMsg, _ := s.hub.Push(ctx, &PushMessageRequest{
		GroupCode:      model.ChannelQQ,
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

func isQQGroupConversation(convID string) bool {
	return len(convID) > 0 && (convID[0] == 'G')
}

func GenQQWebhookSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
