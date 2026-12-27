package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"

	"hivemtk-user/internal/pkg/utils/logger"
	_type "hivemtk-user/internal/pkg/utils/type"

	"hivemtk-user/internal/repository"

	"strconv"

	"time"

	"gorm.io/gorm"
)

type customer360SessionReader interface {
	GetByUserID(context.Context, string) ([]*model.CustomerSession, error)
	GetByOneID(context.Context, string) ([]*model.CustomerSession, error)
	ListCustomerPage(context.Context, int, int, string, *uint) ([]*model.CustomerSession, int64, error)
	ListByOneIDsBatch(context.Context, []string) (map[string][]*model.CustomerSession, error)
	ListByUserIDsBatch(context.Context, []string) (map[string][]*model.CustomerSession, error)
}

type customer360PermissionReader interface {
	Resolve(context.Context, uint) (CustomerDataScope, error)
	customerListFilter(context.Context, CustomerDataScope, crmBusinessDictReader, map[string]string, int, int) (repository.CustomerScopeFilter, error)
	ListScoped(context.Context, CustomerDataScope, repository.CustomerScopeFilter) ([]*model.Customer, int64, error)
}

var errCustomer360TenantRequired = errors.New("客户查询缺少租户上下文")

type Customer360Service struct {
	sessionRepo  customer360SessionReader
	messageRepo  *repository.SessionMessageRepository
	hubRepo      *repository.MessageHubRepository
	clueRepo     repository.ClueRepository
	orderRepo    repository.OrderRepository
	customerRepo repository.CustomerRepository
	eventRepo    repository.CustomerEventRepository
	companyRepo  repository.CompanyRepository
	permission   customer360PermissionReader
	crmDicts     crmBusinessDictReader

	tagRepo      repository.CustomerTagAssignmentRepository
	userTagRepo  repository.UserTagRepository
	insightRepo  repository.CustomerProfileInsightRepository
	evidenceRepo repository.ProfileTagEvidenceRepository
	rfmRepo      repository.CustomerRFMRepository
	aiTagger     *AITagger
}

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
		hubRepo:      repository.NewMessageHubRepository(),
		clueRepo:     clueRepo,
		orderRepo:    repository.NewOrderRepository(),
		customerRepo: repository.NewCustomerRepository(),
		eventRepo:    repository.NewCustomerEventRepository(),
		companyRepo:  cr,
		permission:   NewCustomerPermissionService(),
		crmDicts:     NewCRMBusinessDictionaryService(),
		tagRepo:      repository.NewCustomerTagAssignmentRepository(),
		userTagRepo:  repository.NewUserTagRepository(),
		insightRepo:  repository.NewCustomerProfileInsightRepository(),
		evidenceRepo: repository.NewProfileTagEvidenceRepository(),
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
	SourceGroupCode      string `json:"source_group_code"`
	CompanyID            *int64 `json:"company_id,omitempty"`
	Industry             string `json:"industry,omitempty"`
	BusinessType         string `json:"business_type,omitempty"`
	RequirementCategory  string `json:"requirement_category,omitempty"`
	OwnerUserID          *uint  `json:"owner_user_id,omitempty"`
	SourceAccountID      string `json:"source_account_id,omitempty"`
	SourceChannel        string `json:"source_channel,omitempty"`
	SourceConversationID string `json:"source_conversation_id,omitempty"`
	SourceMessageID      string `json:"source_message_id,omitempty"`
	FirstTouchAt         string `json:"first_touch_at,omitempty"`
	LastTouchAt          string `json:"last_touch_at,omitempty"`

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
	GroupCode     string `json:"group_code"`
	Status        string `json:"status"`
	MessageCount  int    `json:"message_count"`
	LastMessage   string `json:"last_message"`
	LastMessageAt string `json:"last_message_at"`
	HandlerType   string `json:"handler_type"`
	AgentName     string `json:"agent_name,omitempty"`
	Rating        int    `json:"rating,omitempty"`
}

type MessageHistoryItem struct {
	ID              string  `json:"id"`
	SessionID       string  `json:"session_id"`
	GroupCode       string  `json:"group_code,omitempty"`
	AccountID       string  `json:"account_id,omitempty"`
	ConversationID  string  `json:"conversation_id,omitempty"`
	MessageID       string  `json:"message_id,omitempty"`
	IsOrigin        bool    `json:"is_origin"`
	IsTarget        bool    `json:"is_target"`
	IsGroup         bool    `json:"is_group"`
	GroupID         string  `json:"group_id,omitempty"`
	Direction       string  `json:"direction"`
	Content         string  `json:"content"`
	SenderType      string  `json:"sender_type"`
	SenderID        string  `json:"sender_id,omitempty"`
	SenderName      string  `json:"sender_name"`
	ReplyToEventID  string  `json:"reply_to_event_id,omitempty"`
	ReplyToSeq      int64   `json:"reply_to_seq,omitempty"`
	QuoteAuthorID   string  `json:"quote_author_id,omitempty"`
	QuoteAuthorName string  `json:"quote_author_name,omitempty"`
	ContentType     string  `json:"content_type"`
	CreatedAt       string  `json:"created_at"`
	AIConfidence    float64 `json:"ai_confidence,omitempty"`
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
	OrderID         string     `json:"order_id"`
	Amount          float64    `json:"amount"`
	Status          string     `json:"status"`
	CreatedAt       string     `json:"created_at"`
	ProductName     string     `json:"product_name"`
	GroupCode       string     `json:"group_code"`
	SourceAccountID string     `json:"source_account_id"`
	MatchBasis      string     `json:"match_basis"`
	TotalAmount     int64      `json:"total_amount,omitempty"`
	PayTime         *time.Time `json:"pay_time,omitempty"`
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
	hasTagAssignments  bool
	Tags               []string `json:"tags"`
	Interests          []string `json:"interests"`
	PurchasePower      string   `json:"purchase_power"`
	ActivityLevel      string   `json:"activity_level"`
	RiskLevel          string   `json:"risk_level"`
	PreferredGroupCode string   `json:"preferred_group_code"`
	PreferredTime      string   `json:"preferred_time"`
}

func (s *Customer360Service) GetCustomer360(ctx context.Context, userID string, scope SessionScope) (*Customer360DTO, error) {
	customer, err := s.customerRecordByKey(ctx, userID)
	if err != nil {
		return nil, err
	}
	if customer != nil {
		visible, err := s.visibleCustomerRecord(ctx, customer, scope.UserID)
		if err != nil {
			return nil, err
		}
		return s.buildCustomerRecordView(ctx, visible, true)
	}
	dto := &Customer360DTO{}

	userSessions, err := s.sessionsByUnambiguousUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if len(userSessions) == 0 {
		return nil, ErrCustomerNotFound
	}

	if err := assertSessionsVisible(userSessions, scope); err != nil {
		return nil, err
	}
	userSessions = visibleMessageSessions(userSessions, scope)

	dto.BasicInfo = s.buildBasicInfo(ctx, userSessions)

	dto.SessionStats = s.buildSessionStats(ctx, userSessions)

	dto.SessionHistory = s.buildSessionHistory(ctx, userSessions)

	dto.MessageHistory, err = s.buildMessageHistory(ctx, userSessions, nil)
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
		if scope.UserID != 0 && (cust.CRMOrigins != "" && cust.CRMOrigins != "[]" || sessionScopeRestricted(scope)) {
			visible, err := s.visibleCustomerRecord(ctx, cust, scope.UserID)
			if err != nil {
				return nil, err
			}
			return s.buildCustomerRecordView(ctx, visible, true)
		}
		customerID = cust.ID
		s.applyCustomerSourceToBasicInfo(dto.BasicInfo, cust)
		dto.CompanyRelations = s.buildCompanyRelations(ctx, cust)
	} else {
		dto.CompanyRelations = []*CustomerCompanyRelationDTO{}
	}

	dto.UserProfile = s.buildUserProfile(ctx, userSessions, dto.InteractionStats, dto.OrderInfo, customerID)
	mergeCustomerRecordTags(dto.UserProfile, cust)

	return dto, nil
}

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

func (s *Customer360Service) EnsureCustomerVisibleByKey(ctx context.Context, idKey string, scope SessionScope) error {
	if s == nil || !sessionScopeRestricted(scope) {
		return nil
	}
	customer, err := s.customerRecordByKey(ctx, idKey)
	if err != nil {
		return err
	}
	if customer != nil {
		return s.assertCustomerRecordVisible(ctx, customer, scope.UserID)
	}
	if !sessionScopeRestricted(scope) {
		return nil
	}
	sessions, err := s.resolveSessionsByKey(ctx, idKey)
	if err != nil {
		return err
	}
	return assertSessionsVisible(sessions, scope)
}

func (s *Customer360Service) CustomerTagsByKey(ctx context.Context, idKey string) ([]string, error) {
	tags, _, _, err := s.CustomerTagSourcesByKey(ctx, idKey)
	return tags, err
}

func (s *Customer360Service) CustomerTagSourcesByKey(ctx context.Context, idKey string) ([]string, []string, []string, error) {
	view, err := s.customerTagsByScope(ctx, nil, idKey)
	return view.Tags, view.ProfileTags, view.ManualTags, err
}

type CustomerTagEvidenceView struct {
	Tag            string    `json:"tag"`
	Category       string    `json:"category"`
	Source         string    `json:"source"`
	EvidenceHubIDs []uint    `json:"evidence_hub_ids"`
	EvidenceAt     time.Time `json:"evidence_at,omitempty"`
	PolicyVersion  uint      `json:"policy_version,omitempty"`
	EvidenceStatus string    `json:"evidence_status"`
}

func (s *Customer360Service) CustomerTagEvidenceByKey(ctx context.Context, idKey string) ([]CustomerTagEvidenceView, error) {
	key := strings.TrimSpace(idKey)
	if key == "" || s == nil || s.tagRepo == nil || s.evidenceRepo == nil {
		return []CustomerTagEvidenceView{}, nil
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return nil, errCustomer360TenantRequired
	}
	customer, err := s.resolveCustomerByKey(ctx, key)
	if err != nil {
		return nil, err
	}
	if customer == nil || customer.TenantID != tenant.WriteTenantID(ctx) || customer.MergedIntoID != "" {
		return []CustomerTagEvidenceView{}, nil
	}
	assignments, err := s.tagRepo.ListByCustomerID(ctx, customer.ID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.evidenceRepo.ListEvidenceByCustomer(ctx, customer.ID)
	if err != nil {
		return nil, err
	}
	validEvidence, err := s.evidenceRepo.ValidateStoredEvidence(ctx, evidence)
	if err != nil {
		return nil, err
	}
	evidenceByTag := make(map[string][]*model.ProfileTagEvidence)
	for _, source := range evidence {
		evidenceByTag[source.Tag] = append(evidenceByTag[source.Tag], source)
	}
	result := make([]CustomerTagEvidenceView, 0, len(assignments))
	for _, assignment := range assignments {
		if assignment == nil || strings.TrimSpace(assignment.Tag) == "" {
			continue
		}
		view := CustomerTagEvidenceView{Tag: assignment.Tag, Category: assignment.Category, Source: assignment.Source, EvidenceHubIDs: []uint{}, EvidenceStatus: "legacy_evidence_missing"}
		if assignment.Source == "user" {
			view.EvidenceStatus = "manual"
			result = append(result, view)
			continue
		}
		sourceUnavailable := false
		for _, source := range evidenceByTag[assignment.Tag] {
			if source.AssignmentID != "" && source.AssignmentID != assignment.ID {
				continue
			}
			if !validEvidence[source.ID] {
				sourceUnavailable = true
				continue
			}
			view.EvidenceHubIDs = append(view.EvidenceHubIDs, source.EvidenceHubID)
			if source.ProcessedAt.After(view.EvidenceAt) {
				view.EvidenceAt = source.ProcessedAt
			}
			if source.PolicyVersion > view.PolicyVersion {
				view.PolicyVersion = source.PolicyVersion
			}
		}
		if sourceUnavailable {
			view.EvidenceStatus = "source_unavailable"
		} else if len(view.EvidenceHubIDs) > 0 {
			sort.Slice(view.EvidenceHubIDs, func(left, right int) bool { return view.EvidenceHubIDs[left] < view.EvidenceHubIDs[right] })
			view.EvidenceStatus = "verified"
		}
		result = append(result, view)
	}
	return result, nil
}

func (s *Customer360Service) resolveCustomerByKey(ctx context.Context, key string) (*model.Customer, error) {
	key = strings.TrimSpace(key)
	if key == "" || s == nil || s.customerRepo == nil {
		return nil, nil
	}
	customer, err := s.customerRecordByKey(ctx, key)
	if err != nil || customer != nil {
		return customer, err
	}
	customer, err = s.customerRepo.GetByUnifiedID(ctx, key)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if customer != nil {
		return customer, nil
	}
	if customer = s.findCustomerByUnifiedSuffix(ctx, key); customer != nil {
		return customer, nil
	}
	if s.sessionRepo == nil {
		return nil, nil
	}
	sessions, err := s.sessionRepo.GetByUserID(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, nil
	}
	return s.resolveCustomerForSessions(ctx, sessions), nil
}

func (s *Customer360Service) findCustomerByUnifiedSuffix(ctx context.Context, identifier string) *model.Customer {
	suffix := strings.TrimSpace(identifier)
	if suffix == "" {
		return nil
	}
	cust, err := s.customerRepo.GetByUnifiedID(ctx, "qq:"+suffix)
	if err == nil && cust != nil {
		return cust
	}
	for _, platform := range []string{"wecom", "feishu", "douyin", "xiaohongshu", "xiaohongshu_dm"} {
		if found, ferr := s.customerRepo.GetByUnifiedID(ctx, platform+":"+suffix); ferr == nil && found != nil {
			return found
		}
	}
	return nil
}

func (s *Customer360Service) customerRecordByKey(ctx context.Context, key string) (*model.Customer, error) {
	if s.customerRepo == nil {
		return nil, nil
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return nil, errCustomer360TenantRequired
	}
	customer, err := s.customerRepo.GetByID(ctx, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return customer, err
}

func (s *Customer360Service) assertCustomerRecordVisible(ctx context.Context, customer *model.Customer, userID uint) error {
	_, err := s.visibleCustomerRecord(ctx, customer, userID)
	return err
}

func (s *Customer360Service) visibleCustomerRecord(ctx context.Context, customer *model.Customer, userID uint) (*model.Customer, error) {
	if userID == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	scope, err := s.customerPermissions().Resolve(ctx, userID)
	if err != nil {
		return nil, err
	}
	return (&CustomerPermissionService{}).visibleCustomerOrigin(ctx, scope, customer)
}

func (s *Customer360Service) sessionsByUnambiguousUserID(ctx context.Context, userID string) ([]*model.CustomerSession, error) {
	sessions, err := s.sessionRepo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if _, err := personalWechatSessionIdentity(ctx, sessions); err != nil {
		return nil, nil
	}
	return sessions, nil
}

func legacyWechatSessionKey(customer *model.Customer) string {
	if !strings.HasPrefix(customer.UnifiedID, personalWechatKeyPrefix) || customer.PersonalWXOpenID == "" {
		return ""
	}
	return model.GenerateCustomerUnifiedID(&model.Customer{PersonalWXOpenID: customer.PersonalWXOpenID})
}

func (s *Customer360Service) sessionsForCustomer(ctx context.Context, customer *model.Customer) ([]*model.CustomerSession, error) {
	if legacy := legacyWechatSessionKey(customer); legacy != "" {
		groups, err := s.sessionRepo.ListByOneIDsBatch(ctx, []string{customer.UnifiedID, legacy})
		if err != nil {
			return nil, err
		}
		return s.filterCustomerSessions(ctx, customer, append(groups[customer.UnifiedID], groups[legacy]...))
	}
	sessions, err := s.sessionRepo.GetByOneID(ctx, customer.UnifiedID)
	if err != nil {
		return nil, err
	}
	return s.filterCustomerSessions(ctx, customer, sessions)
}

func (s *Customer360Service) filterCustomerSessions(ctx context.Context, customer *model.Customer, sessions []*model.CustomerSession) ([]*model.CustomerSession, error) {
	personal := isPersonalWechatPlatform(customer.SourceChannel) || isPersonalWechatKey(customer.UnifiedID)
	matched := make([]*model.CustomerSession, 0, len(sessions))
	for _, session := range sessions {
		sessionPlatform, sessionPersonal := personalWechatSessionPlatform(session)
		if !personal {
			if !sessionPersonal {
				matched = append(matched, session)
			}
			continue
		}
		identity, err := newPersonalWechatIdentity(ctx, session.TenantID, sessionPlatform, session.AccountID, session.UserID)
		if err != nil || !identity.matches(customer) {
			continue
		}
		if len(matched) == 0 {
			if owns, err := identity.ownsHistory(ctx, s.customerRepo, customer); err != nil || !owns {
				return nil, err
			}
		}
		matched = append(matched, session)
	}
	if len(matched) > 1 && legacyWechatSessionKey(customer) != "" {
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.Before(matched[j].CreatedAt) })
	}
	return matched, nil
}

func (s *Customer360Service) resolveSessionsByKey(ctx context.Context, idKey string) ([]*model.CustomerSession, error) {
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
		return s.sessionsByUnambiguousUserID(ctx, idKey)
	}
	return s.sessionsForCustomer(ctx, cust)
}

func (s *Customer360Service) GetCustomer360ByCustomerID(ctx context.Context, customerID string) (*Customer360DTO, error) {
	return s.getCustomer360ByCustomerID(ctx, nil, customerID)
}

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

	if scope != nil {
		cust, err = (&CustomerPermissionService{}).visibleCustomerOrigin(ctx, *scope, cust)
		if err != nil {
			return nil, err
		}
	}
	return s.buildCustomerRecordView(ctx, cust, scope != nil)
}

func customerSessionIdentity(ctx context.Context, customer *model.Customer) (*model.Customer, error) {
	if customer == nil || !customer.CRMProjected {
		return customer, nil
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return nil, err
	}
	bound := *customer
	bound.UnifiedID = origins[0].UnifiedID
	return &bound, nil
}

func customerProfileKey(customer *model.Customer) string {
	if customer == nil || customer.CRMProjected {
		return ""
	}
	return customer.ID
}

func (s *Customer360Service) buildCustomerRecordView(ctx context.Context, cust *model.Customer, includeChannelHistory bool) (*Customer360DTO, error) {
	dto := &Customer360DTO{}
	identity, err := customerSessionIdentity(ctx, cust)
	if err != nil {
		return nil, err
	}
	sessions, err := s.sessionsForCustomer(ctx, identity)
	if err != nil {
		return nil, err
	}

	if includeChannelHistory {
		sessions = customerSourceSessions(identity, sessions)
	}
	dto.BasicInfo = s.buildBasicInfoFromCustomer(cust, sessions)
	dto.CompanyRelations = s.buildCompanyRelations(ctx, cust)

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
		dto.ClueInfo, _ = s.assembleClueInfo(ctx, append(accountIDs, identityKeys...), identity)
	}
	dto.OrderInfo, err = s.assembleOrderInfo(ctx, customerOrderSessions(identity, sessions))
	if err != nil {
		logger.Warnf("[customer-360] order summary unavailable: %v", err)
	}

	dto.SessionStats = s.buildSessionStats(ctx, sessions)
	if dto.SessionStats == nil {
		dto.SessionStats = &SessionStatistics{}
	}
	dto.SessionHistory = s.buildSessionHistory(ctx, sessions)
	var channelCustomer *model.Customer
	if includeChannelHistory {
		channelCustomer = cust
	}
	dto.MessageHistory, err = s.buildMessageHistory(ctx, sessions, channelCustomer)
	if err != nil {
		logger.Warnf("[customer-360] buildCustomerRecordView: buildMessageHistory failed: %v", err)
	}
	dto.InteractionStats = s.buildInteractionStats(ctx, sessions)

	dto.UserProfile = s.buildUserProfile(ctx, sessions, dto.InteractionStats, dto.OrderInfo, customerProfileKey(cust))
	mergeCustomerRecordTags(dto.UserProfile, cust)

	return dto, nil
}

func (s *Customer360Service) buildBasicInfoFromCustomer(cust *model.Customer, sessions []*model.CustomerSession) *CustomerBasicInfo {
	info := &CustomerBasicInfo{
		UserID:               cust.ID,
		UserName:             cust.Name,
		UserPhone:            cust.Phone,
		UserEmail:            cust.Email,
		CompanyID:            cust.CompanyID,
		Industry:             cust.Industry,
		BusinessType:         cust.BusinessType,
		RequirementCategory:  cust.RequirementCategory,
		OwnerUserID:          cust.OwnerUserID,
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
		info.SourceGroupCode = cust.UnifiedID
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
			info.SourceGroupCode = sessions[0].GroupCode
		} else {
			info.SourceGroupCode = info.SourceChannel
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
		info.SourceGroupCode = info.SourceChannel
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
	if info.Industry == "" {
		info.Industry = cust.Industry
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
		info.SourceGroupCode = info.SourceChannel
	}
}

func (s *Customer360Service) buildCompanyRelations(ctx context.Context, customer *model.Customer) []*CustomerCompanyRelationDTO {
	customerID := customer.ID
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
		if customer.CRMProjected && (rel.SourceAccountID == "" || rel.SourceAccountID != customer.SourceAccountID) {
			continue
		}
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
		UserID:          first.UserID,
		UserName:        first.UserName,
		UserAvatar:      first.UserAvatar,
		UserPhone:       first.UserPhone,
		UserEmail:       first.UserEmail,
		FirstSeenAt:     firstSeenAt,
		LastSeenAt:      lastSeenAt,
		SourceGroupCode: string(first.GroupCode),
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
			GroupCode:    string(session.GroupCode),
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

func (s *Customer360Service) buildMessageHistory(ctx context.Context, sessions []*model.CustomerSession, customer *model.Customer) ([]*MessageHistoryItem, error) {
	origin, err := s.verifiedMessageOrigin(ctx, customer)
	if err != nil {
		return nil, err
	}
	page, err := s.readCustomerMessagePage(ctx, sessions, origin, nil, "", CustomerMessageQuery{Limit: 50})
	if err != nil {
		return nil, err
	}
	return page.MessageHistory, nil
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

	return s.assembleClueInfo(ctx, []string{accountID, userPhone, userEmail}, nil)
}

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

func customerClueMatches(customer *model.Customer, clue *model.Clue) bool {
	if customer == nil {
		return true
	}
	if clue.OneID != "" && clue.OneID != customer.UnifiedID || clue.SourceAccountID != "" && clue.SourceAccountID != customer.SourceAccountID {
		return false
	}
	return !customer.CRMProjected || clue.SourceAccountID != "" && clue.OneID != ""
}

func (s *Customer360Service) assembleClueInfo(ctx context.Context, keys []string, customer *model.Customer) (*ClueInfo, error) {
	clues, err := s.clueRepo.ListByAccounts(ctx, keys)
	if err != nil {
		return nil, err
	}

	for len(clues) > 0 && !customerClueMatches(customer, clues[0]) {
		clues = clues[1:]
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
	var matched []*model.CustomerSession
	for _, session := range userSessions {
		if session != nil && session.UserID == userID && userID != "" {
			matched = append(matched, session)
		}
	}
	return s.assembleOrderInfo(ctx, matched)
}

func (s *Customer360Service) assembleOrderInfo(ctx context.Context, sessions []*model.CustomerSession) (*OrderInfo, error) {
	byAccount, err := s.sessionOrderMap(ctx, sessions)
	if err != nil {
		return nil, err
	}
	return verifiedPlatformOrders(sessions, byAccount), nil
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
		platformCount[string(session.GroupCode)]++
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
	wechat, err := personalWechatSessionIdentity(ctx, sessions)
	if err != nil {
		return nil
	}
	if wechat != nil {
		customer, err := wechat.find(ctx, s.customerRepo)
		if err != nil {
			return nil
		}
		return customer
	}
	var phone, email, userID, oneID, platform, accountID string
	for _, sess := range sessions {
		if sess.UserID == sessions[0].UserID {
			phone, email = sess.UserPhone, sess.UserEmail
			userID, oneID, platform, accountID = sess.UserID, sess.OneID, string(sess.GroupCode), sess.AccountID
			break
		}
	}
	if phone == "" && email == "" {
		seen := make(map[string]struct{}, 6)
		for _, key := range []string{
			userID,
			oneID,
			platform + ":" + userID,
			platform + ":" + oneID,
			"lm:" + platform + ":" + accountID + ":" + userID,
			"lm:" + platform + ":" + accountID + ":" + oneID,
		} {
			key = strings.TrimSpace(key)
			if key == "" || key == ":" || isPersonalWechatKey(key) {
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
			profile.PreferredGroupCode = platform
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
			profile.hasTagAssignments = len(assignments) != 0
			assignments = crmProfileAssignments(assignments)
			sort.SliceStable(assignments, func(i, j int) bool {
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

func (s *Customer360Service) GetCustomerEventsScoped(ctx context.Context, customerID string, limit int, actor SessionScope) ([]*model.CustomerEvent, error) {
	customer, err := s.customerRecordByKey(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if customer != nil {
		visible, err := s.visibleCustomerRecord(ctx, customer, actor.UserID)
		if err != nil {
			return nil, err
		}
		if visible.CRMProjected {
			return []*model.CustomerEvent{}, nil
		}
	} else if err := s.EnsureCustomerVisibleByKey(ctx, customerID, actor); err != nil {
		return nil, err
	}
	return s.GetCustomerEvents(ctx, customerID, limit)
}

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
	customer, err := s.customerRecordByKey(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if customer != nil {
		if events == nil {
			events = []*model.CustomerEvent{}
		}
		return events, nil
	}
	sessions, err := s.sessionsByUnambiguousUserID(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrCustomerNotFound
	}
	return events, nil
}

func (s *Customer360Service) GetCustomerOrders(ctx context.Context, customerID string, limit int) ([]*OrderItem, error) {
	var sessions []*model.CustomerSession
	cust, err := s.customerRepo.GetByID(ctx, customerID)
	switch {
	case err == nil && cust != nil:
		sessions, err = s.sessionsForCustomer(ctx, cust)
		if err != nil {
			return nil, err
		}
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, err
	default:
		sessions, err = s.sessionsByUnambiguousUserID(ctx, customerID)
		if err != nil {
			return nil, err
		}
		if len(sessions) == 0 {
			return nil, ErrCustomerNotFound
		}
	}
	orderInfo, err := s.assembleOrderInfo(ctx, sessions)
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

func (s *Customer360Service) customerPermissions() customer360PermissionReader {
	if s.permission != nil {
		return s.permission
	}
	return NewCustomerPermissionService()
}

func (s *Customer360Service) GetCustomerListScoped(ctx context.Context, page, pageSize int, filters map[string]string, userID uint) (map[string]*Customer360DTO, int64, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return nil, 0, errCustomer360TenantRequired
	}
	permission := s.customerPermissions()
	scope, err := permission.Resolve(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if !scope.AllAccounts && scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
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
	filter, err := permission.customerListFilter(ctx, scope, s.crmDicts, filters, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	profileFilters := map[string]string{
		"group_code": filters["group_code"], "activity_level": filters["activity_level"],
		"purchase_power": filters["purchase_power"], "source_channel": filters["source_channel"],
	}
	if !customerFiltersNeedPostFilter(profileFilters) {
		customers, total, err := permission.ListScoped(ctx, scope, filter)
		if err != nil {
			return nil, 0, err
		}
		result, err := s.assembleCustomerRecordList(ctx, customers)
		return result, total, err
	}
	matched := make(map[string]*Customer360DTO)
	const batchSize = 100
	for candidatePage := 1; ; candidatePage++ {
		filter.Page, filter.PageSize = candidatePage, batchSize
		customers, total, err := permission.ListScoped(ctx, scope, filter)
		if err != nil {
			return nil, 0, err
		}
		candidates, err := s.assembleCustomerRecordList(ctx, customers)
		if err != nil {
			return nil, 0, err
		}
		for customerID, dto := range candidates {
			if matchesCustomerFilters(dto, profileFilters) {
				matched[customerID] = dto
			}
		}
		if int64(candidatePage)*batchSize >= total || len(customers) == 0 {
			break
		}
	}
	result, total := paginateCustomerResults(matched, page, pageSize)
	return result, total, nil
}

func (s *Customer360Service) assembleCustomerRecordList(ctx context.Context, customers []*model.Customer) (map[string]*Customer360DTO, error) {
	result := make(map[string]*Customer360DTO, len(customers))
	if len(customers) == 0 {
		return result, nil
	}
	oneIDs := make([]string, 0, len(customers))
	identities := make(map[string]*model.Customer, len(customers))
	for _, customer := range customers {
		identity, err := customerSessionIdentity(ctx, customer)
		if err != nil {
			return nil, err
		}
		identities[customer.ID] = identity
		if identity.UnifiedID != "" {
			oneIDs = append(oneIDs, identity.UnifiedID)
		}
		if legacy := legacyWechatSessionKey(customer); legacy != "" {
			oneIDs = append(oneIDs, legacy)
		}
	}
	sessionsByOneID, err := s.sessionRepo.ListByOneIDsBatch(ctx, oneIDs)
	if err != nil {
		return nil, err
	}
	sessionIDs := make([]string, 0)
	accountIDs := make([]string, 0)
	identityKeys := make([]string, 0)
	visibleSessions := make(map[string][]*model.CustomerSession, len(customers))
	for _, customer := range customers {
		identity := identities[customer.ID]
		candidates := sessionsByOneID[identity.UnifiedID]
		if legacy := legacyWechatSessionKey(customer); legacy != "" {
			candidates = append(candidates, sessionsByOneID[legacy]...)
		}
		var sessions []*model.CustomerSession
		if isPersonalWechatPlatform(customer.SourceChannel) || isPersonalWechatKey(customer.UnifiedID) {
			sessions, err = s.filterCustomerSessions(ctx, customer, candidates)
			if err != nil {
				return nil, err
			}
		} else {
			sessions = customerSourceSessions(identity, candidates)
		}
		visibleSessions[customer.ID] = sessions
		for _, session := range sessions {
			if session.SessionID != "" {
				sessionIDs = append(sessionIDs, session.SessionID)
			}
			if session.AccountID != "" {
				accountIDs = append(accountIDs, session.AccountID)
			}
			if session.UserPhone != "" {
				identityKeys = append(identityKeys, session.UserPhone)
			}
			if session.UserEmail != "" {
				identityKeys = append(identityKeys, session.UserEmail)
			}
		}
	}
	messageMap := make(map[string][]*model.SessionMessage)
	if len(sessionIDs) > 0 {
		messageMap, err = s.messageRepo.ListBySessionIDsBatch(ctx, sessionIDs, 100)
		if err != nil {
			logger.Warnf("[customer-360] assembleCustomerRecordList: list messages failed: %v", err)
		}
	}
	clueMap := s.indexCluesByAccount(ctx, append(accountIDs, identityKeys...))
	var orderSessions []*model.CustomerSession
	for _, sessions := range visibleSessions {
		orderSessions = append(orderSessions, sessions...)
	}
	orderMap, err := s.sessionOrderMap(ctx, orderSessions)
	if err != nil {
		logger.Warnf("[customer-360] assembleCustomerRecordList: list orders failed: %v", err)
	}
	for _, customer := range customers {
		result[customer.ID] = s.assembleCustomer360DTO(ctx, visibleSessions[customer.ID], messageMap, clueMap, orderMap, customer)
	}
	return result, nil
}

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

	orderMap, orderListErr := s.sessionOrderMap(ctx, sessions)
	if orderListErr != nil {
		logger.Warnf("[customer-360] GetCustomerList: list orders failed: %v", orderListErr)
	}

	result := make(map[string]*Customer360DTO, len(userSessionsMap))
	for userID, userSessions := range userSessionsMap {
		if _, err := personalWechatSessionIdentity(ctx, userSessions); err != nil {
			continue
		}
		dto := s.assembleCustomer360DTO(ctx, userSessions, messageMap, clueMap, orderMap, nil)
		if dto == nil {
			continue
		}
		result[userID] = dto
	}
	return result
}

func customerFiltersNeedPostFilter(filters map[string]string) bool {
	for _, k := range []string{"group_code", "activity_level", "purchase_power", "source_channel", "source_account_id", "company_id", "industry"} {
		if strings.TrimSpace(filters[k]) != "" {
			return true
		}
	}
	return false
}

func matchesCustomerFilters(dto *Customer360DTO, filters map[string]string) bool {
	if len(filters) == 0 {
		return true
	}
	if want := strings.TrimSpace(filters["group_code"]); want != "" {
		got := ""
		if dto.BasicInfo != nil {
			got = dto.BasicInfo.SourceGroupCode
		}
		if !sourcechannel.GroupMatches(got, want) {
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
				got = dto.BasicInfo.SourceGroupCode
			}
		}
		if !sourcechannel.GroupMatches(got, want) {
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
	if dto.BasicInfo != nil && strings.EqualFold(strings.TrimSpace(dto.BasicInfo.Industry), want) {
		return true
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
	cust *model.Customer,
) *Customer360DTO {
	if len(userSessions) == 0 && cust == nil {
		return nil
	}
	dto := &Customer360DTO{}
	dto.BasicInfo = s.buildBasicInfo(ctx, userSessions)
	if cust != nil {
		dto.BasicInfo = s.buildBasicInfoFromCustomer(cust, userSessions)
	}
	dto.SessionStats = s.buildSessionStats(ctx, userSessions)
	if dto.SessionStats == nil {
		dto.SessionStats = &SessionStatistics{}
	}
	dto.SessionHistory = s.buildSessionHistory(ctx, userSessions)
	identity, err := customerSessionIdentity(ctx, cust)
	if err != nil {
		return nil
	}
	dto.MessageHistory = customerMessageHistory(customerSourceSessions(identity, userSessions), messageMap)
	dto.ClueInfo = s.buildClueInfoFromMap(userSessions, clueMap, identity)
	dto.OrderInfo = s.buildOrderInfoFromMap(customerOrderSessions(identity, userSessions), orderMap)
	dto.InteractionStats = s.buildInteractionStats(ctx, userSessions)

	if cust == nil {
		cust = s.resolveCustomerForSessions(ctx, userSessions)
	}
	customerID := ""
	if cust != nil {
		customerID = customerProfileKey(cust)
		s.applyCustomerSourceToBasicInfo(dto.BasicInfo, cust)
		dto.CompanyRelations = s.buildCompanyRelations(ctx, cust)
	} else {
		dto.CompanyRelations = []*CustomerCompanyRelationDTO{}
	}
	dto.UserProfile = s.buildUserProfile(ctx, userSessions, dto.InteractionStats, dto.OrderInfo, customerID)
	mergeCustomerRecordTags(dto.UserProfile, cust)
	return dto
}

func mergeCustomerRecordTags(profile *UserProfile, customer *model.Customer) {
	if profile == nil || customer == nil {
		return
	}
	if !profile.hasTagAssignments && len(profile.Tags) == 0 {
		profile.Tags = parseCustomerTags(customer.Tags)
	}
	if !customer.CRMProjected {
		return
	}
	allowed := model.ParseCRMTags(customer.Tags)
	visible := make([]string, 0, len(profile.Tags))
	for _, tag := range profile.Tags {
		if containsCRMString(allowed, tag) {
			visible = append(visible, tag)
		}
	}
	profile.Tags = visible
	profile.Interests = []string{}
}

func (s *Customer360Service) buildClueInfoFromMap(userSessions []*model.CustomerSession, clueMap map[string][]*model.Clue, customer *model.Customer) *ClueInfo {
	if len(userSessions) == 0 {
		return nil
	}
	first := userSessions[0]
	keys := []string{first.AccountID, first.UserPhone, first.UserEmail}
	var latest *model.Clue
	for _, k := range keys {
		for _, c := range clueMap[k] {
			if !customerClueMatches(customer, c) {
				continue
			}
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
	return verifiedPlatformOrders(userSessions, orderMap)
}

type Customer360ServiceForTest struct {
	SessionRepo *repository.CustomerSessionRepository
	MessageRepo *repository.SessionMessageRepository
	ClueRepo    repository.ClueRepository
	OrderRepo   repository.OrderRepository
}

func (s *Customer360ServiceForTest) GetCustomer360(ctx context.Context, userID string, scope SessionScope) (*Customer360DTO, error) {
	realService := &Customer360Service{
		sessionRepo: s.SessionRepo,
		messageRepo: s.MessageRepo,
		clueRepo:    s.ClueRepo,
		orderRepo:   s.OrderRepo,
	}
	return realService.GetCustomer360(ctx, userID, scope)
}

func (s *Customer360ServiceForTest) GetCustomerList(ctx context.Context, page, pageSize int, filters map[string]string, scope SessionScope) (map[string]*Customer360DTO, int64, error) {
	realService := &Customer360Service{
		sessionRepo: s.SessionRepo,
		messageRepo: s.MessageRepo,
		clueRepo:    s.ClueRepo,
		orderRepo:   s.OrderRepo,
	}
	return realService.GetCustomerList(ctx, page, pageSize, filters, scope)
}
