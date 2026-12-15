package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var ErrWeComUpstreamSend = errors.New("wecom upstream send failed")

type WeComIntegrationService struct {
	repo      *repository.WeComAccountRepository
	hub       *MessageHubService
	inbox     *InboxService
	healthSvc *WeComAccountHealthService
	wecom     *WeComService
	ingress   *InboxIngressService
	hubRepo   *repository.MessageHubRepository
}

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

type WeComSendRequest struct {
	AccountID      uint   `json:"account_id"`
	ExternalUserID string `json:"external_user_id"`
	MsgType        string `json:"msg_type"`
	Content        string `json:"content"`
	MediaID        string `json:"media_id"`
	IsAIReply      bool   `json:"is_ai_reply"`
	AIAgent        string `json:"ai_agent"`
}

func (s *WeComIntegrationService) SendMessage(ctx context.Context, req *WeComSendRequest) (*model.MessageHub, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("db is nil")
	}
	if req == nil || req.AccountID == 0 || req.ExternalUserID == "" {
		return nil, fmt.Errorf("account_id, external_user_id are required")
	}
	if req.MsgType == "" {
		req.MsgType = "text"
	}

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

	if req.IsAIReply || weComOutboundDisabled() || acc.AgentID <= 0 || acc.CorpID == "" || acc.AgentSecret == "" && acc.CorpSecret == "" {
		return nil, ErrWeComConfiguration
	}
	reserved, err := s.repo.ConsumeQuotaAtomic(ctx, acc.ID, 1)
	if err != nil {
		return nil, err
	}
	if !reserved {
		return nil, ErrWeComQuotaExceeded
	}
	convID := fmt.Sprintf("wecom-%d-%s", req.AccountID, req.ExternalUserID)
	correlationID := "wecom-out-" + uuid.NewString()
	hubMsg, err := s.hub.Push(ctx, &PushMessageRequest{
		Platform:       "wecom",
		AccountID:      fmt.Sprintf("%d", req.AccountID),
		MsgID:          correlationID,
		Extra:          model.JSONMap{"correlation_id": correlationID},
		Status:         OutboundStatusPending,
		Direction:      "outbound",
		MsgType:        req.MsgType,
		SenderID:       fmt.Sprintf("%d", req.AccountID),
		ReceiverID:     req.ExternalUserID,
		Content:        req.Content,
		MediaURL:       req.MediaID,
		ConversationID: convID,
	})
	if err != nil {
		settlementCtx, cancel := weComSettlementContext(ctx)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("hub push: %w", err), s.repo.ReleaseApplicationQuota(settlementCtx, acc.ID))
	}
	msgID, sendErr := s.wecom.SendMessage(ctx, acc, &WeComSendMessageRequest{
		ToUser: req.ExternalUserID, MsgType: req.MsgType, Content: req.Content, MediaID: req.MediaID,
	})
	result := &OutboundResult{Sent: sendErr == nil, PlatformMsgID: msgID, Unknown: errors.Is(sendErr, errWeComReceiptUnknown)}
	settlementCtx, cancel := weComSettlementContext(ctx)
	defer cancel()
	if sendErr != nil && !result.Unknown {
		sendErr = errors.Join(sendErr, s.repo.ReleaseApplicationQuota(settlementCtx, acc.ID))
	}
	settled, err := newOutboundLifecycle(s.hubRepo).Settle(settlementCtx, hubMsg, result, sendErr)
	if sendErr != nil {
		return settled, errors.Join(ErrWeComUpstreamSend, sendErr, err)
	}
	if err != nil {
		return hubMsg, err
	}
	_, err = s.inbox.UpsertFromHubMessage(settlementCtx, settled)
	return settled, err
}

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

type AccountWithHealth struct {
	Account *model.WeComAccount       `json:"account"`
	Health  *model.WeComAccountHealth `json:"health,omitempty"`
	// ChannelAccountID / IdentifyCode 是这枚企微应用对应的运营身份与回调凭证。
	// 前端用它拼「回调地址?identify_code=」，否则贴到企微后台的地址回调必 401。
	ChannelAccountID uint   `json:"channel_account_id,omitempty"`
	IdentifyCode     string `json:"identify_code,omitempty"`
}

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
		channelAccountID, identifyCode := NewPlatformAccountLinker().IdentityFor(ctx, accounts[i].TenantID, "wecom", accounts[i].ID)
		out = append(out, AccountWithHealth{
			Account:          &accounts[i],
			Health:           health,
			ChannelAccountID: channelAccountID,
			IdentifyCode:     identifyCode,
		})
	}
	return out, nil
}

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
