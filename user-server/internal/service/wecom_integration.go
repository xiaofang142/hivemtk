package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// ErrWeComUpstreamSend 企微**上游**投递失败（凭据错 40013、网络不可达、接口下线）。
//
// D-42（2026-11-07）：控制器原来把所有错误统一回 400「入参错误」，
// 企微侧 errcode=40013 invalid corpid 被当成"客户端请求有问题"，
// 客户端会原样重试、运维也看不出该改凭据。用哨兵把上游失败与
// 入参/业务校验错误分开，controller 据此回 502 UPSTREAM_FAILURE_5005。
var ErrWeComUpstreamSend = errors.New("wecom upstream send failed")

// WeComIntegrationService 企微与消息中台/统一收件箱集成
type WeComIntegrationService struct {
	repo      *repository.WeComAccountRepository
	hub       *MessageHubService
	inbox     *InboxService
	healthSvc *WeComAccountHealthService
	wecom     *WeComService
	ingress   *InboxIngressService
	hubRepo   *repository.MessageHubRepository
}

// NewWeComIntegrationService 创建集成服务。
//
// 五层架构 §3.2：构造器不接 DB 句柄——账号仓储与健康度服务各自装配
// （都走 repository 的全局构造器）。
func NewWeComIntegrationService() *WeComIntegrationService {
	inbox := NewInboxService()
	ingress := NewInboxIngressService()
	ingress.SetInboxService(inbox)
	return &WeComIntegrationService{
		repo:      repository.NewWeComAccountRepository(),
		hub:       NewMessageHubService(),
		inbox:     inbox,
		healthSvc: NewWeComAccountHealthService(),
		wecom:     NewWeComService(),
		ingress:   ingress,
		hubRepo:   repository.NewMessageHubRepository(),
	}
}

// IngestRequest 接入请求
type IngestRequest struct {
	AccountID      uint      `json:"account_id"`
	ExternalUserID string    `json:"external_user_id"`
	Name           string    `json:"name"`
	MsgType        string    `json:"msg_type"`
	Content        string    `json:"content"`
	MediaURL       string    `json:"media_url"`
	MsgID          string    `json:"msg_id"`
	ConversationID string    `json:"conversation_id"`
	IsGroup        bool      `json:"is_group"`
	GroupID        string    `json:"group_id"`
	ReceivedAt     time.Time `json:"received_at"`
}

// IngestMessage 将企微消息接入消息中台与统一收件箱
func (s *WeComIntegrationService) IngestMessage(ctx context.Context, req *IngestRequest) (*model.MessageHub, *model.InboxConversation, error) {
	if s.repo == nil {
		return nil, nil, fmt.Errorf("db is nil")
	}
	if req.AccountID == 0 || req.ExternalUserID == "" {
		return nil, nil, fmt.Errorf(" account_id, external_user_id are required")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}
	if req.ReceivedAt.IsZero() {
		req.ReceivedAt = time.Now()
	}
	if req.MsgID == "" {
		req.MsgID = fmt.Sprintf("wecom-%s", uuid.NewString())
	}
	if req.ConversationID == "" {
		req.ConversationID = fmt.Sprintf("wecom-%d-%s", req.AccountID, req.ExternalUserID)
	}

	accountID := fmt.Sprintf("%d", req.AccountID)
	event := &model.MessageEvent{
		EventID:        req.MsgID,
		Channel:        model.ChannelWeCom,
		SenderID:       req.ExternalUserID,
		SenderName:     req.Name,
		SenderType:     "customer",
		ReceiverID:     accountID,
		ConversationID: req.ConversationID,
		MsgType:        InboundHubMsgType(req.MsgType),
		Content:        req.Content,
		MediaURL:       req.MediaURL,
		IsGroup:        req.IsGroup,
		GroupID:        req.GroupID,
		Timestamp:      req.ReceivedAt,
		Extra: map[string]any{
			"account_id": accountID,
		},
	}
	if s.ingress == nil {
		s.ingress = NewInboxIngressService()
		s.ingress.SetInboxService(s.inbox)
	}
	result, err := s.ingress.HandleIngressMessage(ctx, event)
	if err != nil {
		return nil, nil, fmt.Errorf("wecom ingress: %w", err)
	}
	if result == nil || !result.Accepted || result.Duplicate {
		var hubMsg *model.MessageHub
		if s.hubRepo != nil {
			if msg, findErr := s.hubRepo.GetByPlatformAccountMsgID(ctx, "wecom", accountID, req.MsgID); findErr == nil {
				hubMsg = msg
			}
		}
		var conv *model.InboxConversation
		if hubMsg != nil && hubMsg.ConversationID != "" && s.inbox != nil && s.inbox.inboxRepo != nil {
			conv, _ = s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, "wecom", accountID, req.ExternalUserID)
		}
		return hubMsg, conv, nil
	}

	_ = s.healthSvc.ConsumeQuota(ctx, req.AccountID, 0)

	var hubMsg *model.MessageHub
	if s.hubRepo != nil {
		if msg, findErr := s.hubRepo.GetByPlatformAccountMsgID(ctx, "wecom", accountID, req.MsgID); findErr == nil {
			hubMsg = msg
		}
	}
	var conv *model.InboxConversation
	if s.inbox != nil && s.inbox.inboxRepo != nil {
		conv, _ = s.inbox.inboxRepo.FindByPlatformAccountCustomer(ctx, "wecom", accountID, req.ExternalUserID)
	}
	return hubMsg, conv, nil
}

// WeComSendRequest 发送消息请求
type WeComSendRequest struct {
	AccountID      uint   `json:"account_id"`
	ExternalUserID string `json:"external_user_id"`
	MsgType        string `json:"msg_type"`
	Content        string `json:"content"`
	MediaID        string `json:"media_id"`
	IsAIReply      bool   `json:"is_ai_reply"`
	AIAgent        string `json:"ai_agent"`
}

// SendMessage 通过消息中台发送并写入收件箱
func (s *WeComIntegrationService) SendMessage(ctx context.Context, req *WeComSendRequest) (*model.MessageHub, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("db is nil")
	}
	if req.AccountID == 0 || req.ExternalUserID == "" {
		return nil, fmt.Errorf("account_id, external_user_id are required")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}

	// F-S105-02：配额/封禁校验的对象必须就是实际出站的账号。旧实现用
	// SelectHealthyAccount 选出的「最佳账号」做校验、却拿 req.AccountID 发送：
	// 只要租户里还有任意一个健康账号，已封禁/停用/超额的目标账号照样能发出去；
	// 反过来健康账号的额度也会被无关账号的耗尽状态挡住。
	acc, err := s.repo.GetByID(ctx, req.AccountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrWeComAccountNotFound
		}
		return nil, fmt.Errorf("load wecom account %d: %w", req.AccountID, err)
	}
	if acc == nil || acc.ID == 0 {
		return nil, ErrWeComAccountNotFound
	}
	if acc.Status != 1 || acc.LoginState == WeComLoginBanned {
		return nil, ErrWeComAccountBanned
	}
	if acc.DailyMsgUsed+1 > acc.DailyMsgQuota {
		return nil, ErrWeComQuotaExceeded
	}

	convID := fmt.Sprintf("wecom-%d-%s", req.AccountID, req.ExternalUserID)

	now := time.Now()
	// 这里不声明投递状态：本函数是「先落库、后发送」的形状，且发送段在 WECOM_DISABLE_OUTBOUND
	// 或缺 CorpID/CorpSecret 时整块跳过。落库即写 delivered 等于把没发出去的消息记成已送达。
	hubMsg, err := s.hub.Push(ctx, &PushMessageRequest{

		Platform:       "wecom",
		AccountID:      fmt.Sprintf("%d", req.AccountID),
		MsgID:          fmt.Sprintf("wecom-out-%s", uuid.NewString()),
		Direction:      "outbound",
		MsgType:        req.MsgType,
		SenderID:       fmt.Sprintf("%d", req.AccountID),
		ReceiverID:     req.ExternalUserID,
		Content:        req.Content,
		MediaURL:       req.MediaID,
		ConversationID: convID,
		IsAIReply:      req.IsAIReply,
		AIAgent:        req.AIAgent,
		SentAt:         &now,
	})
	if err != nil {
		return nil, fmt.Errorf("hub push: %w", err)
	}

	if _, err := s.inbox.UpsertFromHubMessage(ctx, hubMsg); err != nil {
		return hubMsg, fmt.Errorf("inbox upsert: %w", err)
	}

	disableOutbound := os.Getenv("WECOM_DISABLE_OUTBOUND") == "1" ||
		(os.Getenv("IS_TEST_MODE") == "1" && os.Getenv("WECOM_ALLOW_OUTBOUND") != "1")
	if !disableOutbound {
		if wa, err := s.repo.GetByID(ctx, req.AccountID); err == nil && wa != nil && wa.CorpID != "" && wa.CorpSecret != "" {
			if msgID, serr := s.wecom.SendMessage(ctx, wa, &WeComSendMessageRequest{
				ToUser:  req.ExternalUserID,
				MsgType: req.MsgType,
				Content: req.Content,
				MediaID: req.MediaID,
			}); serr != nil {
				// 双 %w：既保留上游原始错误链（errcode 原文/网络错误），
				// 又给控制器一个可判定的哨兵（D-42：上游失败回 502 而非 400）。
				return hubMsg, fmt.Errorf("%w: wecom outbound api: %w", ErrWeComUpstreamSend, serr)
			} else if msgID != "" {
				// 把企微平台 msgid 写入 hub 行 Extra，供 recallWeCom 撤回时读取。
				// 旧消息无此字段 → 撤回会返回 "wecom hub extra missing msgid"（预期行为）。
				// D-9（2026-10-24）：同步写 platform_msg_id 一等列（v3.82.0 回执合同）。
				if err := s.hub.UpdatePlatformMsgID(ctx, hubMsg.ID, msgID); err != nil {
					logger.Warnf("[WeCom] 回填 platform_msg_id 到 hub 行失败 hub_id=%d msgid=%s: %v", hubMsg.ID, msgID, err)
				}
				if err := s.hub.UpdateExtra(ctx, hubMsg.ID, map[string]any{"msgid": msgID}); err != nil {
					logger.Warnf("[WeCom] 回填 msgid 到 hub 行失败 hub_id=%d msgid=%s: %v", hubMsg.ID, msgID, err)
				}
			}
		}
	}

	_ = s.healthSvc.ConsumeQuota(ctx, req.AccountID, 1)

	return hubMsg, nil
}

// UpdateAccountStatus 更新账号状态（如：登录/掉线/封禁）
func (s *WeComIntegrationService) UpdateAccountStatus(ctx context.Context, accountID uint, loginState, risk string) error {
	if s.repo == nil {
		return nil
	}
	updates := map[string]any{
		"login_state":    loginState,
		"last_active_at": time.Now(),
	}
	if risk != "" {
		updates["risk_level"] = risk
	}
	if loginState == WeComLoginBanned {
		updates["risk_level"] = WeComRiskBanned
		updates["weight"] = 0
	} else if loginState == WeComLoginOffline {
		updates["weight"] = 50
	}
	return s.repo.UpdateFields(ctx, accountID, updates)
}

// AccountWithHealth 账号+健康度组合返回
type AccountWithHealth struct {
	Account *model.WeComAccount       `json:"account"`
	Health  *model.WeComAccountHealth `json:"health,omitempty"`
}

// ListAccountsWithHealth 列出账号并附带最新健康度
func (s *WeComIntegrationService) ListAccountsWithHealth(ctx context.Context) ([]AccountWithHealth, error) {
	if s.repo == nil {
		return nil, nil
	}
	accounts, err := s.repo.ListAllOrderByIDDesc(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountWithHealth, 0, len(accounts))
	for i := range accounts {
		health, _ := s.healthSvc.GetLatestHealth(ctx, accounts[i].ID)
		out = append(out, AccountWithHealth{
			Account: &accounts[i],
			Health:  health,
		})
	}
	return out, nil
}

// ReceiveCallbackRequest 企微回调请求（webhook 入口）
type ReceiveCallbackRequest struct {
	AccountID uint   `json:"account_id"`
	FromUser  string `json:"from_user"`
	FromName  string `json:"from_name"`
	MsgType   string `json:"msg_type"`
	Content   string `json:"content"`
	MsgID     string `json:"msg_id"`
	MediaID   string `json:"media_id"`
	ChatID    string `json:"chat_id"`
	ChatType  string `json:"chat_type"`
}

// ReceiveCallback 处理企微回调
func (s *WeComIntegrationService) ReceiveCallback(ctx context.Context, req *ReceiveCallbackRequest) (*model.MessageHub, *model.InboxConversation, error) {
	convID := req.ChatID
	if convID == "" {
		convID = fmt.Sprintf("wecom-%d-%s", req.AccountID, req.FromUser)
	}
	ingestReq := &IngestRequest{

		AccountID:      req.AccountID,
		ExternalUserID: req.FromUser,
		Name:           req.FromName,
		MsgType:        req.MsgType,
		Content:        req.Content,
		MediaURL:       req.MediaID,
		MsgID:          req.MsgID,
		ConversationID: convID,
		IsGroup:        strings.EqualFold(req.ChatType, "group"),
		GroupID:        req.ChatID,
		ReceivedAt:     time.Now(),
	}
	return s.IngestMessage(ctx, ingestReq)
}
