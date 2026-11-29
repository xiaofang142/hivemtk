package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/websocket"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CustomerSessionService 客服会话服务
type CustomerSessionService struct {
	sessionRepo   *repository.CustomerSessionRepository
	messageRepo   *repository.SessionMessageRepository
	agentRepo     *repository.AgentStatusRepository
	blacklistRepo *repository.UserBlacklistRepository
	// inboxConvRepo 收件箱会话镜像（BUG-11，2026-11-04）：agent 回复必须同步
	// 到 inbox 的 last_message_preview，否则会话列表永远停在最新入站消息。
	inboxConvRepo *repository.InboxConversationRepository
}

// CustomerSessionActiveTTL 客服会话活跃 TTL 的兜底值声明。
//
// 单一源：repository.DefaultSessionActiveTTL。调整需同步更新那边。
//
// 运行时不要读这个 const —— 读 repository.SessionActiveTTL()，它才带参数中心的当前值。
// 保留 const 是为了让「兜底值是多少」这件事在本文件里仍然一眼可见（原先就是直接读它，
// 现在改了会静默漂成 24h）。
const CustomerSessionActiveTTL = repository.DefaultSessionActiveTTL

const autoCloseStaleBatchSize = 500

// AutoCloseStaleSessions 自动关闭超过 TTL 的活跃会话
//
// 设计：
//   - 定时任务每小时跑一次（启动期由 system_init.go 注册）
//   - 单批最多 500 条；分批 UPDATE 避免长时间锁表
//   - 不返回 error（仅日志）；任务失败不阻塞下一次调度
//
// 行为：
//   - last_message_at 为空 → 用 created_at 作为活跃度判断依据（COALESCE）
//   - 只关闭「活跃」状态（pending/ai_handling/waiting/human_handling）
//   - 已 resolved/closed 的会话不会被重复关闭
func (s *CustomerSessionService) AutoCloseStaleSessions(ctx context.Context) (int64, error) {
	ttl := repository.SessionActiveTTL()
	total, err := s.sessionRepo.AutoCloseStaleSessions(ctx, ttl, autoCloseStaleBatchSize)
	if err != nil {
		return 0, err
	}
	if total > 0 {
		logger.Infof("auto-close stale sessions: closed %d (TTL=%s)", total, ttl)
	}
	return total, nil
}

// NewCustomerSessionService 创建客服会话服务实例
func NewCustomerSessionService() *CustomerSessionService {
	return &CustomerSessionService{
		sessionRepo:   repository.NewCustomerSessionRepository(),
		messageRepo:   repository.NewSessionMessageRepository(),
		agentRepo:     repository.NewAgentStatusRepository(),
		blacklistRepo: repository.NewUserBlacklistRepository(),
		inboxConvRepo: repository.NewInboxConversationRepository(),
	}
}

// ErrCustomerSessionNotFound 会话不存在（对外 404）。
// 文案沿用历史「会话不存在」，避免破坏依赖错误字符串的旧调用方。
var ErrCustomerSessionNotFound = errors.New("会话不存在")

// ErrSessionMessageRejected 会话当前状态不接受新消息（对外 400）。
// 用类型包一层是为了保留历史文案「会话状态 X 不允许发送消息」，同时让调用方能用 errors.Is 判定。
var ErrSessionMessageRejected = errors.New("会话不允许发送消息")

// SessionNotSendableError 会话状态不允许发送消息。Error() 与历史文案一致。
type SessionNotSendableError struct{ Status string }

func (e *SessionNotSendableError) Error() string {
	return fmt.Sprintf("会话状态 %s 不允许发送消息", e.Status)
}

// Unwrap 支持 errors.Is(err, ErrSessionMessageRejected)。
func (e *SessionNotSendableError) Unwrap() error { return ErrSessionMessageRejected }

// CreateSessionRequest 创建会话请求
type CreateSessionRequest struct {
	Platform   model.Platform `json:"platform" binding:"required"`
	AccountID  string         `json:"account_id" binding:"required"`
	UserID     string         `json:"user_id" binding:"required"`
	OneID      string         `json:"one_id"`
	UserName   string         `json:"user_name"`
	UserAvatar string         `json:"user_avatar"`
	UserPhone  string         `json:"user_phone"`
	UserEmail  string         `json:"user_email"`
}

// CreateSession 创建会话
//
// 进入时先校验 IsUserBlacklisted(userID, platform)，
// 命中即拒绝创建（避免已被拉黑的访客通过新会话绕过黑名单）。
//
// 具体校验逻辑见 customer_session_blacklist.go 中的 preCreateBlacklistGuard。
func (s *CustomerSessionService) CreateSession(ctx context.Context, req *CreateSessionRequest) (*model.CustomerSession, error) {
	if err := s.preCreateBlacklistGuard(ctx, req); err != nil {
		return nil, err
	}

	sessionID := generateSessionID()

	session := &model.CustomerSession{
		SessionID:  sessionID,
		Platform:   req.Platform,
		AccountID:  req.AccountID,
		UserID:     req.UserID,
		OneID:      req.OneID,
		UserName:   req.UserName,
		UserAvatar: req.UserAvatar,
		UserPhone:  req.UserPhone,
		UserEmail:  req.UserEmail,
		Status:     model.SessionStatusPending,
		Priority:   0,
	}

	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, err
	}

	MaybeSendAwayReply(ctx, session.SessionID, session.SessionID, string(session.Platform), session.AccountID)

	DispatchSessionEventAsync(ctx, RuleEventConversationCreated, session.SessionID, session)

	return session, nil
}

// GetSessions 获取会话列表
func (s *CustomerSessionService) GetSessions(ctx context.Context, status model.SessionStatus, page, pageSize int) ([]*model.CustomerSession, int64, error) {
	return s.sessionRepo.GetByMerchant(ctx, status, page, pageSize)
}

// GetPendingSessions 获取待处理会话（pending / AI handling / waiting）
func (s *CustomerSessionService) GetPendingSessions(ctx context.Context, page, pageSize int) ([]*model.CustomerSession, error) {
	statuses := []model.SessionStatus{
		model.SessionStatusPending,
		model.SessionStatusAIHandling,
		model.SessionStatusWaiting,
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize
	// AV-04c 批次5 刀1：查询下沉 sessionRepo.ListPending（同谓词同排序同分页），
	// service 不再经 GetDB 取句柄。
	return s.sessionRepo.ListPending(ctx, statuses, offset, pageSize)
}

// CountPendingSessions 统计待处理会话数
func (s *CustomerSessionService) CountPendingSessions(ctx context.Context) (int64, error) {
	statuses := []model.SessionStatus{
		model.SessionStatusPending,
		model.SessionStatusAIHandling,
		model.SessionStatusWaiting,
	}
	// AV-04c 批次5 刀1：查询下沉 sessionRepo.CountByStatuses。
	return s.sessionRepo.CountByStatuses(ctx, statuses)
}

// GetSessionByID 获取会话详情
func (s *CustomerSessionService) GetSessionByID(ctx context.Context, id uint) (*model.CustomerSession, error) {
	session, err := s.sessionRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return session, nil
}

// SendMessageRequest 发送消息请求
type SendMessageRequest struct {
	SessionID     string            `json:"session_id"`
	CorrelationID string            `json:"correlation_id"`
	Content       string            `json:"content" binding:"required"`
	ContentType   model.MessageType `json:"content_type"`
	MediaURL      string            `json:"media_url"`
	SenderType    string            `json:"sender_type"`
	SenderID      string            `json:"sender_id"`
	SenderName    string            `json:"sender_name"`
	SenderAvatar  string            `json:"sender_avatar"`
	AIConfidence  float64           `json:"ai_confidence"`
	AISource      string            `json:"ai_source"`
}

// UnmarshalJSON 自定义反序列化，兼容 sender_id 为数字或字符串
func (r *SendMessageRequest) UnmarshalJSON(data []byte) error {

	type Alias SendMessageRequest
	aux := &struct {
		SenderID interface{} `json:"sender_id"`
		*Alias
	}{
		Alias: (*Alias)(r),
	}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	switch v := aux.SenderID.(type) {
	case float64:
		r.SenderID = fmt.Sprintf("%d", int64(v))
	case string:
		r.SenderID = v
	}
	return nil
}

// SendMessage 发送消息
//
// 状态校验: 只有 pending/ai_handling/human_handling/waiting 状态的会话可发送消息,
// resolved/closed 状态不允许追加消息, 防止历史会话被意外修改.
func (s *CustomerSessionService) SendMessage(ctx context.Context, req *SendMessageRequest) (*model.SessionMessage, error) {
	session, err := s.sessionRepo.GetBySessionID(ctx, req.SessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCustomerSessionNotFound
		}
		return nil, err
	}
	if !CustomerSessionCanSendMessage(session) {
		return nil, &SessionNotSendableError{Status: string(session.Status)}
	}

	message := &model.SessionMessage{
		SessionID:     req.SessionID,
		CorrelationID: firstNonEmpty(req.CorrelationID, OutboundCorrelationFromContext(ctx)),
		Content:       req.Content,
		ContentType:   req.ContentType,
		MediaURL:      req.MediaURL,
		SenderType:    req.SenderType,
		SenderID:      req.SenderID,
		SenderName:    req.SenderName,
		SenderAvatar:  req.SenderAvatar,
		AIConfidence:  req.AIConfidence,
		AISource:      req.AISource,
	}

	if req.ContentType == "" {
		message.ContentType = model.MessageTypeText
	}

	if err := s.messageRepo.Create(ctx, message); err != nil {
		return nil, err
	}

	if err := s.sessionRepo.UpdateLastMessage(ctx, session.ID, req.Content, req.SenderType); err != nil {
		return nil, err
	}

	if req.SenderType == "ai" {
		if e := s.sessionRepo.IncrementAIReplyCount(ctx, session.ID); e != nil {
			logger.Warnf("[Session] AI 回复计数失败 sessionID=%d: %v", session.ID, e)
		}
	} else if req.SenderType == "agent" {
		if e := s.sessionRepo.IncrementHumanReplyCount(ctx, session.ID); e != nil {
			logger.Warnf("[Session] 人工回复计数失败 sessionID=%d: %v", session.ID, e)
		}

		if session.HandoffAt != nil && session.FirstHumanReplyAt == nil {
			now := time.Now()
			if err := s.sessionRepo.UpdateFirstHumanReplyAt(ctx, session.ID, now); err != nil {

			} else {
				session.FirstHumanReplyAt = &now
			}
		}
		if session.AgentID > 0 {
			if e := s.agentRepo.IncrementTodayMessages(ctx, session.AgentID); e != nil {
				logger.Warnf("[Session] 坐席今日消息计数失败 agentID=%d: %v", session.AgentID, e)
			}
		}
	}

	if session.AgentID > 0 && req.SenderType == "user" {
		if e := websocket.NotifyNewMessage(ctx, strconv.FormatUint(uint64(session.AgentID), 10), message); e != nil {
			logger.Warnf("[Session] 新消息推送坐席失败 agentID=%d: %v", session.AgentID, e)
		}
	}

	if req.SenderType == "agent" || req.SenderType == "ai" {
		s.pushToVisitor(ctx, session.SessionID, message)
		// 收件箱镜像同步（BUG-11）：出站消息同样要刷新会话列表预览，
		// 否则坐席回复后列表仍显示客户上一条。unreadInc=0——这条是
		// 己方发出，不该给客户侧未读加数。
		s.syncInboxPreview(ctx, session, message.Content)
	}

	return message, nil
}

// syncInboxPreview 把出站内容写回收件箱会话的 last_message_preview。
//
// 只做 best-effort：收件箱是工作台视图，镜像失败不该让发送失败（与
// chat_visitor.syncToInbox 的定位一致）。
func (s *CustomerSessionService) syncInboxPreview(ctx context.Context, session *model.CustomerSession, content string) {
	if s.inboxConvRepo == nil || session == nil || content == "" {
		return
	}
	conv, err := s.inboxConvRepo.FindByPlatformAccountCustomer(
		ctx, string(session.Platform), session.AccountID, session.UserID)
	if err != nil || conv == nil {
		return
	}
	_ = s.inboxConvRepo.UpdateLastMessage(ctx, conv.ID, content, time.Now(), 0)
}

func (s *CustomerSessionService) pushToVisitor(ctx context.Context, sessionID string, message *model.SessionMessage) {
	payload := map[string]any{
		"session_id":   sessionID,
		"id":           message.ID,
		"content":      message.Content,
		"content_type": message.ContentType,
		"media_url":    message.MediaURL,
		"sender_type":  message.SenderType,
		"sender_name":  message.SenderName,
		"sender_id":    message.SenderID,
		"created_at":   message.CreatedAt,
	}
	if message.ContentType == model.MessageTypeCard && message.CardData != "" {
		if card, err := model.UnmarshalRichCard(message.CardData); err == nil {
			payload["card"] = card
		}
	}
	if websocket.IsVisitorOnline(sessionID) {
		_ = websocket.SendToVisitor(websocket.TypeMessage, payload, sessionID)
		now := time.Now()
		// AV-04c 批次5 刀1：送达回写下沉 messageRepo.MarkMessageDelivered
		// （仅 delivered_at 单字段白名单，错误路径不变：best-effort 丢弃）。
		_ = s.messageRepo.MarkMessageDelivered(ctx, message.ID, now)
	}
}

// GetMessages 获取会话消息列表
func (s *CustomerSessionService) GetMessages(ctx context.Context, sessionID string, page, pageSize int) ([]*model.SessionMessage, int64, error) {
	session, err := s.sessionRepo.GetBySessionID(ctx, sessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, ErrCustomerSessionNotFound
		}
		return nil, 0, err
	}
	_ = session

	return s.messageRepo.GetBySessionID(ctx, sessionID, page, pageSize)
}

// UpdateSessionStatus 更新会话状态
//
// 幂等保护: 对已处于目标状态的会话重复调用不会产生副作用
// (如 agent active_sessions 不会被重复扣减)。
//
// F-S082-08：幂等判定下推到单条 UPDATE（status <> ?），只有真正完成迁移的
// 那次调用（RowsAffected==1）才会扣减坐席负载、推 WS、撤销待办、发 CSAT 与
// session_resolved 事件；并发的第二个 resolve/close 直接 no-op。
func (s *CustomerSessionService) UpdateSessionStatus(ctx context.Context, sessionID uint, status model.SessionStatus) error {
	session, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return errors.New("会话不存在")
	}

	changed, err := s.sessionRepo.UpdateStatusIfChanged(ctx, sessionID, status)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}

	terminal := status == model.SessionStatusResolved || status == model.SessionStatusClosed
	if terminal && session.AgentID > 0 {
		if e := s.agentRepo.DecrementActiveSessions(ctx, session.AgentID); e != nil {
			logger.Warnf("[Session] 坐席活跃会话计数扣减失败 agentID=%d: %v", session.AgentID, e)
		}
	}

	if session.AgentID > 0 {
		if e := websocket.NotifySessionUpdate(ctx, strconv.FormatUint(uint64(session.AgentID), 10), map[string]any{
			"session_id": session.SessionID,
			"status":     status,
		}); e != nil {
			logger.Warnf("[Session] 会话状态推送坐席失败 agentID=%d: %v", session.AgentID, e)
		}
	}

	if terminal {
		// 统一待办收口：会话都结束了，池子里那条"这条会话等人工"必须跟着落定。
		cancelOpenHumanTaskForSession(ctx, session.SessionID, status)

		chain := NewSessionChainServiceFromGlobal()
		chain.TriggerCSATOnClose(session)
		DispatchSessionEventAsync(ctx, RuleEventSessionResolved, session.SessionID, session)
	}

	return nil
}

// cancelOpenHumanTaskForSession 会话结束时撤销它那条开放的人工待办（非致命旁路）。
//
// 三处刻意的取舍：
//   - 底座未装配（全局服务为 nil）时什么都不做、也不告警：那是本处天然的关闸形态，
//     每关一次会话喊一行 WARN 会把日志刷成噪声；
//   - 只撤销开放那一条（服务侧按 subject 定位 + 跃迁判据），已 done 的原样留着 —— 坐席
//     工作量与"这轮转人工处理了多久"都读那条记录，覆盖掉就等于把历史改了；
//   - 失败只 Warn、不改变本函数返回值：会话状态此刻已经落库，撤销失败不能让它退回
//     "没结束"，而漏掉的那一行坐席在收件箱里手动撤销即可（/cancel 端点已可用）。
func cancelOpenHumanTaskForSession(ctx context.Context, sessionID string, status model.SessionStatus) {
	svc := GlobalHumanTaskService()
	if svc == nil || sessionID == "" {
		return
	}
	what := "结束"
	if status == model.SessionStatusClosed {
		what = "关闭"
	}
	if _, _, err := svc.CancelOpenBySubject(ctx, HumanTaskSubjectCustomerSession, sessionID,
		"系统自动撤销：会话已"+what); err != nil {
		logger.Warnf("[Session] 撤销人工待办失败 session_id=%s: %v", sessionID, err)
	}
}

// RateSession 评价会话
func (s *CustomerSessionService) RateSession(ctx context.Context, sessionID uint, rating int, comment string) error {
	session, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return errors.New("会话不存在")
	}

	session.Rating = rating
	session.RatingComment = comment
	return s.sessionRepo.Update(ctx, session)
}

// TagSession 标记会话
func (s *CustomerSessionService) TagSession(ctx context.Context, sessionID uint, tags []string) error {
	session, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return errors.New("会话不存在")
	}

	tagsJSON, _ := json.Marshal(tags)
	session.Tags = string(tagsJSON)
	return s.sessionRepo.Update(ctx, session)
}

func generateSessionID() string {
	return fmt.Sprintf("sess_%d_%s", time.Now().UnixNano(), uuid.New().String()[:8])
}

// CustomerSessionCanSendMessage 会话当前状态是否允许发送消息
// 领域判断自 (*model.CustomerSession).CanSendMessage 迁入。
func CustomerSessionCanSendMessage(s *model.CustomerSession) bool {
	switch s.Status {
	case model.SessionStatusPending, model.SessionStatusAIHandling, model.SessionStatusHumanHandling, model.SessionStatusWaiting:
		return true
	default:
		return false
	}
}

func DispatchSessionEventAsync(ctx context.Context, event, sessionID string, session *model.CustomerSession) {
	// 引擎必须在 spawning 之前构造：NewRuleEngineService 一路要读 pkg/db 的包级全局句柄十余次
	// （repository.NewAutomationRuleRepository、NewCustomerServicePlusService 名下 8 个子仓储等），
	// 放进下面的异步体就会与"另一条用例改写全局句柄"的 db.SetTestDB() 撞在同一地址上——
	// 整包 -race 实测到 TestCreateSession_AllowDifferentPlatform / TestCreateSession_AnonymousUser
	// 两条红（单跑不复现）。同形状先例见 session_chain.go:TriggerCSATOnClose、
	// objection_handler.go:fallbackVersionOf；回归探针见 async_db_handle_probe_test.go。
	engine := NewRuleEngineServiceFromGlobal()
	// 异步体必须继承调用方租户：裸 context.Background() 在 on 模式下没有租户绑定，
	// 规则查询会被隔离 callback fail-closed，结果是"会话建好了但规则一条都没跑"。
	bg := tenant.BackgroundWithTenant(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
			}
		}()
		dctx, cancel := context.WithTimeout(bg, utils.DefaultHTTPTimeout)
		defer cancel()
		engine.DispatchWithText(dctx, event, sessionID, "", session)
	}()
}
