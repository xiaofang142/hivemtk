package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/security"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/websocket"
)

func webChatReplyTimeout() time.Duration {
	const defaultTimeout = 90 * time.Second
	raw := strings.TrimSpace(os.Getenv("WEB_CHAT_AI_TIMEOUT_SECONDS"))
	if raw == "" {
		return defaultTimeout
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 30 || n > 300 {
		return defaultTimeout
	}
	return time.Duration(n) * time.Second
}

type VisitorChatService struct {
	channelSvc      *ChatChannelService
	orchestrator    *SmartCSOrchestrator
	sessionSvc      *CustomerSessionService
	sessionRepo     *repository.CustomerSessionRepository
	messageRepo     *repository.SessionMessageRepository
	customerRepo    repository.CustomerRepository
	agentStatusRepo *repository.AgentStatusRepository
	agentBindingSvc *ChannelAgentBindingService
	inboxConvRepo   *repository.InboxConversationRepository
	leadMiningSvc   *Service
	ingressHandler  func(context.Context, *model.MessageEvent) error
	ingressOutbox   VisitorIngressOutboxRecorder
}

func NewVisitorChatService(channelSvc *ChatChannelService, orchestrator *SmartCSOrchestrator, agentBindingSvc *ChannelAgentBindingService) *VisitorChatService {
	return &VisitorChatService{
		channelSvc:      channelSvc,
		orchestrator:    orchestrator,
		sessionSvc:      NewCustomerSessionService(),
		sessionRepo:     repository.NewCustomerSessionRepository(),
		messageRepo:     repository.NewSessionMessageRepository(),
		customerRepo:    repository.NewCustomerRepository(),
		agentStatusRepo: repository.NewAgentStatusRepository(),
		agentBindingSvc: agentBindingSvc,
		inboxConvRepo:   repository.NewInboxConversationRepository(),
	}
}

func (s *VisitorChatService) ensureVisitorCustomer(ctx context.Context, session *model.CustomerSession, tz string) error {
	if s.customerRepo == nil || session == nil || session.UserID == "" {
		return nil
	}
	now := time.Now()
	candidate := &model.Customer{
		TenantID:             session.TenantID,
		Name:                 session.UserName,
		Phone:                session.UserPhone,
		Email:                session.UserEmail,
		SourceChannel:        string(model.PlatformWebEmbed),
		SourceAccountID:      session.AccountID,
		SourceConversationID: session.SessionID,
		Tags:                 "[\"web_visitor\"]",
		ChurnRisk:            "low",
		CustomAttributes:     visitorTimezoneAttrs("", tz),
		FirstTouchAt:         &now,
		LastTouchAt:          &now,
	}
	customer, created, err := resolveWebVisitorCustomer(ctx, s.customerRepo, candidate, session.UserID, 0)
	if err != nil {
		return fmt.Errorf("建档失败: %w", err)
	}
	if created {
		NotifyCustomerCreated(ctx, customer)
	} else if err := s.enrichVisitorCustomer(ctx, customer, session, tz); err != nil {
		return err
	}
	if session.ID != 0 && s.sessionRepo != nil {
		history, err := s.sessionRepo.GetByUserID(ctx, session.UserID)
		if err != nil {
			return err
		}
		for _, previous := range history {
			if previous.GroupCode != session.GroupCode || previous.AccountID != session.AccountID || previous.OneID != "" {
				continue
			}
			if err := s.sessionRepo.UpdateFields(ctx, previous.ID, map[string]any{"one_id": customer.UnifiedID}); err != nil {
				return err
			}
			previous.OneID = customer.UnifiedID
		}
		session.OneID = customer.UnifiedID
	}
	return nil
}

func (s *VisitorChatService) enrichVisitorCustomer(ctx context.Context, cust *model.Customer, session *model.CustomerSession, tz string) error {
	if cust == nil || session == nil {
		return nil
	}
	if cust.Name == "" && session.UserName != "" {
		cust.Name = session.UserName
	}
	if cust.Phone == "" && session.UserPhone != "" {
		cust.Phone = session.UserPhone
	}
	if cust.Email == "" && session.UserEmail != "" {
		cust.Email = session.UserEmail
	}
	if cust.SourceChannel == "" {
		cust.SourceChannel = string(model.PlatformWebEmbed)
	}
	if cust.SourceAccountID == "" {
		cust.SourceAccountID = session.AccountID
	}
	if cust.SourceConversationID == "" {
		cust.SourceConversationID = session.SessionID
	}
	now := time.Now()
	if cust.FirstTouchAt == nil {
		cust.FirstTouchAt = &now
	}
	cust.LastTouchAt = &now
	if merged := visitorTimezoneAttrs(cust.CustomAttributes, tz); merged != cust.CustomAttributes {
		cust.CustomAttributes = merged
	}
	return s.customerRepo.Update(ctx, cust)
}

func visitorTimezoneAttrs(existing, tz string) string {
	if strings.TrimSpace(tz) == "" {
		if strings.TrimSpace(existing) == "" {
			return "{}"
		}
		return existing
	}
	attrs := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		_ = json.Unmarshal([]byte(existing), &attrs)
	}
	if _, dup := attrs["timezone"]; dup {
		return existing
	}
	attrs["timezone"] = strings.TrimSpace(tz)
	out, err := json.Marshal(attrs)
	if err != nil {
		return existing
	}
	return string(out)
}

func (s *VisitorChatService) SetOrchestrator(ctx context.Context, o *SmartCSOrchestrator) {
	s.orchestrator = o
}

func (s *VisitorChatService) SetLeadMining(svc *Service) {
	s.leadMiningSvc = svc
}

func (s *VisitorChatService) SetIngressHandler(fn func(context.Context, *model.MessageEvent) error) {
	s.ingressHandler = fn
}

func (s *VisitorChatService) SetIngressOutbox(store VisitorIngressOutboxRecorder) {
	s.ingressOutbox = store
}

func (s *VisitorChatService) reportToMessageBus(ctx context.Context, req *VisitorSendMessageRequest, session *model.CustomerSession, userMsg *model.SessionMessage, contentType model.MessageType) bool {
	if s.ingressHandler == nil {
		return false
	}
	event := &model.MessageEvent{
		EventID:        fmt.Sprintf("visitor:%s:%d", session.SessionID, userMsg.ID),
		SessionID:      session.SessionID,
		GroupCode:      string(model.PlatformWebEmbed),
		SenderID:       req.VisitorID,
		SenderName:     session.UserName,
		SenderType:     "user",
		ReceiverID:     session.AccountID,
		MsgType:        string(contentType),
		Content:        req.Content,
		MediaURL:       req.MediaURL,
		ConversationID: session.SessionID,
		Extra: map[string]any{
			"account_id":        session.AccountID,
			"account_namespace": AccountNamespaceChannel,
		},
		Timestamp: userMsg.CreatedAt,
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}
	outboxed := false
	if s.ingressOutbox != nil {
		if err := s.ingressOutbox.Enqueue(ctx, event, visitorIngressOutboxMaxAttempts, time.Now().Add(visitorIngressOutboxInitialDelay)); err != nil {
			logger.Errorf("[Visitor] 入站重试入队失败 session=%s event=%s: %v", session.SessionID, event.EventID, err)
		} else {
			outboxed = true
		}
	}
	if err := s.ingressHandler(WithChannelOwnedAITrigger(ctx), event); err != nil {
		logger.Warnf("[Visitor] 入站归一到消息总线失败 session=%s event=%s outboxed=%v: %v", session.SessionID, event.EventID, outboxed, err)
		return outboxed
	}
	if outboxed {
		if err := s.ingressOutbox.MarkDeliveredByEventID(ctx, event.EventID, time.Now()); err != nil {
			logger.Warnf("[Visitor] 入站重试行结算失败 session=%s event=%s: %v", session.SessionID, event.EventID, err)
		}
	}
	return false
}

type VisitorOpenSessionRequest struct {
	ChannelID    string `json:"channel_id"`
	VisitorID    string `json:"visitor_id"`
	VisitorName  string `json:"visitor_name"`
	VisitorPhone string `json:"visitor_phone"`
	VisitorEmail string `json:"visitor_email"`
	VisitorMeta  string `json:"visitor_meta"`
	Resume       bool   `json:"resume"`
}

type VisitorOpenSessionResult struct {
	Session        *model.CustomerSession `json:"session"`
	IsNewSession   bool                   `json:"is_new_session"`
	OnlineAgentNum int                    `json:"online_agent_num"`
	WelcomeMessage string                 `json:"welcome_message"`
	VisitorToken   string                 `json:"visitor_token,omitempty"`
}

func visitorTokenSecret() []byte {
	if cfg := config.GetAppConfig(); cfg.Security.VisitorTokenSecret != "" {
		return []byte(cfg.Security.VisitorTokenSecret)
	}

	return nil
}

func GenerateVisitorToken(channelID, visitorID, sessionID string) (string, error) {
	return security.GenerateVisitorToken(string(visitorTokenSecret()), channelID, visitorID, sessionID, 0)
}

func ValidateVisitorToken(token, channelID, visitorID, sessionID string) error {
	return security.ValidateVisitorToken(string(visitorTokenSecret()), token, channelID, visitorID, sessionID)
}

func (s *VisitorChatService) visitorAccountKey(ctx context.Context, channel *model.ChatChannel) (string, error) {
	if channel == nil {
		return "", errors.New("渠道为空，无法确定账号")
	}
	if channel.LinkedAccountID != nil && *channel.LinkedAccountID != 0 {
		return strconv.FormatUint(uint64(*channel.LinkedAccountID), 10), nil
	}
	return "", fmt.Errorf(
		"渠道 %s 未关联渠道账号（linked_account_id 为空）：请执行迁移 108 或重建该渠道",
		channel.ChannelID,
	)
}

func (s *VisitorChatService) resolveChannel(ctx context.Context, channelRef string) (*model.ChatChannel, error) {
	readCtx := ChannelReadScope(ctx)
	ref := strings.TrimSpace(channelRef)
	if ref == "" {
		return nil, fmt.Errorf("缺少渠道标识：识别码未解析出渠道账号")
	}
	channel, err := s.channelSvc.GetByChannelID(readCtx, ref)
	if err != nil {
		return nil, fmt.Errorf("渠道不存在: %s", ref)
	}
	return channel, nil
}

func (s *VisitorChatService) OpenSession(ctx context.Context, req *VisitorOpenSessionRequest) (*VisitorOpenSessionResult, error) {
	if req == nil {
		return nil, errors.New("请求不能为空")
	}
	if strings.TrimSpace(req.ChannelID) == "" || strings.TrimSpace(req.VisitorID) == "" {
		return nil, errors.New("channel_id 和 visitor_id 必填")
	}

	channel, err := s.resolveChannel(ctx, req.ChannelID)
	if err != nil {
		return nil, err
	}
	if !ChatChannelIsActive(channel) {
		return nil, errors.New("渠道已禁用")
	}

	accountID, err := s.visitorAccountKey(ctx, channel)
	if err != nil {
		return nil, err
	}

	if banned, berr := s.sessionSvc.IsUserBlacklisted(ctx, req.VisitorID, model.PlatformWebEmbed); berr != nil {
		return nil, fmt.Errorf("黑名单校验失败: %w", berr)
	} else if banned {
		return nil, errors.New("该访客已被加入黑名单，无法创建会话")
	}

	if req.Resume {
		existing, err := s.sessionRepo.GetLatestActiveByPlatformAccountUser(ctx,
			string(model.PlatformWebEmbed), accountID, req.VisitorID,
			[]model.SessionStatus{model.SessionStatusResolved, model.SessionStatusClosed},
		)
		if err == nil && existing != nil {
			online, _ := s.countOnlineAgents(ctx)

			token, terr := GenerateVisitorToken(strings.TrimSpace(req.ChannelID), req.VisitorID, existing.SessionID)
			if terr != nil {
				return nil, fmt.Errorf("生成 visitor_token 失败: %w", terr)
			}
			return &VisitorOpenSessionResult{
				Session:        existing,
				IsNewSession:   false,
				OnlineAgentNum: online,
				WelcomeMessage: channel.WelcomeMessage,
				VisitorToken:   token,
			}, nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("查询历史会话失败: %w", err)
		}
	}

	sessionTags := []string{"web_visitor"}
	if meta := strings.TrimSpace(req.VisitorMeta); meta != "" {
		var mv map[string]string
		if err := json.Unmarshal([]byte(meta), &mv); err == nil {
			if src := strings.TrimSpace(mv["source"]); src != "" {
				sessionTags = append(sessionTags, "source:"+src)
			}
			if cid := strings.TrimSpace(mv["card_id"]); cid != "" {
				sessionTags = append(sessionTags, "card_id:"+cid)
			}
		}
	}
	tagsJSON, _ := json.Marshal(sessionTags)
	session := &model.CustomerSession{
		SessionID:   generateSessionID(),
		GroupCode:   "web",
		AccountID:   accountID,
		UserID:      req.VisitorID,
		UserName:    defaultIfEmpty(req.VisitorName, "访客"),
		UserPhone:   req.VisitorPhone,
		UserEmail:   req.VisitorEmail,
		Status:      model.SessionStatusPending,
		HandlerType: model.HandlerTypeAI,
		Priority:    0,
		Tags:        string(tagsJSON),
	}
	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, fmt.Errorf("创建会话失败: %w", err)
	}

	_ = s.channelSvc.IncrementVisitorCount(ctx, channel.ChannelID)
	_ = s.channelSvc.IncrementSessionCount(ctx, channel.ChannelID)

	online, _ := s.countOnlineAgents(ctx)
	if online > 0 {
		_ = websocket.BroadcastToAgents(ctx, websocket.TypeNewSession, map[string]any{
			"session": session,
			"channel": map[string]any{
				"channel_id":   channel.ChannelID,
				"channel_name": channel.ChannelName,
			},
		})
	}

	_ = session

	token, err := GenerateVisitorToken(strings.TrimSpace(req.ChannelID), req.VisitorID, session.SessionID)
	if err != nil {

		return nil, fmt.Errorf("生成 visitor_token 失败: %w", err)
	}
	return &VisitorOpenSessionResult{
		Session:        session,
		IsNewSession:   true,
		OnlineAgentNum: online,
		WelcomeMessage: channel.WelcomeMessage,
		VisitorToken:   token,
	}, nil
}

var ErrVisitorSessionNotOwned = errors.New("会话不存在或无权访问")

func (s *VisitorChatService) GetSessionByVisitorSessionID(ctx context.Context, channelID, visitorID, sessionID string) (*model.CustomerSession, error) {
	channel, err := s.resolveChannel(ctx, channelID)
	if err != nil {
		return nil, ErrVisitorSessionNotOwned
	}
	accountID, err := s.visitorAccountKey(ctx, channel)
	if err != nil {
		return nil, err
	}
	session, err := s.sessionRepo.GetBySessionIDPlatformAccountUser(ctx,
		sessionID, string(model.PlatformWebEmbed), accountID, visitorID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrVisitorSessionNotOwned
		}
		return nil, err
	}
	return session, nil
}

func (s *VisitorChatService) ExchangeVisitorToken(ctx context.Context, channelID, visitorID, sessionID string) (string, error) {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return "", err
	}
	token, err := GenerateVisitorToken(channelID, visitorID, session.SessionID)
	if err != nil {
		return "", fmt.Errorf("生成 visitor_token 失败: %w", err)
	}
	return token, nil
}

type VisitorSendMessageRequest struct {
	ChannelID   string `json:"channel_id" binding:"required"`
	VisitorID   string `json:"visitor_id" binding:"required"`
	SessionID   string `json:"session_id" binding:"required"`
	Content     string `json:"content" binding:"required"`
	ContentType string `json:"content_type"`
	MediaURL    string `json:"media_url"`
	MediaType   string `json:"media_type"`
	MediaName   string `json:"media_name"`
	MediaSize   int64  `json:"media_size"`
	Timezone    string `json:"timezone,omitempty"`
}

type VisitorSendMessageResult struct {
	UserMessage     *model.SessionMessage `json:"user_message"`
	AIReplied       bool                  `json:"ai_replied"`
	AIResponse      *model.SessionMessage `json:"ai_response,omitempty"`
	AICards         []model.RichCard      `json:"ai_cards,omitempty"`
	Transferred     bool                  `json:"transferred"`
	TransferReason  string                `json:"transfer_reason,omitempty"`
	Confidence      float64               `json:"confidence"`
	HandlerType     string                `json:"handler_type"`
	SuggestionID    uint                  `json:"suggestion_id,omitempty"`
	Citations       []dto.Citation        `json:"citations,omitempty"`
	DeliveryPending bool                  `json:"delivery_pending,omitempty"`
}

func (s *VisitorChatService) SendMessage(ctx context.Context, req *VisitorSendMessageRequest) (*VisitorSendMessageResult, error) {
	if req == nil {
		return nil, errors.New("请求不能为空")
	}
	if strings.TrimSpace(req.Content) == "" {
		return nil, errors.New("消息内容不能为空")
	}

	session, err := s.GetSessionByVisitorSessionID(ctx, req.ChannelID, req.VisitorID, req.SessionID)
	if err != nil {
		return nil, err
	}

	if !CustomerSessionCanSendMessage(session) {
		return nil, fmt.Errorf("会话状态 %s 不允许发送消息，请开启新会话", session.Status)
	}

	if err := validateVisitorMediaURL(ctx, req.MediaURL); err != nil {
		return nil, err
	}

	channel, err := s.resolveChannel(ctx, req.ChannelID)
	if err != nil {
		return nil, err
	}

	contentType := model.MessageTypeText
	if req.ContentType != "" {
		contentType = model.MessageType(req.ContentType)
	}
	if req.MediaURL != "" {
		switch req.MediaType {
		case "image":
			contentType = model.MessageTypeImage
		case "file":
			contentType = model.MessageTypeFile
		case "audio":
			contentType = model.MessageTypeAudio
		case "video":
			contentType = model.MessageTypeVideo
		}
	}
	userMsg := &model.SessionMessage{
		SessionID:   session.SessionID,
		Content:     req.Content,
		ContentType: contentType,
		MediaURL:    req.MediaURL,
		SenderType:  "user",
		SenderID:    req.VisitorID,
		SenderName:  session.UserName,
	}
	if err := s.messageRepo.Create(ctx, userMsg); err != nil {
		return nil, fmt.Errorf("保存访客消息失败: %w", err)
	}
	_ = s.sessionRepo.UpdateLastMessage(ctx, session.ID, req.Content, "user")

	if err := s.ensureVisitorCustomer(ctx, session, req.Timezone); err != nil {
		logger.Warnf("[Visitor] 访客建档失败（不影响消息发送）: %v", err)
	}

	deliveryPending := s.reportToMessageBus(ctx, req, session, userMsg, contentType)
	if s.ingressHandler == nil {
		s.syncToInbox(ctx, session, req.Content)
	}

	if s.ingressHandler == nil && s.leadMiningSvc != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
				}
			}()
			hub := &model.MessageHub{
				MsgID:          fmt.Sprintf("visitor:%s:%d", req.VisitorID, userMsg.ID),
				GroupCode:      string(model.PlatformWebEmbed),
				AccountID:      session.AccountID,
				Direction:      "inbound",
				Status:         "pending",
				MsgType:        string(contentType),
				SenderID:       req.VisitorID,
				SenderName:     session.UserName,
				ConversationID: session.SessionID,
				Content:        req.Content,
				MediaURL:       req.MediaURL,
				IsGroup:        false,
				SentAt:         time.Now(),
			}
			s.leadMiningSvc.Enqueue(hub)
		}()
	}

	if session.AgentID > 0 {
		_ = websocket.SendToAgent(ctx, websocket.TypeNewMessage, map[string]any{
			"session_id": session.SessionID,
			"message":    userMsg,
		}, session.AgentID)
	}

	if s.orchestrator == nil {
		return &VisitorSendMessageResult{
			UserMessage:     userMsg,
			HandlerType:     string(session.HandlerType),
			DeliveryPending: deliveryPending,
		}, nil
	}

	if shouldForceTransferByKeywords(req.Content) {
		if err := s.sessionSvc.AutoAssign(ctx, session.ID); err != nil {
			logger.Errorf("chat_visitor: AutoAssign 失败 session=%d: %v", session.ID, err)
			if uErr := s.sessionRepo.UpdateStatus(ctx, session.ID, model.SessionStatusWaiting); uErr != nil {
				logger.Errorf("chat_visitor: 转等待状态失败 session=%d: %v", session.ID, uErr)
			}
			if hErr := s.sessionRepo.UpdateHandlerType(ctx, session.ID, model.HandlerTypeHuman); hErr != nil {
				logger.Errorf("chat_visitor: 更新处理人类型失败 session=%d: %v", session.ID, hErr)
				return &VisitorSendMessageResult{
					UserMessage:     userMsg,
					AIReplied:       false,
					Transferred:     false,
					TransferReason:  "人工坐席暂不可用，AI 将继续为您服务",
					HandlerType:     string(session.HandlerType),
					DeliveryPending: deliveryPending,
				}, nil
			}
		}
		_ = websocket.BroadcastToAgents(ctx, websocket.TypeNewSession, map[string]any{
			"session":    session,
			"need_human": true,
			"reason":     "关键词命中自动转人工：" + req.Content,
		})
		sysMsg := &model.SessionMessage{
			SessionID:  session.SessionID,
			Content:    "【系统】访客请求人工客服，正在为您接入...",
			SenderType: "system",
			SenderID:   "system",
			SenderName: "系统",
		}
		_ = s.messageRepo.Create(ctx, sysMsg)
		return &VisitorSendMessageResult{
			UserMessage:     userMsg,
			AIReplied:       false,
			Transferred:     true,
			TransferReason:  "关键词命中自动转人工",
			HandlerType:     string(model.HandlerTypeHuman),
			DeliveryPending: deliveryPending,
		}, nil
	}

	defer func() {
	}()

	in := &IncomingContext{
		GroupCode:  "web",
		AccountID:  session.AccountID,
		SenderID:   req.VisitorID,
		SenderName: session.UserName,
		Content:    req.Content,
		MessageID:  strconv.FormatUint(uint64(userMsg.ID), 10),
		SessionID:  session.SessionID,
	}

	var agentCtxFromChannel *AgentContext
	if s.agentBindingSvc != nil {
		agentCtxFromChannel, _ = s.agentBindingSvc.LoadAgentForChannel(ctx, sourcechannel.Normalize(string(model.PlatformWebEmbed)), channel.ChannelID)
	}

	aiCtx, aiCancel := context.WithTimeout(ctx, webChatReplyTimeout())
	defer aiCancel()
	handleResult, err := s.orchestrator.HandleIncomingWithAgent(WithInboundCountedByCaller(aiCtx), in, agentCtxFromChannel)
	if err != nil {
		return &VisitorSendMessageResult{
			UserMessage:     userMsg,
			HandlerType:     string(model.HandlerTypeAI),
			DeliveryPending: deliveryPending,
		}, nil
	}

	result := &VisitorSendMessageResult{
		UserMessage:     userMsg,
		AIReplied:       handleResult.AIReplied,
		Confidence:      handleResult.Confidence,
		Transferred:     handleResult.Transferred,
		TransferReason:  handleResult.TransferReason,
		HandlerType:     string(handleResult.HandlerType),
		SuggestionID:    handleResult.SuggestionID,
		Citations:       handleResult.Citations,
		DeliveryPending: deliveryPending,
	}

	if handleResult.AIReplied && handleResult.Reply != "" {
		now := time.Now()
		existing, _ := s.messageRepo.FindRecentDuplicate(ctx, session.SessionID, "ai", "ai_assistant", handleResult.Reply, 5*time.Second)
		if existing != nil {
			_ = s.messageRepo.MarkDelivered(ctx, session.SessionID, []uint{existing.ID}, now)
			if len(handleResult.Citations) > 0 && existing.Citations == "[]" {
				if data, err := json.Marshal(handleResult.Citations); err == nil {
					_ = s.messageRepo.UpdateCitations(ctx, existing.ID, string(data))
					existing.Citations = string(data)
				}
			}
			result.AIResponse = existing
		} else {
			aiMsg := &model.SessionMessage{
				SessionID:    session.SessionID,
				Content:      handleResult.Reply,
				ContentType:  model.MessageTypeText,
				SenderType:   "ai",
				SenderID:     "ai_assistant",
				SenderName:   "智能助手",
				AIConfidence: handleResult.Confidence,
				AISource:     "rag",
				DeliveredAt:  &now,
			}
			if data, err := json.Marshal(handleResult.Citations); err == nil {
				aiMsg.Citations = string(data)
			} else {
				aiMsg.Citations = "[]"
			}
			_ = s.messageRepo.Create(ctx, aiMsg)
			_ = s.sessionRepo.IncrementAIReplyCount(ctx, session.ID)
			result.AIResponse = aiMsg
		}
		_ = s.sessionRepo.UpdateLastMessage(ctx, session.ID, handleResult.Reply, "ai")
		s.syncOutboundToInbox(ctx, session, handleResult.Reply, "ai")
	}

	if len(handleResult.Cards) > 0 {
		result.AICards = handleResult.Cards
		now := time.Now()
		for i := range handleResult.Cards {
			card := handleResult.Cards[i]
			cardData, err := model.MarshalRichCard(&card)
			if err != nil {
				logger.Warnf("[visitor] 卡片序列化失败，跳过: %v", err)
				continue
			}
			cardMsg := &model.SessionMessage{
				SessionID:    session.SessionID,
				Content:      card.Title,
				ContentType:  model.MessageTypeCard,
				SenderType:   "ai",
				SenderID:     "ai_assistant",
				SenderName:   "智能助手",
				AIConfidence: handleResult.Confidence,
				AISource:     "rag",
				CardData:     cardData,
				CardType:     card.Type,
				DeliveredAt:  &now,
			}
			_ = s.messageRepo.Create(ctx, cardMsg)
		}
	}

	if session.AgentID > 0 {
		_ = websocket.SendToAgent(ctx, websocket.TypeSessionUpdate, map[string]any{
			"session_id":   session.SessionID,
			"handler_type": handleResult.HandlerType,
			"transferred":  handleResult.Transferred,
		}, session.AgentID)
	}

	_ = time.Now
	return result, nil
}

func (s *VisitorChatService) syncToInbox(ctx context.Context, session *model.CustomerSession, content string) {
	if s.inboxConvRepo == nil {
		return
	}
	now := time.Now()
	in := repository.UpsertFromMessageInput{
		GroupCode:          string(model.PlatformWebEmbed),
		AccountID:          session.AccountID,
		CustomerID:         session.UserID,
		CustomerName:       session.UserName,
		ConversationID:     session.SessionID,
		LastMessagePreview: content,
		LastMessageAt:      now,
		LastMessageFrom:    "customer",
	}
	if err := s.inboxConvRepo.UpsertFromMessage(ctx, in); err != nil {
		logger.Warnf("[Visitor] upsert inbox conversation 失败 session=%s: %v", session.SessionID, err)
	}
}

func (s *VisitorChatService) syncOutboundToInbox(ctx context.Context, session *model.CustomerSession, content, from string) {
	if s.inboxConvRepo == nil || session == nil || strings.TrimSpace(content) == "" {
		return
	}
	conv, err := s.inboxConvRepo.FindByPlatformAccountCustomer(ctx, string(model.PlatformWebEmbed), session.AccountID, session.UserID)
	if err != nil || conv == nil {
		return
	}
	_ = s.inboxConvRepo.RecordOutbound(ctx, conv.ID, content, time.Now(), from)
}

func (s *VisitorChatService) GetMessages(ctx context.Context, channelID, visitorID, sessionID string, page, pageSize int) ([]*model.SessionMessage, int64, error) {
	if _, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID); err != nil {
		return nil, 0, err
	}
	return s.messageRepo.GetBySessionID(ctx, sessionID, page, pageSize)
}

func (s *VisitorChatService) GetMessagesAfterID(ctx context.Context, channelID, visitorID, sessionID string, afterID uint, limit int) ([]*model.SessionMessage, int64, error) {
	if _, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID); err != nil {
		return nil, 0, err
	}
	return s.messageRepo.GetBySessionIDAfterID(ctx, sessionID, afterID, limit)
}

func (s *VisitorChatService) GetLatestActiveSession(ctx context.Context, channelID, visitorID string) (*model.CustomerSession, error) {
	channel, err := s.resolveChannel(ctx, channelID)
	if err != nil {
		return nil, nil
	}
	accountID, err := s.visitorAccountKey(ctx, channel)
	if err != nil {
		return nil, err
	}
	session, err := s.sessionRepo.GetLatestActiveByPlatformAccountUser(ctx,
		string(model.PlatformWebEmbed), accountID, visitorID,
		[]model.SessionStatus{model.SessionStatusResolved, model.SessionStatusClosed},
	)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return session, nil
}

func (s *VisitorChatService) GetRecentClosedSessions(ctx context.Context, channelID, visitorID string, limit int) ([]*model.CustomerSession, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	channel, err := s.resolveChannel(ctx, channelID)
	if err != nil {
		return []*model.CustomerSession{}, nil
	}
	sevenDaysAgo := time.Now().AddDate(0, 0, -7)
	accountID, err := s.visitorAccountKey(ctx, channel)
	if err != nil {
		return nil, err
	}
	return s.sessionRepo.ListRecentClosedByPlatformAccountUser(ctx,
		string(model.PlatformWebEmbed), accountID, visitorID,
		[]model.SessionStatus{model.SessionStatusResolved, model.SessionStatusClosed},
		sevenDaysAgo, limit,
	)
}

func (s *VisitorChatService) GetOfflineMessages(ctx context.Context, channelID, visitorID, sessionID string) ([]*model.SessionMessage, error) {
	if _, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID); err != nil {
		return nil, err
	}
	return s.messageRepo.ListOfflineBySessionID(ctx, sessionID)
}

func (s *VisitorChatService) MarkMessagesDelivered(ctx context.Context, sessionID string, messageIDs []uint) error {
	if len(messageIDs) == 0 {
		return nil
	}
	now := time.Now()
	return s.messageRepo.MarkDelivered(ctx, sessionID, messageIDs, now)
}

func (s *VisitorChatService) RequestHumanTransfer(ctx context.Context, channelID, visitorID, sessionID, reason string) error {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return err
	}

	transferMsg := &model.SessionMessage{
		SessionID:  session.SessionID,
		Content:    "【访客请求转人工】" + defaultIfEmpty(reason, ""),
		SenderType: "user",
		SenderID:   visitorID,
		SenderName: session.UserName,
	}
	_ = s.messageRepo.Create(ctx, transferMsg)

	if err := s.sessionSvc.AutoAssign(ctx, session.ID); err != nil {
		_ = s.sessionRepo.UpdateStatus(ctx, session.ID, model.SessionStatusWaiting)
		_ = s.sessionRepo.UpdateHandlerType(ctx, session.ID, model.HandlerTypeHuman)
	}

	return nil
}

func (s *VisitorChatService) CloseSession(ctx context.Context, channelID, visitorID, sessionID string) error {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return err
	}
	return s.sessionSvc.UpdateSessionStatus(ctx, session.ID, model.SessionStatusClosed)
}

func (s *VisitorChatService) RateSession(ctx context.Context, channelID, visitorID, sessionID string, rating int, comment string) error {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return err
	}
	if rating < 1 || rating > 5 {
		return errors.New("评分必须在 1-5 之间")
	}
	if err := s.sessionSvc.RateSession(ctx, session.ID, rating, comment); err != nil {
		return err
	}

	csatRepo := repository.NewCSATSurveyRepository()
	if _, err := csatRepo.SubmitResponse(ctx, session.SessionID, rating, comment); err != nil {
		logger.Ctx(ctx).Info().
			Str("session_id", session.SessionID).
			Int("rating", rating).
			Msg("[VisitorChat] 无进行中的 CSAT 调查单，评分仅落 customer_sessions.rating")
	}
	return nil
}

func (s *VisitorChatService) countOnlineAgents(ctx context.Context) (int, error) {
	return s.agentStatusRepo.CountOnlineAgents(ctx)
}

func (s *VisitorChatService) CountAvailableAgents(ctx context.Context) (int, error) {
	return s.countOnlineAgents(ctx)
}

func shouldForceTransferByKeywords(content string) bool {
	return MatchTransferKeywords(content)
}

func validateVisitorMediaURL(ctx context.Context, mediaURL string) error {
	mediaURL = strings.TrimSpace(mediaURL)
	if mediaURL == "" {
		return nil
	}
	if strings.HasPrefix(mediaURL, "/files/") {
		return nil
	}

	u, err := url.Parse(mediaURL)
	if err != nil || u.Host == "" {
		return errors.New("media_url 格式无效")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("media_url 仅支持 http/https 链接")
	}

	allowed := map[string]bool{}
	if oc, err := repository.NewObsUploadConfigRepository().GetDefaultForUpload(ctx); err == nil && oc != nil {
		if d := strings.TrimSpace(oc.Domain); d != "" {
			allowed[strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://"), "/"))] = true
		}
	}
	for _, extra := range strings.Split(strings.TrimSpace(os.Getenv("CHAT_MEDIA_URL_EXTRA_HOSTS")), ",") {
		if e := strings.ToLower(strings.TrimSpace(extra)); e != "" {
			allowed[e] = true
		}
	}
	if allowed[strings.ToLower(u.Hostname())] {
		return nil
	}
	return errors.New("media_url 不在本实例允许的存储域内")
}
