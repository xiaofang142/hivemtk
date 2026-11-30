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
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/websocket"
)

// webChatReplyTimeout 访客链路等待 AI 回复的上限。
//
// 默认 90s：2026-11-29 全链路实测冷启动模型首次回复 76–93s，旧 60s 会在
// AI 已生成的情况下取消上下文，用户收到空回复（ai_replied=false）。
// 可用 WEB_CHAT_AI_TIMEOUT_SECONDS 覆盖；夹在 30–300s，避免 0/负数立即取消
// 或无限占用 HTTP 连接。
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

// VisitorChatService 访客端客服会话服务
//
// 职责：
//   - 接收访客（匿名）通过 Web Widget 发送的消息
//   - 查找/创建会话（基于 visitor_id + channel_id）
//   - 调用 SmartCSOrchestrator 走 RAG + AI 决策 + 人工接管
//   - 通过 WebSocket 推送 AI/坐席消息给访客
//   - 提供历史消息、关闭会话、评分等访客侧 API
//
// 与 SmartCSOrchestrator.HandleIncomingWithAgent 的关系：
//   - 薄包装：构造 IncomingContext，复用已有的 9 步编排
//   - 差异：Platform=WebEmbed / AccountID=channel_id / SenderID=visitor_id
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
	// ingressHandler 把网页客服入站归一进统一消息总线（G-02）。由 Router 注入
	// InboxIngressService.HandleIngressMessage；nil 时保持旧行为（无总线归一）。
	ingressHandler func(context.Context, *model.MessageEvent) error
}

// NewVisitorChatService 构造访客会话服务
// agentBindingSvc 可为 nil（测试/降级场景）：nil 时网页客服回退默认编排（与既有行为一致）
//
// 句柄由各 repository 构造器自取；测试场景下调用方先 db.SetTestDB(database) 换库。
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
	unifiedID := "visitor:" + session.AccountID + ":" + session.UserID
	if existing, _ := s.customerRepo.GetByUnifiedID(ctx, unifiedID); existing != nil {
		return s.enrichVisitorCustomer(ctx, existing, session, tz)
	}
	now := time.Now()
	cust := &model.Customer{
		UnifiedID:            unifiedID,
		Name:                 session.UserName,
		Phone:                session.UserPhone,
		Email:                session.UserEmail,
		SourceChannel:        string(model.PlatformWebEmbed),
		SourceAccountID:      session.AccountID,
		SourceConversationID: session.SessionID,
		Tags:                 "[\"web_visitor\"]",
		ChurnRisk:            "low",
		// J-12：访客浏览器自报时区进档案（触达静默窗口按客户时区判定的数据源）
		CustomAttributes: visitorTimezoneAttrs("", tz),
		FirstTouchAt:     &now,
		LastTouchAt:      &now,
	}
	if err := s.customerRepo.Create(ctx, cust); err != nil {
		if existing, _ := s.customerRepo.GetByUnifiedID(ctx, unifiedID); existing != nil {
			return s.enrichVisitorCustomer(ctx, existing, session, tz)
		}
		return fmt.Errorf("建档失败: %w", err)
	}
	NotifyCustomerCreated(ctx, cust)
	return nil
}

// enrichVisitorCustomer 老访客补档案：姓名/手机/邮箱/来源只补空值，不覆盖人工维护值；
// 时区只增不覆盖（以客户首次自报为准）。
func (s *VisitorChatService) enrichVisitorCustomer(ctx context.Context, cust *model.Customer, session *model.CustomerSession, tz string) error {
	if cust == nil || session == nil {
		return nil
	}
	changed := false
	if cust.Name == "" && session.UserName != "" {
		cust.Name = session.UserName
		changed = true
	}
	if cust.Phone == "" && session.UserPhone != "" {
		cust.Phone = session.UserPhone
		changed = true
	}
	if cust.Email == "" && session.UserEmail != "" {
		cust.Email = session.UserEmail
		changed = true
	}
	if cust.SourceChannel == "" {
		cust.SourceChannel = string(model.PlatformWebEmbed)
		changed = true
	}
	if cust.SourceAccountID == "" {
		cust.SourceAccountID = session.AccountID
		changed = true
	}
	if cust.SourceConversationID == "" {
		cust.SourceConversationID = session.SessionID
		changed = true
	}
	now := time.Now()
	if cust.FirstTouchAt == nil {
		cust.FirstTouchAt = &now
		changed = true
	}
	cust.LastTouchAt = &now
	changed = true
	if merged := visitorTimezoneAttrs(cust.CustomAttributes, tz); merged != cust.CustomAttributes {
		cust.CustomAttributes = merged
		changed = true
	}
	if !changed {
		return nil
	}
	return s.customerRepo.Update(ctx, cust)
}

// visitorTimezoneAttrs 把 IANA 时区名并入 custom_attributes jsonb（已有属性保留）。
// tz 为空：existing 为空则给 "{}"（保持列默认语义），否则原样返回。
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
		return existing // 只增不覆盖：以客户首次自报为准，避免会话抖动改写档案
	}
	attrs["timezone"] = strings.TrimSpace(tz)
	out, err := json.Marshal(attrs)
	if err != nil {
		return existing
	}
	return string(out)
}

// fillVisitorTimezone 老访客补时区（缺才写；写失败静默——时区是增益数据不是业务数据）。
func (s *VisitorChatService) fillVisitorTimezone(ctx context.Context, cust *model.Customer, tz string) {
	if strings.TrimSpace(tz) == "" || cust == nil {
		return
	}
	merged := visitorTimezoneAttrs(cust.CustomAttributes, tz)
	if merged == cust.CustomAttributes {
		return
	}
	cust.CustomAttributes = merged
	_ = s.customerRepo.Update(ctx, cust)
}

// SetOrchestrator 注入编排器（用于循环依赖解耦）
func (s *VisitorChatService) SetOrchestrator(ctx context.Context, o *SmartCSOrchestrator) {
	s.orchestrator = o
}

// SetLeadMining 注入线索发掘服务（用于循环依赖解耦）
func (s *VisitorChatService) SetLeadMining(svc *Service) {
	s.leadMiningSvc = svc
}

// SetIngressHandler 注入统一消息总线的入站归一入口（G-02）。
// 传入的实现必须自行保证幂等；网页客服侧用 WithChannelOwnedAITrigger 抑制
// 中台二次 AI（访客链路本身已有 orchestrator），只借用总线的门禁/落库/发掘能力。
func (s *VisitorChatService) SetIngressHandler(fn func(context.Context, *model.MessageEvent) error) {
	s.ingressHandler = fn
}

// reportToMessageBus 把访客消息归一到 message_hub（统一收件箱/门禁/线索发掘）。
// 失败只告警不阻断访客会话——网页客服的历史链路（session_messages + WS）仍然可用，
// 总线是增强层而不是单点故障。
func (s *VisitorChatService) reportToMessageBus(ctx context.Context, req *VisitorSendMessageRequest, session *model.CustomerSession, userMsg *model.SessionMessage, contentType model.MessageType) {
	if s.ingressHandler == nil {
		return
	}
	event := &model.MessageEvent{
		EventID:    fmt.Sprintf("visitor:%s:%d", session.SessionID, userMsg.ID),
		SessionID:  session.SessionID,
		Channel:    string(model.PlatformWebEmbed),
		SenderID:   req.VisitorID,
		SenderName: session.UserName,
		SenderType: "user", // 与同函数上方 SessionMessage 的取值一致（"user"）；
		// 不能写 "customer"：那是 sales_persona 的词表，中台链路判方向只认 self/agent，
		// 其余一律 inbound，写错会让访客消息在 persona 口径里被当成另一类主体。
		ReceiverID:     session.AccountID,
		MsgType:        string(contentType),
		Content:        req.Content,
		MediaURL:       req.MediaURL,
		ConversationID: session.SessionID,
		// 总线落库的 account_id 只认 Extra（persistMessageWithLeadEligibility 从
		// Extra["account_id"] 取值，缺省归一为 "default"）。不写就会与
		// syncToInbox 用渠道 UUID 建的行分裂成两行（2026-11-28 深审计实测）。
		//
		// account_namespace 显式声明 "channel"：session.AccountID 现在是
		// channel_accounts.id（十进制串）——与四条入站链路同一个账号主键。
		// 声明它能避免落到 shouldTriggerAIForUnifiedIngress 的 legacy 混合回落分支。
		Extra: map[string]any{
			"account_id":        session.AccountID,
			"account_namespace": AccountNamespaceChannel,
		},
		Timestamp: userMsg.CreatedAt,
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}
	// 只落总线、不触发中台 AI（访客链路自己调 orchestrator）。
	if err := s.ingressHandler(WithChannelOwnedAITrigger(ctx), event); err != nil {
		logger.Warnf("[Visitor] 入站归一到消息总线失败 session=%s event=%s: %v", session.SessionID, event.EventID, err)
	}
}

// VisitorOpenSessionRequest 访客打开会话请求
//
// 注意（私域部署修复）：ChannelID/VisitorID 不再用 binding:"required"。
// 原因：私域部署模式下，channel_id 由中间件 AppKeyResolve 从 X-Chat-Channel-Id header
// 或 X-Chat-App-Key 反查注入 ctx；visitor_id 从 X-Chat-Visitor-Id header 注入。
// controller 层 OpenSession 会在 binding 之后做软解析兜底，所以 binding 不能 required。
// 保留 json 字段以便兼容显式传 body 的调用方。
type VisitorOpenSessionRequest struct {
	ChannelID    string `json:"channel_id"`
	VisitorID    string `json:"visitor_id"`
	VisitorName  string `json:"visitor_name"`
	VisitorPhone string `json:"visitor_phone"`
	VisitorEmail string `json:"visitor_email"`
	VisitorMeta  string `json:"visitor_meta"`
	Resume       bool   `json:"resume"`
}

// VisitorOpenSessionResult 访客打开会话结果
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

// GenerateVisitorToken 为访客生成 HMAC-SHA256 签名 token（委托给 security 包）
func GenerateVisitorToken(channelID, visitorID, sessionID string) (string, error) {
	return security.GenerateVisitorToken(string(visitorTokenSecret()), channelID, visitorID, sessionID, 0)
}

// ValidateVisitorToken 验证 visitor token（委托给 security 包）
func ValidateVisitorToken(token, channelID, visitorID, sessionID string) error {
	return security.ValidateVisitorToken(string(visitorTokenSecret()), token, channelID, visitorID, sessionID)
}

// visitorAccountKey 返回 web_embed 会话应当使用的 account_id。
//
// 口径：channel_accounts.id（十进制串），**不是** chat_channels.channel_id（UUID）。
// 四条入站链路统一用识别码解析到 channel_accounts，会话侧必须用同一个主键，
// 否则同一条渠道在 message_hub 里会出现两种 account_id 口径。
//
// 缺失 linked_account_id 时返回错误而不回落 UUID：回落会让「迁移没跑」
// 伪装成「一切正常」，直到有人发现识别码解析不出会话归属。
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

// resolveChannel 把渠道引用解析成 chat_channels 行（展示配置：欢迎语、外观、白名单）。
//
// 身份已由 IdentifyCodeResolve 中间件确定（识别码 → 渠道账号）。本函数只负责
// 「拿到那行的展示配置」，**不再自己猜身份**：
//   - 不再回落 GetOrCreateDefaultChannel（"default" 渠道）
//   - 不再按 AppKey 反查
//   - 不再按卡片引用自动建渠道
//
// 这些兜底逻辑的共同问题：请求没带有效身份时，它们会**造一个**渠道出来，
// 让「配置漏了」表现成「悄悄用了默认渠道」。识别码体系下没有「无身份的请求」——
// 中间件已经 401 挡掉了，走到这里还解析不出就是真的配置有问题，应当报错。
func (s *VisitorChatService) resolveChannel(ctx context.Context, channelRef string) (*model.ChatChannel, error) {
	// 渠道行自带 tenant_id，是建立租户上下文的引导步骤；公开路由此刻可能还没有
	// 租户 ctx，才需要退到系统作用域去读。已绑定的 ctx 不许再退：default/{platform}_card
	// 这类每租户自动建的键在多租户下注定重复。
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

// OpenSession 打开（或续接）会话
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

	// 统一身份：web_embed 的账号主键是 channel_accounts.id（linked_account_id），
	// 不再是 chat_channels.id。
	//
	// 为什么必须切换：四条入站链路统一用「账号识别码 → channel_accounts」识别账号，
	// 若这里仍写 chat_channels.channel_id，同一条渠道的消息在 message_hub 里会
	// 出现两种 account_id 口径（访客链写 UUID、其他链写数字），既无法按账号聚合，
	// 也无法用识别码解析回同一个账号。
	//
	// 缺失即报错，不回落：迁移 108 已为存量行生成账号，缺失说明数据未迁移，
	// 静默回落会让「没迁移」表现成「一切正常」。
	accountID, err := s.visitorAccountKey(ctx, channel)
	if err != nil {
		return nil, err
	}

	// 黑名单守卫：与 CustomerSessionService.CreateSession 的 preCreateBlacklistGuard
	// 同一口径。被拉黑访客（含 resume 复活旧会话）不得获取新 visitor_token，
	// 否则黑名单形同虚设——拉黑只拦了管理端建会话路径，embed 端绕过。
	if banned, berr := s.sessionSvc.IsUserBlacklisted(ctx, req.VisitorID, model.PlatformWebEmbed); berr != nil {
		return nil, fmt.Errorf("黑名单校验失败: %w", berr)
	} else if banned {
		return nil, errors.New("该访客已被加入黑名单，无法创建会话")
	}

	if req.Resume {
		existing, err := s.sessionRepo.GetLatestActiveByPlatformAccountUser(ctx,
			model.PlatformWebEmbed, accountID, req.VisitorID,
			[]model.SessionStatus{model.SessionStatusResolved, model.SessionStatusClosed},
		)
		if err == nil && existing != nil {
			online, _ := s.countOnlineAgents(ctx)

			token, terr := GenerateVisitorToken(channel.ChannelID, req.VisitorID, existing.SessionID)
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
		Platform:    model.PlatformWebEmbed,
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

	token, err := GenerateVisitorToken(channel.ChannelID, req.VisitorID, session.SessionID)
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

// ErrVisitorSessionNotOwned 访客侧按 session_id 定位会话时的**归属拒绝**哨兵。
//
// 为什么是一个可判定的哨兵而不是就地 errors.New：控制器要把"这条会话不是你的"
// （403，访客该看到统一文案、不区分存在性）与"服务端自己没配好/库出错了"
// （500，不能伪装成权限问题）分开。合成一句 403 的代价是真机上一旦 HMAC 密钥缺失或
// 库抖动，访客读到的是"无权访问"，而前端对 403 是静默 catch ⇒ 界面看起来像坏了。
var ErrVisitorSessionNotOwned = errors.New("会话不存在或无权访问")

// GetSessionByVisitorSessionID 访客通过 session_id 获取会话（仅校验归属）
//
// channelID 入参既可能是 channel_id 也可能是 app_key
// （前端 embed 路由把 app_key 作为 path 透传）。这里把入参归一化为 channel_id 后再查。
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
		sessionID, model.PlatformWebEmbed, accountID, visitorID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrVisitorSessionNotOwned
		}
		return nil, err
	}
	return session, nil
}

// ExchangeVisitorToken 访客为**既有会话**换回一枚 visitor_token。
//
// 为什么需要：visitor_token 是签在 (channel, visitor, session) 三元组上的无状态 HMAC，
// 原先只有 OpenSession 会签发，而 OpenSession 只返回"最近活跃的那一条"。访客从
// `GET /sessions/recent-closed` 列表里点开任意一条历史会话时，前端手上仍然握着另一条
// 会话的 token，于是这条会话上的每一次会话级调用（历史消息、离线消息、关闭、评价）
// 都被 validateVisitorTokenOrAbort 挡成 403 —— 表现是"点开历史会话是空的、结束会话没反应"。
//
// 安全边界：归属校验完全复用 GetSessionByVisitorSessionID，即
// (platform=web_embed, account_id=归一化后的 channel_id, user_id=visitor_id) 三列全等；
// 换不到别人会话的 token。签名用的三元组与归属查询用的是**同一批**已校验值，
// 因此签出的 token 天然能通过后续校验。
func (s *VisitorChatService) ExchangeVisitorToken(ctx context.Context, channelID, visitorID, sessionID string) (string, error) {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return "", err
	}
	token, err := GenerateVisitorToken(session.AccountID, visitorID, session.SessionID)
	if err != nil {
		return "", fmt.Errorf("生成 visitor_token 失败: %w", err)
	}
	return token, nil
}

// VisitorSendMessageRequest 访客发送消息请求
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
	// Timezone J-12（选项③）：访客浏览器 IANA 时区名（前端
	// Intl.DateTimeFormat().resolvedOptions().timeZone 自报）。可选——缺省零行为
	// 变更；有值时写入客户档案 custom_attributes.timezone，供触达静默窗口按
	// 访客当地时区判定（写入点见 ensureVisitorCustomer）。
	Timezone string `json:"timezone,omitempty"`
}

// VisitorWsTicketRequest 访客 WS ticket 铸造请求（2026-11-15 审计 L7）。
// 三元组必须与随后 /api/ws/visitor 连接参数完全一致——ticket 铸造时按它们
// 绑定 visitor_token，连接时按它们核对，转用到他人会话即拒。
type VisitorWsTicketRequest struct {
	ChannelID    string `json:"channel_id" binding:"required"`
	VisitorID    string `json:"visitor_id" binding:"required"`
	SessionID    string `json:"session_id" binding:"required"`
	VisitorToken string `json:"visitor_token"`
}

// VisitorSendMessageResult 访客发送消息结果
type VisitorSendMessageResult struct {
	UserMessage    *model.SessionMessage `json:"user_message"`
	AIReplied      bool                  `json:"ai_replied"`
	AIResponse     *model.SessionMessage `json:"ai_response,omitempty"`
	AICards        []model.RichCard      `json:"ai_cards,omitempty"`
	Transferred    bool                  `json:"transferred"`
	TransferReason string                `json:"transfer_reason,omitempty"`
	Confidence     float64               `json:"confidence"`
	HandlerType    string                `json:"handler_type"`
	SuggestionID   uint                  `json:"suggestion_id,omitempty"`
	// Citations 答案引用溯源（T2）：本轮 AI 回答的引用（FAQ 卡/chunk 聚合），
	// omitempty 保证旧前端忽略未知字段。
	Citations []dto.Citation `json:"citations,omitempty"`
}

// SendMessage 访客发送消息（核心入口）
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

	// 会话状态守卫：resolved/closed 会话不允许访客继续追加消息（与坐席侧
	// CustomerSessionService.SendMessage 的领域判断保持同一口径），
	// 防止会话关闭后旧 session_id/token 仍可写入并意外触发 AI 回复。
	if !CustomerSessionCanSendMessage(session) {
		return nil, fmt.Errorf("会话状态 %s 不允许发送消息，请开启新会话", session.Status)
	}

	// media_url 白名单校验（2026-11-15 审计 M-2）：此前完全零校验，任意串（含
	// javascript:/data: 伪协议、外站钓鱼 URL）原样落库，坐席工作台/访客挂件按
	// media_type 渲染成图片/文件卡片点击即触发。口径：空值放行；相对路径只认
	// /files/ 前缀（本地存储交付形态）；绝对 URL 仅 http/https 且 host 必须命中
	// 本实例存储域（七牛配置域，env CHAT_MEDIA_URL_EXTRA_HOSTS 可扩展自建 CDN 域）。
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

	// G-02：统一消息总线归一。InboxIngress 内部会做门禁/去重/落 message_hub，
	// 并按线索发掘闸门 Enqueue；下面 legacy synthetic hub 仅在无 ingress 句柄时
	// 保留，避免同一条访客消息被发掘两次。
	s.reportToMessageBus(ctx, req, session, userMsg, contentType)
	// 有 ingress 时收件箱会话由总线的 UpsertFromHubMessage 维护；再调 syncToInbox
	// 会对同一条入站重复 +1（深审计实测 total=3/unread=2，实际只有 1 问 1 答）。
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
				Platform:       string(model.PlatformWebEmbed),
				AccountID:      req.ChannelID,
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
			UserMessage: userMsg,
			HandlerType: string(session.HandlerType),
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
				// 状态持久化失败时如实告知访客，AI 继续兜底，避免"已转人工"的假承诺
				return &VisitorSendMessageResult{
					UserMessage:    userMsg,
					AIReplied:      false,
					Transferred:    false,
					TransferReason: "人工坐席暂不可用，AI 将继续为您服务",
					HandlerType:    string(session.HandlerType),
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
			UserMessage:    userMsg,
			AIReplied:      false,
			Transferred:    true,
			TransferReason: "关键词命中自动转人工",
			HandlerType:    string(model.HandlerTypeHuman),
		}, nil
	}

	_ = websocket.SendToVisitor(websocket.TypeAITyping, map[string]any{"typing": true}, session.SessionID)
	defer func() {
		_ = websocket.SendToVisitor(websocket.TypeAITyping, map[string]any{"typing": false}, session.SessionID)
	}()

	// 账号键取会话自身携带的（写会话时已统一为 channel_accounts.id），
	// 不再重新解析渠道——重解析会让「会话属 A、本次请求解析出 B」时串号。
	in := &IncomingContext{
		Platform:   model.PlatformWebEmbed,
		AccountID:  session.AccountID,
		SenderID:   req.VisitorID,
		SenderName: session.UserName,
		Content:    req.Content,
		MessageID:  strconv.FormatUint(uint64(userMsg.ID), 10),
		SessionID:  session.SessionID,
	}

	var agentCtxFromChannel *AgentContext
	if s.agentBindingSvc != nil {
		agentCtxFromChannel, _ = s.agentBindingSvc.LoadAgentForChannel(ctx, NormalizeChannelType(string(model.PlatformWebEmbed)), channel.ChannelID)
	}

	aiCtx, aiCancel := context.WithTimeout(ctx, webChatReplyTimeout())
	defer aiCancel()
	// 访客链路自己负责会话计数与收件箱首行（上/下方），编排器不再重复 +1；
	// 其他渠道没有访客包装层，仍由编排器计数。
	handleResult, err := s.orchestrator.HandleIncomingWithAgent(WithInboundCountedByCaller(aiCtx), in, agentCtxFromChannel)
	if err != nil {
		return &VisitorSendMessageResult{
			UserMessage: userMsg,
			HandlerType: string(model.HandlerTypeAI),
		}, nil
	}

	result := &VisitorSendMessageResult{
		UserMessage:    userMsg,
		AIReplied:      handleResult.AIReplied,
		Confidence:     handleResult.Confidence,
		Transferred:    handleResult.Transferred,
		TransferReason: handleResult.TransferReason,
		HandlerType:    string(handleResult.HandlerType),
		SuggestionID:   handleResult.SuggestionID,
		Citations:      handleResult.Citations,
	}

	if handleResult.AIReplied && handleResult.Reply != "" {
		now := time.Now()
		existing, _ := s.messageRepo.FindRecentDuplicate(ctx, session.SessionID, "ai", "ai_assistant", handleResult.Reply, 5*time.Second)
		if existing != nil {
			_ = s.messageRepo.MarkDelivered(ctx, session.SessionID, []uint{existing.ID}, now)
			// T2：编排器 saveOutboundMessage 先落了 AI 行（不带引用），
			// 这里去重命中后补写引用快照，保证刷新/换端回看完整。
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
			// T2：引用快照落库（session_messages.citations），供刷新/换端回看
			// 与坐席端只读展示；空引用存 '[]'。
			if data, err := json.Marshal(handleResult.Citations); err == nil {
				aiMsg.Citations = string(data)
			} else {
				aiMsg.Citations = "[]"
			}
			_ = s.messageRepo.Create(ctx, aiMsg)
			_ = s.sessionRepo.IncrementAIReplyCount(ctx, session.ID)
			result.AIResponse = aiMsg
		}
		// 访客链路以 WithInboundCountedByCaller 告知编排器不要重复计数，
		// 因此 AI 回复的 last_message 在这里统一 +1（不论 AI 行由谁落库）。
		_ = s.sessionRepo.UpdateLastMessage(ctx, session.ID, handleResult.Reply, "ai")
		// 收件箱首行跟随出站回复；未读数不变、总数 +1。
		s.syncOutboundToInbox(ctx, session, handleResult.Reply, "ai")

		// T2：引用随回复完整落定后的尾帧下发（RAGFlow 式 reference 范式，
		// 复用 message 帧不新增 type，旧前端忽略未知字段）。
		if len(handleResult.Citations) > 0 {
			_ = websocket.SendToVisitor(websocket.TypeNewMessage, map[string]any{
				"session_id": session.SessionID,
				"message":    result.AIResponse,
				"citations":  handleResult.Citations,
			}, session.SessionID)
		}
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
	// 走统一入口 UpsertFromMessage（事务 + 行锁 + 完整字段集）：自建 InboxConversation
	// 只填 13 个字段，缺 SenderAvatar / LastMessageID / LastMessageSeq / LastActivityAt，
	// 且绕过行锁——syncToInbox 与 ingress 两条腿并发时 unread/total 会互相覆盖。
	now := time.Now()
	in := repository.UpsertFromMessageInput{
		Platform:           string(model.PlatformWebEmbed),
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

// syncOutboundToInbox 把 AI/人工出站写回收件箱首行，保证工作台最后一条消息与
// 会话内一致；只加总数、不加未读。失败静默（收件箱是展示层，不阻断消息发送）。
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

// GetMessages 访客获取历史消息
func (s *VisitorChatService) GetMessages(ctx context.Context, channelID, visitorID, sessionID string, page, pageSize int) ([]*model.SessionMessage, int64, error) {
	if _, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID); err != nil {
		return nil, 0, err
	}
	return s.messageRepo.GetBySessionID(ctx, sessionID, page, pageSize)
}

// GetLatestActiveSession 获取访客最近一次未结束会话（用于离线消息续接）
//
// channelID 入参既可能是 channel_id 也可能是 app_key，
// 这里统一通过 resolveChannel 归一化为 channel_id 后再查询。
func (s *VisitorChatService) GetLatestActiveSession(ctx context.Context, channelID, visitorID string) (*model.CustomerSession, error) {
	channel, err := s.resolveChannel(ctx, channelID)
	if err != nil {
		return nil, nil
	}
	session, err := s.sessionRepo.GetLatestActiveByPlatformAccountUser(ctx,
		model.PlatformWebEmbed, channel.ChannelID, visitorID,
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

// GetRecentClosedSessions 获取访客最近 7 天已结束会话（离线消息列表）
//
// channelID 入参既可能是 channel_id 也可能是 app_key。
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
		model.PlatformWebEmbed, accountID, visitorID,
		[]model.SessionStatus{model.SessionStatusResolved, model.SessionStatusClosed},
		sevenDaysAgo, limit,
	)
}

// GetOfflineMessages 拉取访客离线期间未投递的坐席/AI 回复消息
//
// 离线消息定义：sender_type IN ('ai', 'agent') AND delivered_at IS NULL
// 用户自己发的消息不算"离线消息"（用户自己当然知道）
//
// 调用方应在拉取后调用 MarkMessagesDelivered 标记为已投递，避免重复拉取。
func (s *VisitorChatService) GetOfflineMessages(ctx context.Context, channelID, visitorID, sessionID string) ([]*model.SessionMessage, error) {
	if _, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID); err != nil {
		return nil, err
	}
	return s.messageRepo.ListOfflineBySessionID(ctx, sessionID)
}

// MarkMessagesDelivered 批量标记消息已投递（WebSocket 拉到离线消息后调用）
func (s *VisitorChatService) MarkMessagesDelivered(ctx context.Context, sessionID string, messageIDs []uint) error {
	if len(messageIDs) == 0 {
		return nil
	}
	now := time.Now()
	return s.messageRepo.MarkDelivered(ctx, sessionID, messageIDs, now)
}

// RequestHumanTransfer 访客主动转人工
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
		_ = websocket.SendToVisitor(websocket.TypeMessage, map[string]any{
			"session_id": session.SessionID,
			"system_msg": "正在为您转接人工客服，请稍候...",
		}, session.SessionID)
	}

	return nil
}

// CloseSession 访客主动关闭会话
func (s *VisitorChatService) CloseSession(ctx context.Context, channelID, visitorID, sessionID string) error {
	session, err := s.GetSessionByVisitorSessionID(ctx, channelID, visitorID, sessionID)
	if err != nil {
		return err
	}
	return s.sessionSvc.UpdateSessionStatus(ctx, session.ID, model.SessionStatusClosed)
}

// RateSession 访客评分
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

	// 回流 CSAT 调查单：会话关闭时 SessionChainService.TriggerCSATOnClose 会自动
	// 创建 csat_surveys（status=sent），访客在 embed 窗口提交的评分需要同步写回该
	// 调查单（status→responded），否则管理端 CSAT 看板（只统计 csat_surveys）永远
	// 读不到 embed 访客评分，调查单停留在 sent 无人闭环。无调查单时静默跳过
	// （best-effort：访客可能直接评分而未走自动调查流程，此时 customer_sessions.rating
	// 已落地，不阻断）。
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

// CountAvailableAgents 公开方法：可用坐席数
func (s *VisitorChatService) CountAvailableAgents(ctx context.Context) (int, error) {
	return s.countOnlineAgents(ctx)
}

func shouldForceTransferByKeywords(content string) bool {
	return MatchTransferKeywords(content)
}

// validateVisitorMediaURL 访客消息 media_url 白名单校验（2026-11-15 审计 M-2）。
//
// 规则（见 SendMessage 调用点注释）：
//   - 空 ⇒ 放行（纯文本消息）；
//   - 以 "/files/" 开头的站内相对路径 ⇒ 放行（本地存储驱动签发的公开交付形态）；
//   - 其余按绝对 URL 解析：scheme 必须 http/https（堵 javascript:/data: 伪协议），
//     host 必须命中存储域白名单（七牛配置域 + env CHAT_MEDIA_URL_EXTRA_HOSTS
//     逗号分隔扩展，供自建 CDN/对象存储部署），大小写不敏感；
//   - 解析失败/host 为空 ⇒ 拒绝。错误文案面向访客可读，不含内部配置细节。
//
// 白名单而不是黑名单：媒体 URL 会进坐席工作台与访客挂件的 href/src，只有
// 「明确属于本实例存储域」才可放行；第三方图床不在默认白名单（需要时显式
// 加 env，由部署方承担外链风险）。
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
	// 域白名单唯一数据源改为租户级 obs_config 默认行（2026-11-17 SaaS 配置面改造 B1：
	// config.yaml storage.qiniu 节与 QINIU_* env 已退役，此处的 cfg.Storage 引用随之失效）。
	// ctx 必须是请求上下文：obs_config 走租户隔离回调读 ctx（on 模式下
	// Background 会绕过租户过滤/取错租户，2026-11-18 六审修复）。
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
