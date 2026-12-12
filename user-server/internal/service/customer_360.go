package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/utils/logger"
	_type "hivemtk-user/internal/pkg/utils/type"

	"hivemtk-user/internal/repository"

	"strconv"

	"time"

	"gorm.io/gorm"
)

type Customer360Service struct {
	sessionRepo  *repository.CustomerSessionRepository
	messageRepo  *repository.SessionMessageRepository
	clueRepo     repository.ClueRepository
	orderRepo    repository.OrderRepository
	customerRepo repository.CustomerRepository
	eventRepo    repository.CustomerEventRepository
	companyRepo  repository.CompanyRepository

	tagRepo     repository.CustomerTagAssignmentRepository
	insightRepo repository.CustomerProfileInsightRepository
	rfmRepo     repository.CustomerRFMRepository
	aiTagger    *AITagger
}

// NewCustomer360Service 构造客户 360 服务。
// db 用于线索仓储（本实体链路要求显式注入）；其余仓储仍走各自域既有的构造口。
// companyRepo 可选，不传则内部创建默认 CompanyRepository。
func NewCustomer360Service(clueRepo repository.ClueRepository, companyRepo ...repository.CompanyRepository) *Customer360Service {
	var cr repository.CompanyRepository
	if len(companyRepo) > 0 && companyRepo[0] != nil {
		cr = companyRepo[0]
	} else {
		cr = repository.NewCompanyRepository()
	}
	return &Customer360Service{
		sessionRepo:  repository.NewCustomerSessionRepository(),
		messageRepo:  repository.NewSessionMessageRepository(),
		clueRepo:     clueRepo,
		orderRepo:    repository.NewOrderRepository(),
		customerRepo: repository.NewCustomerRepository(),
		eventRepo:    repository.NewCustomerEventRepository(),
		companyRepo:  cr,
		tagRepo:      repository.NewCustomerTagAssignmentRepository(),
		insightRepo:  repository.NewCustomerProfileInsightRepository(),
		rfmRepo:      repository.NewCustomerRFMRepository(),
		aiTagger:     NewAITagger(),
	}
}

type Customer360DTO struct {
	BasicInfo *CustomerBasicInfo `json:"basic_info"`

	SessionStats *SessionStatistics `json:"session_stats"`

	SessionHistory []*SessionHistoryItem `json:"session_history"`

	MessageHistory []*MessageHistoryItem `json:"message_history"`

	ClueInfo *ClueInfo `json:"clue_info,omitempty"`

	OrderInfo *OrderInfo `json:"order_info,omitempty"`

	InteractionStats *InteractionStats `json:"interaction_stats"`

	UserProfile      *UserProfile                  `json:"user_profile"`
	CompanyRelations []*CustomerCompanyRelationDTO `json:"company_relations,omitempty"`
}

type CustomerBasicInfo struct {
	UserID               string `json:"user_id"`
	UserName             string `json:"user_name"`
	UserAvatar           string `json:"user_avatar"`
	UserPhone            string `json:"user_phone"`
	UserEmail            string `json:"user_email"`
	FirstSeenAt          string `json:"first_seen_at"`
	LastSeenAt           string `json:"last_seen_at"`
	SourcePlatform       string `json:"source_platform"`
	CompanyID            *int64 `json:"company_id,omitempty"`
	SourceAccountID      string `json:"source_account_id,omitempty"`
	SourceChannel        string `json:"source_channel,omitempty"`
	SourceConversationID string `json:"source_conversation_id,omitempty"`
	SourceMessageID      string `json:"source_message_id,omitempty"`
	FirstTouchAt         string `json:"first_touch_at,omitempty"`
	LastTouchAt          string `json:"last_touch_at,omitempty"`
	// Tags 客户标签（含画像结论与群语境），列表与详情据此判断客户身份与偏好。
	Tags []string `json:"tags"`
}

type CustomerCompanyRelationDTO struct {
	ID           int64  `json:"id"`
	CustomerID   string `json:"customer_id"`
	CompanyID    int64  `json:"company_id"`
	CompanyName  string `json:"company_name,omitempty"`
	Industry     string `json:"industry,omitempty"`
	RelationType string `json:"relation_type"`
	IsPrimary    bool   `json:"is_primary"`
	Source       string `json:"source,omitempty"`
	SourceRef    string `json:"source_ref,omitempty"`
}

type SessionStatistics struct {
	TotalSessions   int64 `json:"total_sessions"`
	ActiveSessions  int64 `json:"active_sessions"`
	ClosedSessions  int64 `json:"closed_sessions"`
	TotalMessages   int64 `json:"total_messages"`
	AvgResponseTime int   `json:"avg_response_time"`
	AIReplies       int64 `json:"ai_replies"`
	HumanReplies    int64 `json:"human_replies"`
	UserRating      int   `json:"user_rating"`
	RatingCount     int64 `json:"rating_count"`
}

type SessionHistoryItem struct {
	SessionID     string `json:"session_id"`
	Platform      string `json:"platform"`
	Status        string `json:"status"`
	MessageCount  int    `json:"message_count"`
	LastMessage   string `json:"last_message"`
	LastMessageAt string `json:"last_message_at"`
	HandlerType   string `json:"handler_type"`
	AgentName     string `json:"agent_name,omitempty"`
	Rating        int    `json:"rating,omitempty"`
}

type MessageHistoryItem struct {
	SessionID    string  `json:"session_id"`
	Content      string  `json:"content"`
	SenderType   string  `json:"sender_type"`
	SenderName   string  `json:"sender_name"`
	ContentType  string  `json:"content_type"`
	CreatedAt    string  `json:"created_at"`
	AIConfidence float64 `json:"ai_confidence,omitempty"`
}

type ClueInfo struct {
	ClueID    string `json:"clue_id"`
	Source    string `json:"source"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	Status    string `json:"status"`
	Level     string `json:"level"`
	Owner     string `json:"owner"`
	CreatedAt string `json:"created_at"`
}

type OrderInfo struct {
	TotalOrders     int64        `json:"total_orders"`
	TotalAmount     float64      `json:"total_amount"`
	LastOrderAt     string       `json:"last_order_at"`
	LastOrderID     string       `json:"last_order_id"`
	LastOrderAmount float64      `json:"last_order_amount"`
	Orders          []*OrderItem `json:"orders"`
}

type OrderItem struct {
	OrderID     string  `json:"order_id"`
	Amount      float64 `json:"amount"`
	Status      string  `json:"status"`
	CreatedAt   string  `json:"created_at"`
	ProductName string  `json:"product_name"`
}

type InteractionStats struct {
	TotalInteractions int64 `json:"total_interactions"`
	DouyinCount       int64 `json:"douyin_count"`
	KuaishouCount     int64 `json:"kuaishou_count"`
	XiaohongshuCount  int64 `json:"xiaohongshu_count"`
	XianyuCount       int64 `json:"xianyu_count"`
	TiktokCount       int64 `json:"tiktok_count"`

	Last7Days  int64 `json:"last_7_days"`
	Last30Days int64 `json:"last_30_days"`

	AvgMessagesPerSession float64 `json:"avg_messages_per_session"`
	FirstResponseTime     int     `json:"first_response_time"`
}

type UserProfile struct {
	Tags              []string `json:"tags"`
	Interests         []string `json:"interests"`
	PurchasePower     string   `json:"purchase_power"`
	ActivityLevel     string   `json:"activity_level"`
	RiskLevel         string   `json:"risk_level"`
	PreferredPlatform string   `json:"preferred_platform"`
	PreferredTime     string   `json:"preferred_time"`
}

func (s *Customer360Service) GetCustomer360(ctx context.Context, userID string, scope SessionScope) (*Customer360DTO, error) {
	dto := &Customer360DTO{}

	userSessions, err := s.sessionRepo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if len(userSessions) == 0 {
		return nil, ErrCustomerNotFound
	}

	// 行级隔离（2026-11-15 审计 H-1）：这族接口的寻址键是 sessions.user_id（查询参数
	// 或 :id 传参），不在 model.dataScopeRoutes 登记表覆盖内（登记表只认 customers.id
	// 语义的路由参数）。此处按会话域既定口径判可见性：超管全量；其余角色要该客户
	// 任一会话归属自己或属于未分配池，否则 403——与 customer_session_scope.go 的
	// sessionVisible 同口径，杜绝「列表看不到、按 id 读得到」的旁路。
	if err := assertSessionsVisible(userSessions, scope); err != nil {
		return nil, err
	}

	dto.BasicInfo = s.buildBasicInfo(ctx, userSessions)

	dto.SessionStats = s.buildSessionStats(ctx, userSessions)

	dto.SessionHistory = s.buildSessionHistory(ctx, userSessions)

	dto.MessageHistory, err = s.buildMessageHistory(ctx, userSessions)
	if err != nil {

		logger.Warnf("[customer-360] GetCustomer360: buildMessageHistory failed (user=%s): %v", userID, err)
	}

	var clueErr, orderErr error
	dto.ClueInfo, clueErr = s.buildClueInfo(ctx, userID, userSessions)
	if clueErr != nil {
		logger.Warnf("[customer-360] GetCustomer360: buildClueInfo failed (user=%s): %v", userID, clueErr)
	}

	dto.OrderInfo, orderErr = s.buildOrderInfo(ctx, userID, userSessions)
	if orderErr != nil {
		logger.Warnf("[customer-360] GetCustomer360: buildOrderInfo failed (user=%s): %v", userID, orderErr)
	}

	dto.InteractionStats = s.buildInteractionStats(ctx, userSessions)

	cust := s.resolveCustomerForSessions(ctx, userSessions)
	customerID := ""
	if cust != nil {
		customerID = cust.ID
		s.applyCustomerSourceToBasicInfo(dto.BasicInfo, cust)
		dto.CompanyRelations = s.buildCompanyRelations(ctx, cust.ID)
	} else {
		dto.CompanyRelations = []*CustomerCompanyRelationDTO{}
	}

	dto.UserProfile = s.buildUserProfile(ctx, userSessions, dto.InteractionStats, dto.OrderInfo, customerID)

	return dto, nil
}

// assertSessionsVisible 客户域行级隔离判据（纯函数，便于单测）。
//
// 口径与 customer_session_scope.go 的 sessionVisible 一致：超管（role 为空/admin）
// 全量；其余角色要求该客户任一会话归属自己或属于未分配池（agent_id=0）。
// 全部会话都归属他人 ⇒ ErrCustomerForbidden（controller 映射为 403）。
func assertSessionsVisible(sessions []*model.CustomerSession, scope SessionScope) error {
	if !sessionScopeRestricted(scope) {
		return nil
	}
	for _, sess := range sessions {
		if sessionVisible(sess, scope) {
			return nil
		}
	}
	return ErrCustomerForbidden
}

// EnsureCustomerVisibleByKey 按任意寻址键断言客户可见性（查询参数族接口用）。
//
// /customer-360/* 族的寻址键语义不一（sessions.user_id / customers.id /
// customers.unified_id 三种都有），这里按同序逐键解析出会话集再判可见性：
//  1. sessions.user_id 命中 ⇒ 直接用；
//  2. customers.id 命中 ⇒ 按 one_id 取会话；
//  3. customers.unified_id 命中 ⇒ 按 one_id 取会话；
//  4. 全部落空 ⇒ 放行（该键不属于客户域，下游自会 404，不在此处伪造 NotFound）。
//
// 2026-11-15 审计 H-1：GetCustomerEvents/GetCustomerOrders/标签读写等
// query/异构寻址口此前完全不认调用者，任何坐席可用任意 id 读他人客户的事件、
// 订单与消息史——登记表（middleware.DataScopeGuard）只认路径参数形状，罩不住它们。
func (s *Customer360Service) EnsureCustomerVisibleByKey(ctx context.Context, idKey string, scope SessionScope) error {
	if !sessionScopeRestricted(scope) {
		return nil
	}
	sessions, err := s.resolveSessionsByKey(ctx, idKey)
	if err != nil {
		return err
	}
	return assertSessionsVisible(sessions, scope)
}

// CustomerTagsByKey 按客户寻址键返回标签（画像结论 + 群语境 + 人工标签）。
//
// 客户端传的 user_id 可能是 customers.id、unified_id 或平台账号 ID，先按会话解析
// 出客户档案，再从 customer_tag_assignments 取标签。画像与群语境都写在这张表，
// 因此这里是「客户到底有哪些标签」的唯一权威来源。
func (s *Customer360Service) CustomerTagsByKey(ctx context.Context, idKey string) ([]string, error) {
	key := strings.TrimSpace(idKey)
	if key == "" {
		return nil, nil
	}
	sessions, err := s.sessionRepo.GetByUserID(ctx, key)
	if err != nil {
		return nil, err
	}
	// 客户端传的键可能是 customers.id、unified_id（如 qq:郑州曼璐）或昵称。
	// customer_sessions 存的是会话实体键（group:xxx），与客户不是同一套标识，
	// 因此以客户表为主：先按 ID、再按 unified_id、最后按名称定位。
	customerIDs := make([]string, 0, len(sessions))
	if cust, cerr := s.customerRepo.GetByID(ctx, key); cerr == nil && cust != nil {
		customerIDs = append(customerIDs, cust.ID)
	}
	if len(customerIDs) == 0 {
		if cust, cerr := s.customerRepo.GetByUnifiedID(ctx, key); cerr == nil && cust != nil {
			customerIDs = append(customerIDs, cust.ID)
		}
	}
	if len(customerIDs) == 0 {
		// 列表用的是客户名（如「元梦」），unified_id 形如 qq:元梦，
		// 因此按后缀匹配一次，避免界面传名就查不到标签。
		if cust := s.findCustomerByUnifiedSuffix(ctx, key); cust != nil {
			customerIDs = append(customerIDs, cust.ID)
		}
	}
	tags := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	for _, customerID := range customerIDs {
		items, lerr := s.tagRepo.ListByCustomerID(ctx, customerID)
		if lerr != nil {
			return nil, lerr
		}
		for _, item := range items {
			tag := strings.TrimSpace(item.Tag)
			if tag == "" || tag == "inbound" {
				continue
			}
			if _, ok := seen[tag]; ok {
				continue
			}
			seen[tag] = struct{}{}
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

// findCustomerByUnifiedSuffix 按 unified_id 的「:」后缀找客户。
//
// unified_id 统一是 platform:identifier，界面往往只拿到 identifier（昵称或平台 ID），
// 这里按后缀精确匹配一条，不做模糊搜索，避免同名误配。
func (s *Customer360Service) findCustomerByUnifiedSuffix(ctx context.Context, identifier string) *model.Customer {
	suffix := strings.TrimSpace(identifier)
	if suffix == "" {
		return nil
	}
	cust, err := s.customerRepo.GetByUnifiedID(ctx, "qq:"+suffix)
	if err == nil && cust != nil {
		return cust
	}
	for _, platform := range []string{"personal_wx", "wecom", "feishu", "douyin", "xiaohongshu", "xiaohongshu_dm"} {
		if found, ferr := s.customerRepo.GetByUnifiedID(ctx, platform+":"+suffix); ferr == nil && found != nil {
			return found
		}
	}
	return nil
}

// resolveSessionsByKey 按 idKey 语义逐键解析会话集（见 EnsureCustomerVisibleByKey）。
func (s *Customer360Service) resolveSessionsByKey(ctx context.Context, idKey string) ([]*model.CustomerSession, error) {
	sessions, err := s.sessionRepo.GetByUserID(ctx, idKey)
	if err != nil {
		return nil, err
	}
	if len(sessions) > 0 {
		return sessions, nil
	}

	cust, err := s.customerRepo.GetByID(ctx, idKey)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if cust == nil {
		cust, err = s.customerRepo.GetByUnifiedID(ctx, idKey)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	if cust == nil {
		return nil, nil
	}
	return s.sessionRepo.GetByOneID(ctx, cust.UnifiedID)
}

// GetCustomer360ByCustomerID 按客户档案主键 id 获取客户 360° 视图。
//
// 前端调用 /api/customer/360/:id 与 /api/customer/:id 时传入的是 customers 表主键 id，
// 而底层会话表（customer_sessions）与客户档案的关联键是 one_id（= customers.unified_id），
// 并非会话的 user_id 字段。因此这里先按客户 id 解析出 unified_id，再按 one_id 查会话。
//
// 即使该客户当前没有关联会话（customer_sessions.one_id 为空是常见情况），也返回客户基本
// 档案（姓名/电话/邮箱/OneID 等），不再误报 404。
func (s *Customer360Service) GetCustomer360ByCustomerID(ctx context.Context, customerID string) (*Customer360DTO, error) {
	return s.getCustomer360ByCustomerID(ctx, nil, customerID)
}

// GetCustomer360ByCustomerIDScoped 在读取任何关联数据前检查客户档案的 CRM 权限。
func (s *Customer360Service) GetCustomer360ByCustomerIDScoped(ctx context.Context, scope CustomerDataScope, customerID string) (*Customer360DTO, error) {
	return s.getCustomer360ByCustomerID(ctx, &scope, customerID)
}

func (s *Customer360Service) getCustomer360ByCustomerID(ctx context.Context, scope *CustomerDataScope, customerID string) (*Customer360DTO, error) {
	cust, err := s.customerRepo.GetByID(ctx, customerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCustomerNotFound
		}
		return nil, err
	}
	if cust == nil {
		return nil, ErrCustomerNotFound
	}

	dto := &Customer360DTO{}

	if scope != nil && !(&CustomerPermissionService{}).CanAccess(*scope, cust) {
		return nil, ErrCRMCustomerForbidden
	}
	sessions, err := s.sessionRepo.GetByOneID(ctx, cust.UnifiedID)
	if err != nil {
		return nil, err
	}

	dto.BasicInfo = s.buildBasicInfoFromCustomer(cust, sessions)
	dto.CompanyRelations = s.buildCompanyRelations(ctx, cust.ID)

	identityKeys := make([]string, 0, 4)
	accountIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		if sess.AccountID != "" {
			accountIDs = append(accountIDs, sess.AccountID)
		}
	}
	if cust.Phone != "" {
		identityKeys = append(identityKeys, cust.Phone)
	}
	if cust.Email != "" {
		identityKeys = append(identityKeys, cust.Email)
	}
	if len(accountIDs) > 0 || len(identityKeys) > 0 {
		dto.ClueInfo, _ = s.assembleClueInfo(ctx, append(accountIDs, identityKeys...))
		if len(accountIDs) > 0 {
			dto.OrderInfo, _ = s.assembleOrderInfo(ctx, accountIDs)
		}
	}

	if len(sessions) == 0 {
		dto.SessionStats = &SessionStatistics{}
		dto.InteractionStats = &InteractionStats{}
		dto.UserProfile = &UserProfile{}
		return dto, nil
	}

	dto.SessionStats = s.buildSessionStats(ctx, sessions)

	dto.SessionHistory = s.buildSessionHistory(ctx, sessions)

	dto.MessageHistory, _ = s.buildMessageHistory(ctx, sessions)

	dto.InteractionStats = s.buildInteractionStats(ctx, sessions)

	dto.UserProfile = s.buildUserProfile(ctx, sessions, dto.InteractionStats, dto.OrderInfo, cust.ID)

	return dto, nil
}

func (s *Customer360Service) buildBasicInfoFromCustomer(cust *model.Customer, sessions []*model.CustomerSession) *CustomerBasicInfo {
	info := &CustomerBasicInfo{
		UserID:               cust.ID,
		UserName:             cust.Name,
		UserPhone:            cust.Phone,
		UserEmail:            cust.Email,
		CompanyID:            cust.CompanyID,
		SourceAccountID:      cust.SourceAccountID,
		SourceChannel:        cust.SourceChannel,
		SourceConversationID: cust.SourceConversationID,
		SourceMessageID:      cust.SourceMessageID,
		Tags:                 parseCustomerTags(cust.Tags),
	}
	if cust.FirstTouchAt != nil {
		info.FirstTouchAt = cust.FirstTouchAt.Format("2006-01-02 15:04:05")
	}
	if cust.LastTouchAt != nil {
		info.LastTouchAt = cust.LastTouchAt.Format("2006-01-02 15:04:05")
	}
	if cust.UnifiedID != "" {
		info.SourcePlatform = cust.UnifiedID
	}
	if len(sessions) > 0 {
		var firstSeenAt, lastSeenAt string
		for _, session := range sessions {
			ts := session.CreatedAt.Format("2006-01-02 15:04:05")
			if firstSeenAt == "" || ts < firstSeenAt {
				firstSeenAt = ts
			}
			if lastSeenAt == "" || ts > lastSeenAt {
				lastSeenAt = ts
			}
		}
		info.FirstSeenAt = firstSeenAt
		info.LastSeenAt = lastSeenAt
		if info.SourceChannel == "" {
			info.SourcePlatform = string(sessions[0].Platform)
		} else {
			info.SourcePlatform = info.SourceChannel
		}
		if info.UserName == "" {
			info.UserName = sessions[0].UserName
		}
		if info.UserPhone == "" {
			info.UserPhone = sessions[0].UserPhone
		}
		if info.UserEmail == "" {
			info.UserEmail = sessions[0].UserEmail
		}
	} else if info.SourceChannel != "" {
		info.SourcePlatform = info.SourceChannel
	}
	return info
}

func (s *Customer360Service) applyCustomerSourceToBasicInfo(info *CustomerBasicInfo, cust *model.Customer) {
	if info == nil || cust == nil {
		return
	}
	if info.CompanyID == nil && cust.CompanyID != nil {
		info.CompanyID = cust.CompanyID
	}
	if info.SourceAccountID == "" {
		info.SourceAccountID = cust.SourceAccountID
	}
	if info.SourceChannel == "" {
		info.SourceChannel = cust.SourceChannel
	}
	if info.SourceConversationID == "" {
		info.SourceConversationID = cust.SourceConversationID
	}
	if info.SourceMessageID == "" {
		info.SourceMessageID = cust.SourceMessageID
	}
	if info.FirstTouchAt == "" && cust.FirstTouchAt != nil {
		info.FirstTouchAt = cust.FirstTouchAt.Format("2006-01-02 15:04:05")
	}
	if info.LastTouchAt == "" && cust.LastTouchAt != nil {
		info.LastTouchAt = cust.LastTouchAt.Format("2006-01-02 15:04:05")
	}
	if info.SourceChannel != "" {
		info.SourcePlatform = info.SourceChannel
	}
}

func (s *Customer360Service) buildCompanyRelations(ctx context.Context, customerID string) []*CustomerCompanyRelationDTO {
	if s.companyRepo == nil || strings.TrimSpace(customerID) == "" {
		return nil
	}
	rels, err := s.companyRepo.ListRelationsByCustomer(ctx, customerID)
	if err != nil {
		logger.Warnf("[customer-360] buildCompanyRelations: list relations failed (customer=%s): %v", customerID, err)
		return nil
	}
	if len(rels) == 0 {
		return []*CustomerCompanyRelationDTO{}
	}
	out := make([]*CustomerCompanyRelationDTO, 0, len(rels))
	for _, rel := range rels {
		item := &CustomerCompanyRelationDTO{
			ID:           rel.ID,
			CustomerID:   rel.CustomerID,
			CompanyID:    rel.CompanyID,
			RelationType: rel.RelationType,
			IsPrimary:    rel.IsPrimary,
			Source:       rel.Source,
			SourceRef:    rel.SourceRef,
		}
		if company, err := s.companyRepo.GetByID(ctx, rel.CompanyID); err == nil && company != nil {
			item.CompanyName = company.Name
			item.Industry = company.Industry
		} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warnf("[customer-360] buildCompanyRelations: get company failed (company=%d): %v", rel.CompanyID, err)
		}
		out = append(out, item)
	}
	return out
}

func (s *Customer360Service) buildBasicInfo(ctx context.Context, sessions []*model.CustomerSession) *CustomerBasicInfo {
	if len(sessions) == 0 {
		return nil
	}

	first := sessions[0]
	var firstSeenAt, lastSeenAt string

	for _, session := range sessions {
		if firstSeenAt == "" || session.CreatedAt.Format("2006-01-02 15:04:05") < firstSeenAt {
			firstSeenAt = session.CreatedAt.Format("2006-01-02 15:04:05")
		}
		if lastSeenAt == "" || session.CreatedAt.Format("2006-01-02 15:04:05") > lastSeenAt {
			lastSeenAt = session.CreatedAt.Format("2006-01-02 15:04:05")
		}
	}

	return &CustomerBasicInfo{
		UserID:         first.UserID,
		UserName:       first.UserName,
		UserAvatar:     first.UserAvatar,
		UserPhone:      first.UserPhone,
		UserEmail:      first.UserEmail,
		FirstSeenAt:    firstSeenAt,
		LastSeenAt:     lastSeenAt,
		SourcePlatform: string(first.Platform),
	}
}

func (s *Customer360Service) buildSessionStats(ctx context.Context, sessions []*model.CustomerSession) *SessionStatistics {
	if len(sessions) == 0 {
		return nil
	}

	stats := &SessionStatistics{}
	var totalResponseTime int
	var ratingSum int
	var ratingCount int64

	for _, session := range sessions {
		stats.TotalSessions++

		switch session.Status {
		case model.SessionStatusPending, model.SessionStatusAIHandling, model.SessionStatusHumanHandling, model.SessionStatusWaiting:
			stats.ActiveSessions++
		case model.SessionStatusResolved, model.SessionStatusClosed:
			stats.ClosedSessions++
		}

		stats.TotalMessages += int64(session.MessageCount)
		stats.AIReplies += int64(session.AIReplyCount)
		stats.HumanReplies += int64(session.HumanReplyCount)

		if session.AvgResponseTime > 0 {
			totalResponseTime += session.AvgResponseTime
		}

		if session.Rating > 0 {
			ratingSum += session.Rating
			ratingCount++
		}
	}

	if stats.TotalSessions > 0 {
		stats.AvgResponseTime = totalResponseTime / int(stats.TotalSessions)
	}

	if ratingCount > 0 {
		stats.UserRating = ratingSum / int(ratingCount)
		stats.RatingCount = ratingCount
	}

	return stats
}

func (s *Customer360Service) buildSessionHistory(ctx context.Context, sessions []*model.CustomerSession) []*SessionHistoryItem {
	history := make([]*SessionHistoryItem, 0, len(sessions))

	for _, session := range sessions {
		item := &SessionHistoryItem{
			SessionID:    session.SessionID,
			Platform:     string(session.Platform),
			Status:       string(session.Status),
			MessageCount: session.MessageCount,
			LastMessage:  session.LastMessage,
			HandlerType:  string(session.HandlerType),
			AgentName:    session.AgentName,
			Rating:       session.Rating,
		}

		if session.LastMessageAt != nil {
			item.LastMessageAt = session.LastMessageAt.Format("2006-01-02 15:04:05")
		}

		history = append(history, item)
	}

	return history
}

func (s *Customer360Service) buildMessageHistory(ctx context.Context, sessions []*model.CustomerSession) ([]*MessageHistoryItem, error) {
	history := make([]*MessageHistoryItem, 0)
	if len(sessions) == 0 {
		return history, nil
	}

	sessionIDs := make([]string, 0, len(sessions))
	seen := make(map[string]struct{}, len(sessions))
	for _, session := range sessions {
		if session.SessionID == "" {
			continue
		}
		if _, ok := seen[session.SessionID]; ok {
			continue
		}
		seen[session.SessionID] = struct{}{}
		sessionIDs = append(sessionIDs, session.SessionID)
	}
	if len(sessionIDs) == 0 {
		return history, nil
	}

	messageMap, err := s.messageRepo.ListBySessionIDsBatch(ctx, sessionIDs, 100)
	if err != nil {
		return history, err
	}

	for _, session := range sessions {
		messages := messageMap[session.SessionID]
		for _, msg := range messages {
			history = append(history, &MessageHistoryItem{
				SessionID:    msg.SessionID,
				Content:      msg.Content,
				SenderType:   msg.SenderType,
				SenderName:   msg.SenderName,
				ContentType:  string(msg.ContentType),
				CreatedAt:    msg.CreatedAt.Format("2006-01-02 15:04:05"),
				AIConfidence: msg.AIConfidence,
			})
		}
	}

	return history, nil
}

func (s *Customer360Service) buildClueInfo(ctx context.Context, userID string, userSessions []*model.CustomerSession) (*ClueInfo, error) {

	var userPhone, userEmail, accountID string
	for _, session := range userSessions {
		if session.UserID == userID {
			userPhone = session.UserPhone
			userEmail = session.UserEmail
			accountID = session.AccountID
			break
		}
	}

	if userPhone == "" && userEmail == "" && accountID == "" {
		return nil, nil
	}

	return s.assembleClueInfo(ctx, []string{accountID, userPhone, userEmail})
}

// clueLevelOf 线索温度等级读取口径（P-9 动态化）。
//
// 口径源是 model.Clue.Level 那一列：ClueScoreService 按 clue_score 写回
// hot(>=70) / warm(40-69) / cold(<40)，空串表示「尚未评分」。
//
// 为什么不用 IntentScore 在这里另算一套：评分服务的写回口径已经在库里了，
// 读侧再算一次会出现「库里 cold、面板 hot」的双口径分叉，而分叉之后没人知道该信谁。
// 空串兜底 warm 是 model/clue.go 注释里写明的契约，不兜底会让未评分线索在面板上
// 显示成「冷」，被当成已判定的结论——「没数据」与「数据是冷的」不是一回事。
func clueLevelOf(c *model.Clue) string {
	if c == nil {
		return "warm"
	}
	switch strings.TrimSpace(c.Level) {
	case "hot", "warm", "cold":
		return strings.TrimSpace(c.Level)
	default:
		return "warm"
	}
}

func (s *Customer360Service) assembleClueInfo(ctx context.Context, keys []string) (*ClueInfo, error) {
	clues, err := s.clueRepo.ListByAccounts(ctx, keys)
	if err != nil {
		return nil, err
	}

	if len(clues) == 0 {
		return nil, nil
	}

	latestClue := clues[0]
	clueInfo := &ClueInfo{
		ClueID:    latestClue.ID,
		Source:    "platform",
		Name:      latestClue.Name,
		Phone:     latestClue.Account,
		Status:    "new",
		Level:     clueLevelOf(latestClue),
		CreatedAt: time.Unix(latestClue.CreateTime, 0).Format("2006-01-02 15:04:05"),
	}

	if latestClue.IsVerify == 1 {
		clueInfo.Status = "qualified"
	}

	return clueInfo, nil
}

func (s *Customer360Service) buildOrderInfo(ctx context.Context, userID string, userSessions []*model.CustomerSession) (*OrderInfo, error) {

	var accountID string
	for _, session := range userSessions {
		if session.UserID == userID {
			accountID = session.AccountID
			break
		}
	}

	if accountID == "" {
		return &OrderInfo{
			Orders: make([]*OrderItem, 0),
		}, nil
	}

	return s.assembleOrderInfo(ctx, []string{accountID})
}

func (s *Customer360Service) assembleOrderInfo(ctx context.Context, accountIDs []string) (*OrderInfo, error) {
	userOrders, err := s.orderRepo.ListByAccountIDs(ctx, accountIDs)
	if err != nil {

		logger.Warnf("[customer-360] assembleOrderInfo: ListByAccountIDs failed (accounts=%v): %v", accountIDs, err)
		return &OrderInfo{
			Orders: make([]*OrderItem, 0),
		}, nil
	}

	if len(userOrders) == 0 {
		return &OrderInfo{
			Orders: make([]*OrderItem, 0),
		}, nil
	}

	var totalAmount float64
	// EC-31 / M31：收入/净额事实必须与营销链路解耦。此处 TotalAmount 仍按现状汇总
	// 所有订单（含 pending/草稿），仅用于客户 360 展示；任何「已成交收入/净交易额」
	// 统计都必须仅累加 status 为 success/force_success 的已支付订单，并按真实退款事件
	// 扣减，pending/timeout/closed/草稿订单不得计入收入。待后续按 EC-31 落地时拆分
	// paidTotalAmount，此处保持兼容不改现有测试口径。
	lastOrder := userOrders[0]
	orderItems := make([]*OrderItem, 0, len(userOrders))

	for _, order := range userOrders {
		amount, _ := strconv.ParseFloat(order.Price, 64)
		totalAmount += amount

		orderItems = append(orderItems, &OrderItem{
			OrderID:     order.ID,
			Amount:      amount,
			Status:      orderStatusToString(order.Status),
			CreatedAt:   time.Unix(order.CreateTime, 0).Format("2006-01-02 15:04:05"),
			ProductName: "平台商品",
		})
	}

	orderInfo := &OrderInfo{
		TotalOrders: int64(len(userOrders)),
		TotalAmount: totalAmount,
		Orders:      orderItems,
	}

	if lastOrder != nil {
		orderInfo.LastOrderID = lastOrder.ID
		orderInfo.LastOrderAt = time.Unix(lastOrder.CreateTime, 0).Format("2006-01-02 15:04:05")
		amount, _ := strconv.ParseFloat(lastOrder.Price, 64)
		orderInfo.LastOrderAmount = amount
	}

	return orderInfo, nil
}

func orderStatusToString(status _type.OrderStatusType) string {
	switch status {
	case _type.OrderStatusPending:
		return "pending"
	case _type.OrderStatusSuccess:
		return "success"
	case _type.OrderStatusForceSuccess:
		return "success"
	case _type.OrderStatusTimeout:
		return "timeout"
	case _type.OrderStatusForceClose:
		return "closed"
	default:
		return "unknown"
	}
}

func (s *Customer360Service) buildInteractionStats(ctx context.Context, sessions []*model.CustomerSession) *InteractionStats {
	stats := &InteractionStats{}

	platformCount := make(map[string]int64)
	var firstResponseTimeTotal int
	var firstResponseTimeCount int

	for _, session := range sessions {
		platformCount[string(session.Platform)]++
		stats.TotalInteractions++

		if session.AvgResponseTime > 0 {
			firstResponseTimeTotal += session.AvgResponseTime
			firstResponseTimeCount++
		}
	}

	stats.DouyinCount = platformCount[string(model.PlatformDouyin)]
	stats.KuaishouCount = platformCount[string(model.PlatformKuaishou)]
	stats.XiaohongshuCount = platformCount[string(model.PlatformXiaohongshu)]
	stats.XianyuCount = platformCount[string(model.PlatformXianyu)]
	stats.TiktokCount = platformCount[string(model.PlatformTiktok)]

	if len(sessions) > 0 {
		stats.AvgMessagesPerSession = float64(stats.TotalInteractions) / float64(len(sessions))
	}

	if firstResponseTimeCount > 0 {
		stats.FirstResponseTime = firstResponseTimeTotal / firstResponseTimeCount
	}

	return stats
}

func (s *Customer360Service) resolveCustomerForSessions(ctx context.Context, sessions []*model.CustomerSession) *model.Customer {
	if s.customerRepo == nil || len(sessions) == 0 {
		return nil
	}
	var phone, email, userID, oneID, platform string
	for _, sess := range sessions {
		if sess.UserID == sessions[0].UserID {
			phone, email = sess.UserPhone, sess.UserEmail
			userID, oneID, platform = sess.UserID, sess.OneID, string(sess.Platform)
			break
		}
	}
	if phone == "" && email == "" {
		// 渠道客户（TikTok/TG/WA 等）往往只有平台 user_id，没有手机/邮箱。
		// CDP 建档用的是稳定 UnifiedID（如 tiktok:buyer-001），这里按 unified_id
		// 回退关联，否则客户 360 的来源账号/会话/触达时间永远空白。
		seen := make(map[string]struct{}, 4)
		for _, key := range []string{userID, oneID, platform + ":" + userID, platform + ":" + oneID} {
			key = strings.TrimSpace(key)
			if key == "" || key == ":" {
				continue
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			cust, err := s.customerRepo.GetByUnifiedID(ctx, key)
			if err == nil && cust != nil {
				return cust
			}
		}
		return nil
	}
	cust, err := s.customerRepo.FindByIdentity(ctx, phone, email, "", "", "")
	if err != nil {
		logger.Warnf("[customer-360] resolveCustomerForSessions: FindByIdentity failed (phone=%s): %v", phone, err)
		return nil
	}
	return cust
}

func (s *Customer360Service) buildUserProfile(ctx context.Context, sessions []*model.CustomerSession, interactionStats *InteractionStats, orderInfo *OrderInfo, customerID string) *UserProfile {
	profile := &UserProfile{
		Tags:          make([]string, 0),
		Interests:     make([]string, 0),
		PurchasePower: "medium",
		ActivityLevel: "normal",
		RiskLevel:     "normal",
	}

	if interactionStats.TotalInteractions > 20 {
		profile.ActivityLevel = "active"
	} else if interactionStats.TotalInteractions < 5 {
		profile.ActivityLevel = "silent"
	}

	if orderInfo != nil && orderInfo.TotalAmount > 10000 {
		profile.PurchasePower = "high"
	} else if orderInfo != nil && orderInfo.TotalAmount < 1000 {
		profile.PurchasePower = "low"
	}

	maxCount := int64(0)
	for platform, count := range map[string]int64{
		"douyin":      interactionStats.DouyinCount,
		"kuaishou":    interactionStats.KuaishouCount,
		"xiaohongshu": interactionStats.XiaohongshuCount,
		"xianyu":      interactionStats.XianyuCount,
		"tiktok":      interactionStats.TiktokCount,
	} {
		if count > maxCount {
			maxCount = count
			profile.PreferredPlatform = platform
		}
	}

	s.enrichUserProfile(ctx, profile, customerID, sessions)

	return profile
}

func (s *Customer360Service) enrichUserProfile(ctx context.Context, profile *UserProfile, customerID string, sessions []*model.CustomerSession) {
	if ctx == nil || customerID == "" || profile == nil {
		return
	}

	if s.tagRepo != nil {
		if assignments, err := s.tagRepo.ListByCustomerID(ctx, customerID); err != nil {
			logger.Warnf("[customer-360] enrichUserProfile: ListTags failed (customer=%s): %v", customerID, err)
		} else {
			sort.Slice(assignments, func(i, j int) bool {
				if assignments[i].Confidence != assignments[j].Confidence {
					return assignments[i].Confidence > assignments[j].Confidence
				}
				return assignments[i].CreatedAt.After(assignments[j].CreatedAt)
			})
			tags := make([]string, 0, 5)
			for _, a := range assignments {
				if len(tags) >= 5 {
					break
				}
				if a.Tag != "" {
					tags = append(tags, a.Tag)
				}
			}
			profile.Tags = tags
		}
	}

	if s.aiTagger != nil {
		interests := make([]string, 0)
		for _, tag := range s.aiTagger.GetByCategory(ctx, customerID, "interest") {
			interests = append(interests, strings.TrimPrefix(tag.Tag, "interest:"))
		}
		if len(interests) > 0 {
			profile.Interests = interests
		}
	}

	if s.rfmRepo != nil {
		rfm, err := s.rfmRepo.GetByCustomerID(ctx, customerID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warnf("[customer-360] enrichUserProfile: GetRFM failed (customer=%s): %v", customerID, err)
		}
		if rfm != nil {
			profile.RiskLevel = riskLevelFromChurn(rfm.ChurnRiskLevel)
		}
	}

	if s.insightRepo != nil && len(sessions) > 0 {
		sessionIDs := make([]string, 0, len(sessions))
		for _, sess := range sessions {
			if sess.SessionID != "" {
				sessionIDs = append(sessionIDs, sess.SessionID)
			}
		}
		hist, err := s.insightRepo.MessageHourHistogram(ctx, sessionIDs, time.Now().Add(-30*24*time.Hour))
		if err != nil {
			logger.Warnf("[customer-360] enrichUserProfile: MessageHourHistogram failed (customer=%s): %v", customerID, err)
		} else if label := preferredTimeLabel(hist); label != "" {
			profile.PreferredTime = label
		}
	}
}

func riskLevelFromChurn(churnRisk string) string {
	switch churnRisk {
	case "high":
		return "high"
	case "medium":
		return "medium"
	default:
		return "normal"
	}
}

func preferredTimeLabel(hist map[int]int64) string {
	peakHour, peakCount := -1, int64(0)

	for h := 0; h < 24; h++ {
		if c := hist[h]; c > peakCount {
			peakHour, peakCount = h, c
		}
	}
	if peakHour < 0 {
		return ""
	}
	return fmt.Sprintf("%02d:00-%02d:00", peakHour, (peakHour+2)%24)
}

// GetCustomerEvents 按客户主键查询行为事件流水（前端 GET /api/customer-360/events）。
func (s *Customer360Service) GetCustomerEvents(ctx context.Context, customerID string, limit int) ([]*model.CustomerEvent, error) {
	if customerID == "" {
		return nil, ErrCustomerNotFound
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	events, err := s.eventRepo.GetByCustomerID(ctx, customerID, limit)
	if err != nil {
		return nil, err
	}
	if len(events) > 0 {
		return events, nil
	}
	// 没有行为事件时无法仅凭事件表判定客户是否存在；这里回查会话，让
	// 「未知客户」与 /basic、/sessions 保持一致的 404 语义（原来恒回 200 空数组，
	// 前端无法区分「没埋点」和「用户不存在」）。
	sessions, err := s.sessionRepo.GetByUserID(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrCustomerNotFound
	}
	return events, nil
}

// GetCustomerOrders 按客户档案查询订单（前端 GET /api/customer-360/orders）。
// 订单以会话 account_id 关联：解析出该客户全部会话账户后批量拉取。
func (s *Customer360Service) GetCustomerOrders(ctx context.Context, customerID string, limit int) ([]*OrderItem, error) {
	// 前端 /customer-360/orders 传的 user_id 来自 basic_info.user_id，即
	// customer_sessions.user_id；而 /customer/360/:id 传的是 customers 表主键。
	// 两套 ID 空间此前只支持后者，导致列表页进来恒 404「客户不存在」。
	var sessions []*model.CustomerSession
	cust, err := s.customerRepo.GetByID(ctx, customerID)
	switch {
	case err == nil && cust != nil:
		sessions, err = s.sessionRepo.GetByOneID(ctx, cust.UnifiedID)
		if err != nil {
			return nil, err
		}
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, err
	default:
		sessions, err = s.sessionRepo.GetByUserID(ctx, customerID)
		if err != nil {
			return nil, err
		}
		if len(sessions) == 0 {
			return nil, ErrCustomerNotFound
		}
	}
	accountIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		if sess.AccountID != "" {
			accountIDs = append(accountIDs, sess.AccountID)
		}
	}
	orderInfo, err := s.assembleOrderInfo(ctx, accountIDs)
	if err != nil {
		return nil, err
	}
	items := orderInfo.Orders
	if items == nil {
		items = make([]*OrderItem, 0)
	}
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (s *Customer360Service) GetCustomerList(ctx context.Context, page, pageSize int, filters map[string]string, scope SessionScope) (map[string]*Customer360DTO, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}
	var agentID *uint
	if sessionScopeRestricted(scope) {
		agentID = &scope.UserID
	}
	keyword := strings.TrimSpace(filters["keyword"])
	needsPostFilter := customerFiltersNeedPostFilter(filters)
	if !needsPostFilter {
		sessions, total, err := s.sessionRepo.ListCustomerPage(ctx, page, pageSize, keyword, agentID)
		if err != nil {
			return nil, 0, err
		}
		return s.assembleCustomerList(ctx, sessions), total, nil
	}

	// 画像/来源/公司字段依赖聚合；分批扫描候选，先匹配再计数/分页，不能只过滤当前页。
	matched := make(map[string]*Customer360DTO)
	const batchSize = 100
	for candidatePage := 1; ; candidatePage++ {
		sessions, total, err := s.sessionRepo.ListCustomerPage(ctx, candidatePage, batchSize, keyword, agentID)
		if err != nil {
			return nil, 0, err
		}
		for userID, dto := range s.assembleCustomerList(ctx, sessions) {
			if matchesCustomerFilters(dto, filters) {
				matched[userID] = dto
			}
		}
		if int64(candidatePage)*batchSize >= total || len(sessions) == 0 {
			break
		}
	}
	result, total := paginateCustomerResults(matched, page, pageSize)
	return result, total, nil
}

// GetCustomerListScoped 与 /api/customer/360/:id 使用同一套 CRM 账号授权：
// 管理员/全量 → 全量；受限员工 → 仅授权账号的会话；零授权返回空。
// 不再沿用“处理人 + 未分配池”的会话工作台口径，避免列表能看到、详情 404。
func (s *Customer360Service) GetCustomerListScoped(ctx context.Context, page, pageSize int, filters map[string]string, userID uint) (map[string]*Customer360DTO, int64, error) {
	scope, err := NewCustomerPermissionService().Resolve(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if scope.AllAccounts {
		return s.GetCustomerList(ctx, page, pageSize, filters, SessionScope{Role: "admin"})
	}
	if len(scope.AccountIDs) == 0 {
		return map[string]*Customer360DTO{}, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}
	keyword := strings.TrimSpace(filters["keyword"])
	if !customerFiltersNeedPostFilter(filters) {
		sessions, total, err := s.sessionRepo.ListCustomerPageByAccounts(ctx, page, pageSize, keyword, scope.AccountIDs)
		if err != nil {
			return nil, 0, err
		}
		return s.assembleCustomerList(ctx, sessions), total, nil
	}
	matched := make(map[string]*Customer360DTO)
	const batchSize = 100
	for candidatePage := 1; ; candidatePage++ {
		sessions, total, err := s.sessionRepo.ListCustomerPageByAccounts(ctx, candidatePage, batchSize, keyword, scope.AccountIDs)
		if err != nil {
			return nil, 0, err
		}
		for userID, dto := range s.assembleCustomerList(ctx, sessions) {
			if matchesCustomerFilters(dto, filters) {
				matched[userID] = dto
			}
		}
		if int64(candidatePage)*batchSize >= total || len(sessions) == 0 {
			break
		}
	}
	result, total := paginateCustomerResults(matched, page, pageSize)
	return result, total, nil
}

// paginateCustomerResults 与仓储一致按 user_id 排序，total 始终是匹配客户总数。
func paginateCustomerResults(customers map[string]*Customer360DTO, page, pageSize int) (map[string]*Customer360DTO, int64) {
	ids := make([]string, 0, len(customers))
	for id := range customers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	result := make(map[string]*Customer360DTO)
	total := int64(len(ids))
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return result, total
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if end > len(ids) {
		end = len(ids)
	}
	for _, id := range ids[start:end] {
		result[id] = customers[id]
	}
	return result, total
}

func (s *Customer360Service) assembleCustomerList(ctx context.Context, sessions []*model.CustomerSession) map[string]*Customer360DTO {
	if len(sessions) == 0 {
		return make(map[string]*Customer360DTO)
	}
	userSessionsMap := make(map[string][]*model.CustomerSession)
	for _, session := range sessions {
		userSessionsMap[session.UserID] = append(userSessionsMap[session.UserID], session)
	}

	allSessionIDs := make([]string, 0, len(sessions))
	seenSess := make(map[string]struct{}, len(sessions))
	accountIDs := make([]string, 0, len(userSessionsMap))
	seenAcct := make(map[string]struct{}, len(userSessionsMap))

	for _, session := range sessions {
		if session.SessionID != "" {
			if _, ok := seenSess[session.SessionID]; !ok {
				seenSess[session.SessionID] = struct{}{}
				allSessionIDs = append(allSessionIDs, session.SessionID)
			}
		}
		if session.AccountID != "" {
			if _, ok := seenAcct[session.AccountID]; !ok {
				seenAcct[session.AccountID] = struct{}{}
				accountIDs = append(accountIDs, session.AccountID)
			}
		}
	}
	messageMap, _ := s.messageRepo.ListBySessionIDsBatch(ctx, allSessionIDs, 100)

	allAccounts := make([]string, 0, len(accountIDs)+len(userSessionsMap))
	allAccounts = append(allAccounts, accountIDs...)
	for _, ss := range sessions {
		allAccounts = append(allAccounts, ss.AccountID, ss.UserPhone, ss.UserEmail)
	}
	clueMap := s.indexCluesByAccount(ctx, allAccounts)

	orders, orderListErr := s.orderRepo.ListByAccountIDs(ctx, accountIDs)
	if orderListErr != nil {

		logger.Warnf("[customer-360] GetCustomerList: ListByAccountIDs failed: %v", orderListErr)
	}
	orderMap := make(map[string][]*model.Order, len(accountIDs))
	for _, o := range orders {
		orderMap[o.AccountID] = append(orderMap[o.AccountID], o)
	}

	result := make(map[string]*Customer360DTO, len(userSessionsMap))
	for userID, userSessions := range userSessionsMap {
		dto := s.assembleCustomer360DTO(ctx, userSessions, messageMap, clueMap, orderMap)
		if dto == nil {
			continue
		}
		result[userID] = dto
	}
	return result
}

func customerFiltersNeedPostFilter(filters map[string]string) bool {
	for _, k := range []string{"platform", "activity_level", "purchase_power", "source_channel", "source_account_id", "company_id", "industry"} {
		if strings.TrimSpace(filters[k]) != "" {
			return true
		}
	}
	return false
}

// matchesCustomerFilters 在 DTO 层做 platform / activity_level / purchase_power / 来源 / 公司 / 行业 过滤。
func matchesCustomerFilters(dto *Customer360DTO, filters map[string]string) bool {
	if len(filters) == 0 {
		return true
	}
	if want := strings.TrimSpace(filters["platform"]); want != "" {
		got := ""
		if dto.BasicInfo != nil {
			got = dto.BasicInfo.SourcePlatform
		}
		if !strings.EqualFold(got, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["activity_level"]); want != "" {
		got := ""
		if dto.UserProfile != nil {
			got = dto.UserProfile.ActivityLevel
		}
		if !strings.EqualFold(got, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["purchase_power"]); want != "" {
		got := ""
		if dto.UserProfile != nil {
			got = dto.UserProfile.PurchasePower
		}
		if !strings.EqualFold(got, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["source_channel"]); want != "" {
		got := ""
		if dto.BasicInfo != nil {
			if dto.BasicInfo.SourceChannel != "" {
				got = dto.BasicInfo.SourceChannel
			} else {
				got = dto.BasicInfo.SourcePlatform
			}
		}
		if !strings.EqualFold(got, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["source_account_id"]); want != "" {
		got := ""
		if dto.BasicInfo != nil {
			got = dto.BasicInfo.SourceAccountID
		}
		if !strings.EqualFold(got, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["company_id"]); want != "" {
		if !customerMatchesCompanyID(dto, want) {
			return false
		}
	}
	if want := strings.TrimSpace(filters["industry"]); want != "" {
		if !customerMatchesIndustry(dto, want) {
			return false
		}
	}
	return true
}

func customerMatchesCompanyID(dto *Customer360DTO, want string) bool {
	if dto == nil {
		return false
	}
	if dto.BasicInfo != nil && dto.BasicInfo.CompanyID != nil && strconv.FormatInt(*dto.BasicInfo.CompanyID, 10) == want {
		return true
	}
	for _, rel := range dto.CompanyRelations {
		if rel != nil && strconv.FormatInt(rel.CompanyID, 10) == want {
			return true
		}
	}
	return false
}

func customerMatchesIndustry(dto *Customer360DTO, want string) bool {
	if dto == nil {
		return false
	}
	for _, rel := range dto.CompanyRelations {
		if rel != nil && strings.EqualFold(strings.TrimSpace(rel.Industry), want) {
			return true
		}
	}
	return false
}

func (s *Customer360Service) indexCluesByAccount(ctx context.Context, accounts []string) map[string][]*model.Clue {
	out := make(map[string][]*model.Clue)
	if len(accounts) == 0 {
		return out
	}
	clues, err := s.clueRepo.ListByAccounts(ctx, accounts)
	if err != nil {

		logger.Warnf("[customer-360] indexCluesByAccount: ListByAccounts failed: %v", err)
		return out
	}
	for _, c := range clues {
		if c.Account != "" {
			out[c.Account] = append(out[c.Account], c)
		}
		if c.Name != "" {
			out[c.Name] = append(out[c.Name], c)
		}
	}
	return out
}

func (s *Customer360Service) assembleCustomer360DTO(
	ctx context.Context,

	userSessions []*model.CustomerSession,

	messageMap map[string][]*model.SessionMessage,

	clueMap map[string][]*model.Clue,

	orderMap map[string][]*model.Order,

) *Customer360DTO {
	if len(userSessions) == 0 {
		return nil
	}
	dto := &Customer360DTO{}
	dto.BasicInfo = s.buildBasicInfo(ctx, userSessions)
	dto.SessionStats = s.buildSessionStats(ctx, userSessions)
	dto.SessionHistory = s.buildSessionHistory(ctx, userSessions)
	dto.MessageHistory = s.buildMessageHistoryFromMap(userSessions, messageMap)
	dto.ClueInfo = s.buildClueInfoFromMap(userSessions, clueMap)
	dto.OrderInfo = s.buildOrderInfoFromMap(userSessions, orderMap)
	dto.InteractionStats = s.buildInteractionStats(ctx, userSessions)

	cust := s.resolveCustomerForSessions(ctx, userSessions)
	customerID := ""
	if cust != nil {
		customerID = cust.ID
		s.applyCustomerSourceToBasicInfo(dto.BasicInfo, cust)
		dto.CompanyRelations = s.buildCompanyRelations(ctx, cust.ID)
	} else {
		dto.CompanyRelations = []*CustomerCompanyRelationDTO{}
	}
	dto.UserProfile = s.buildUserProfile(ctx, userSessions, dto.InteractionStats, dto.OrderInfo, customerID)
	return dto
}

func (s *Customer360Service) buildMessageHistoryFromMap(sessions []*model.CustomerSession, messageMap map[string][]*model.SessionMessage) []*MessageHistoryItem {
	history := make([]*MessageHistoryItem, 0)
	for _, session := range sessions {
		messages := messageMap[session.SessionID]
		for _, msg := range messages {
			history = append(history, &MessageHistoryItem{
				SessionID:    msg.SessionID,
				Content:      msg.Content,
				SenderType:   msg.SenderType,
				SenderName:   msg.SenderName,
				ContentType:  string(msg.ContentType),
				CreatedAt:    msg.CreatedAt.Format("2006-01-02 15:04:05"),
				AIConfidence: msg.AIConfidence,
			})
		}
	}
	return history
}

func (s *Customer360Service) buildClueInfoFromMap(userSessions []*model.CustomerSession, clueMap map[string][]*model.Clue) *ClueInfo {
	if len(userSessions) == 0 {
		return nil
	}
	first := userSessions[0]
	keys := []string{first.AccountID, first.UserPhone, first.UserEmail}
	var latest *model.Clue
	for _, k := range keys {
		for _, c := range clueMap[k] {
			if latest == nil || c.CreateTime > latest.CreateTime {
				latest = c
			}
		}
	}
	if latest == nil {
		return nil
	}
	clueInfo := &ClueInfo{
		ClueID:    latest.ID,
		Source:    "platform",
		Name:      latest.Name,
		Phone:     latest.Account,
		Status:    "new",
		Level:     clueLevelOf(latest),
		CreatedAt: time.Unix(latest.CreateTime, 0).Format("2006-01-02 15:04:05"),
	}
	if latest.IsVerify == 1 {
		clueInfo.Status = "qualified"
	}
	return clueInfo
}

func (s *Customer360Service) buildOrderInfoFromMap(userSessions []*model.CustomerSession, orderMap map[string][]*model.Order) *OrderInfo {
	if len(userSessions) == 0 {
		return &OrderInfo{Orders: make([]*OrderItem, 0)}
	}
	accountID := userSessions[0].AccountID
	if accountID == "" {
		return &OrderInfo{Orders: make([]*OrderItem, 0)}
	}
	userOrders := orderMap[accountID]
	if len(userOrders) == 0 {
		return &OrderInfo{Orders: make([]*OrderItem, 0)}
	}
	var totalAmount float64
	lastOrder := userOrders[0]
	orderItems := make([]*OrderItem, 0, len(userOrders))
	for _, order := range userOrders {
		amount, _ := strconv.ParseFloat(order.Price, 64)
		totalAmount += amount
		orderItems = append(orderItems, &OrderItem{
			OrderID:     order.ID,
			Amount:      amount,
			Status:      orderStatusToString(order.Status),
			CreatedAt:   time.Unix(order.CreateTime, 0).Format("2006-01-02 15:04:05"),
			ProductName: "平台商品",
		})
	}
	orderInfo := &OrderInfo{
		TotalOrders: int64(len(userOrders)),
		TotalAmount: totalAmount,
		Orders:      orderItems,
	}
	if lastOrder != nil {
		orderInfo.LastOrderID = lastOrder.ID
		orderInfo.LastOrderAt = time.Unix(lastOrder.CreateTime, 0).Format("2006-01-02 15:04:05")
		amount, _ := strconv.ParseFloat(lastOrder.Price, 64)
		orderInfo.LastOrderAmount = amount
	}
	return orderInfo
}

// Customer360ServiceForTest 用于测试的 Customer360Service（公开字段）
type Customer360ServiceForTest struct {
	SessionRepo *repository.CustomerSessionRepository
	MessageRepo *repository.SessionMessageRepository
	ClueRepo    repository.ClueRepository
	OrderRepo   repository.OrderRepository
}

// GetCustomer360 获取客户 360 视图（测试版本）
func (s *Customer360ServiceForTest) GetCustomer360(ctx context.Context, userID string, scope SessionScope) (*Customer360DTO, error) {
	realService := &Customer360Service{
		sessionRepo: s.SessionRepo,
		messageRepo: s.MessageRepo,
		clueRepo:    s.ClueRepo,
		orderRepo:   s.OrderRepo,
	}
	return realService.GetCustomer360(ctx, userID, scope)
}

// GetCustomerList 获取客户列表（测试版本）
func (s *Customer360ServiceForTest) GetCustomerList(ctx context.Context, page, pageSize int, filters map[string]string, scope SessionScope) (map[string]*Customer360DTO, int64, error) {
	realService := &Customer360Service{
		sessionRepo: s.SessionRepo,
		messageRepo: s.MessageRepo,
		clueRepo:    s.ClueRepo,
		orderRepo:   s.OrderRepo,
	}
	return realService.GetCustomerList(ctx, page, pageSize, filters, scope)
}
