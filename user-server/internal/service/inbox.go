package service

import (
	"context"

	"crypto/sha256"

	"encoding/hex"

	"encoding/json"

	"errors"

	"fmt"

	"strconv"

	"strings"

	"sync"

	"unicode"

	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/text"

	"hivemtk-user/internal/repository"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"sort"

	"gorm.io/gorm"
)

var (
	ErrInboxEmptyMerchant = errors.New("user_id is required")

	ErrInboxInvalidCustomer = errors.New("invalid customer_id")

	ErrInboxInvalidAssignTo = errors.New("invalid assign_to")

	ErrInboxInvalidAction = errors.New("invalid assignment action")

	ErrInboxConversationMissing = errors.New("conversation not found")

	ErrInboxMessageMissing = errors.New("message not found")

	ErrInboxRepoNotReady = errors.New("inbox repository not ready")
)

const (
	InboxStatusUnread = "unread"

	InboxStatusOpen = "open"

	InboxStatusAssigned = "assigned"

	InboxStatusClosed = "closed"
)

const InboxOverdueThreshold = 30 * time.Minute

const (
	ReconcileModeUnread = "unread"

	ReconcileModeOverdue = "overdue"

	ReconcileModeBackfill = "backfill"
)

const (
	InboxActionAssign = "assign"

	InboxActionReassign = "reassign"

	InboxActionRelease = "release"

	InboxActionClose = "close"

	InboxActionReopen = "reopen"
)

const (
	InboxAssignToHuman = "human"

	InboxAssignToSOP = "sop"

	InboxAssignToAI = "ai"
)

const (
	InboxFromCustomer = "customer"

	InboxFromStaff = "staff"

	InboxFromAI = "ai"
)

// inboxCustomerIDMaxLen 与 inbox_conversations.customer_id 的 varchar(64) 对齐
// （v3.22.0 把全库 customer_id 收敛为 64，schema 不再单独放宽）。
const inboxCustomerIDMaxLen = 64

// inboxCustomerIDDigestLen 是折叠后缀里保留的十六进制摘要字符数：
// 16 字符（64 bit）足以区分同前缀的不同客户，同时给原文前缀留 47 字符。
const inboxCustomerIDDigestLen = 16

// normalizeInboxCustomerID 把超出列宽的客户标识折叠成稳定摘要。
//
// 抖音单聊的对方标识是 sec_uid（76 字符），直接写 varchar(64) 会在首条消息
// 入库时 22001，ingest 逐条回 INGRESS_FAILED，客户消息永远进不来、后台也看不到
// 该会话。这里做的是「稳定折叠」而不是截断：前缀 + 原文摘要，同一个标识每次映射
// 到同一个值（会话聚合不串），不同标识不会因为前 64 字符相同而合并。
func normalizeInboxCustomerID(id string) string {
	if len(id) <= inboxCustomerIDMaxLen {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	// 摘要后缀固定 inboxCustomerIDDigestLen 个十六进制字符：留够区分度，
	// 又保证前缀部分至少还有余量，64 字符内一定放得下「前 len(suffix) 的负值」分支。
	suffix := "#" + hex.EncodeToString(sum[:])[:inboxCustomerIDDigestLen]
	return id[:inboxCustomerIDMaxLen-len(suffix)] + suffix
}

func inboxCustomerID(msg *model.MessageHub) string {
	if msg == nil {
		return ""
	}
	if msg.IsGroup && msg.ConversationID != "" {
		return normalizeInboxCustomerID(msg.ConversationID)
	}
	if msg.ConversationID != "" {
		if msg.SenderID != "" && strings.HasPrefix(msg.SenderID, msg.ConversationID+" ") {
			return normalizeInboxCustomerID(msg.ConversationID)
		}
		if msg.ReceiverID != "" && strings.HasPrefix(msg.ReceiverID, msg.ConversationID+" ") {
			return normalizeInboxCustomerID(msg.ConversationID)
		}
	}
	if msg.Direction == "outbound" {
		if msg.ReceiverID != "" {
			return normalizeInboxCustomerID(msg.ReceiverID)
		}
		return normalizeInboxCustomerID(msg.SenderID)
	}
	return normalizeInboxCustomerID(msg.SenderID)
}

func inboxCustomerName(msg *model.MessageHub) string {
	// 群聊的展示对象是群，不是最后一个发言人；私聊才用发送者昵称。
	if msg.IsGroup {
		if peer := inboxPeerName(msg); peer != "" {
			return peer
		}
		if group := inboxGroupName(msg); group != "" {
			return group
		}
		return humanConversationTitle(msg.ConversationID)
	}
	name := msg.SenderName
	if name == "" {
		name = inboxPeerName(msg)
	}
	if name == "" && inboxCustomerID(msg) == msg.ConversationID {
		name = humanConversationTitle(msg.ConversationID)
	}
	return name
}

func inboxPeerName(msg *model.MessageHub) string {
	if msg == nil || msg.Extra == nil {
		return ""
	}
	peer, _ := msg.Extra["ctx.peer_name"].(string)
	return strings.TrimSpace(peer)
}

func inboxGroupName(msg *model.MessageHub) string {
	if msg == nil || msg.Extra == nil {
		return ""
	}
	group, _ := msg.Extra["group_name"].(string)
	return strings.TrimSpace(group)
}

// inboxCustomerAvatar 会话列表客户头像（M-2 客户头像链路，2026-11-11）：
// 与 inboxCustomerName 同语义 —— 直接取消息行 sender_avatar（桥端 1v1 抓「对方」头像，
// 群聊/抓不到为空）；仓储层按 firstNonEmpty「新值优先、空值保旧」刷新，出站行空头像不会清掉已有值。
func inboxCustomerAvatar(msg *model.MessageHub) string {
	return msg.SenderAvatar
}

func cleanConversationTitle(convID string) string {
	if convID == "" {
		return ""
	}
	if strings.HasPrefix(convID, "conv:") {
		return strings.TrimPrefix(convID, "conv:")
	}
	return convID
}

// humanConversationTitle 只接受可读的会话标题。平台会话键（0|com.tencent...）
// 和哈希/十六进制 ID 不是展示名，返回空让仓储保留已有名称，避免把群名覆盖成 ID。
func humanConversationTitle(convID string) string {
	title := cleanConversationTitle(convID)
	if title == "" || strings.Contains(title, "|") || strings.HasPrefix(title, "g:") {
		return ""
	}
	hexOnly := len(title) >= 16
	for _, r := range title {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			hexOnly = false
			break
		}
	}
	if hexOnly {
		return ""
	}
	return title
}

const InboxDefaultStaffLoadLimit = 30

// Deprecated: unified_inbox 内存收件箱已废弃，建议通过 inbox_ingress / message_hub 统一入口。
// 本结构体保留以兼容 legacy 调用方，新功能请直接调用 repository 层。
// InboxStaffLookup 收件箱分配所需的员工最小读口（生产为 SystemUserRepository）。
type InboxStaffLookup interface {
	GetByID(ctx context.Context, id uint) (*model.SystemUser, error)
	GetByUsername(ctx context.Context, username string) (*model.SystemUser, error)
}

type InboxService struct {
	inboxRepo      *repository.InboxConversationRepository
	assignmentRepo *repository.InboxAssignmentRepository
	hubRepo        *repository.MessageHubRepository
	sessionMsgRepo *repository.SessionMessageRepository
	sessionRepo    *repository.CustomerSessionRepository
	customerRepo   repository.CustomerRepository
	staffRepo      InboxStaffLookup
	mu             sync.RWMutex

	staffLoadCache map[string]int
}

func NewInboxService() *InboxService {
	// 与原 WithDB 语义一致：全局无 DB 时 repo 留 nil，读路径返回空（单测 NilDB 家族依赖此行为）。
	// AV-04c 批次6：句柄判断收回 repository.DBReady() 探针，四个仓储走无参构造
	// 在仓储包内捕获全局句柄——连接与原「取一次句柄传四个 WithDB」完全一致。
	var inboxRepo *repository.InboxConversationRepository
	var assignmentRepo *repository.InboxAssignmentRepository
	var hubRepo *repository.MessageHubRepository
	var sessionMsgRepo *repository.SessionMessageRepository
	var sessionRepo *repository.CustomerSessionRepository
	var customerRepo repository.CustomerRepository
	var staffRepo InboxStaffLookup
	if repository.DBReady() {
		inboxRepo = repository.NewInboxConversationRepository()
		assignmentRepo = repository.NewInboxAssignmentRepository()
		hubRepo = repository.NewMessageHubRepository()
		sessionMsgRepo = repository.NewSessionMessageRepository()
		sessionRepo = repository.NewCustomerSessionRepository()
		customerRepo = repository.NewCustomerRepository()
		staffRepo = repository.NewSystemUserRepository()
	}
	return &InboxService{
		inboxRepo:      inboxRepo,
		assignmentRepo: assignmentRepo,
		hubRepo:        hubRepo,
		sessionMsgRepo: sessionMsgRepo,
		sessionRepo:    sessionRepo,
		customerRepo:   customerRepo,
		staffRepo:      staffRepo,
		staffLoadCache: make(map[string]int),
	}
}

func (s *InboxService) ResolveCustomerSessionReplyTarget(ctx context.Context, session *model.CustomerSession) (*model.MessageHub, error) {
	if s == nil || s.inboxRepo == nil || s.hubRepo == nil || session == nil {
		return nil, errors.New("外部渠道回复目标无法确认")
	}
	channel, supported := mapInboxPlatformToChannel(session.Platform)
	if !supported || session.AccountID == "" || session.SessionID == "" {
		return nil, errors.New("外部渠道回复平台或账号无效")
	}
	if tenantID := tenant.WriteTenantID(ctx); tenantID == 0 || tenantID != session.TenantID || tenant.IsSystemScope(ctx) {
		return nil, errors.New("外部渠道回复租户不匹配")
	}
	customerIDs := []string{strings.TrimSpace(session.UserID), strings.TrimSpace(session.OneID)}
	seen := make(map[string]struct{}, len(customerIDs))
	for _, customerID := range customerIDs {
		if customerID == "" {
			continue
		}
		if _, exists := seen[customerID]; exists {
			continue
		}
		seen[customerID] = struct{}{}
		conv, err := s.inboxRepo.FindByPlatformAccountCustomer(ctx, string(session.Platform), session.AccountID, customerID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, err
		}
		if conv == nil || conv.Platform != string(session.Platform) || conv.AccountID != session.AccountID || conv.CustomerID == "" || conv.ConversationID == "" {
			continue
		}
		sessionMatchesConversation := false
		for _, candidate := range InboxSessionIDCandidates(conv.Platform, conv.AccountID, conv.CustomerID, conv.ConversationID) {
			if candidate == session.SessionID {
				sessionMatchesConversation = true
				break
			}
		}
		if !sessionMatchesConversation {
			continue
		}
		inbound, err := s.hubRepo.GetLastInboundInScope(ctx, string(channel), session.AccountID, conv.ConversationID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, err
		}
		if inbound == nil || inbound.TenantID != session.TenantID || inbound.Platform != string(channel) || inbound.AccountID != session.AccountID || inbound.ConversationID != conv.ConversationID || inbound.Direction != "inbound" || inbound.IsGroup || hubDirectionUnverified(inbound) || hubIsBridgeHistoryRow(inbound) || strings.TrimSpace(inbound.SenderID) == "" || inboxCustomerID(inbound) != conv.CustomerID {
			continue
		}
		target := *inbound
		return &target, nil
	}
	return nil, errors.New("未找到可唯一确认的私聊收件人")
}

type InboxQuery struct {
	Platform    string
	AccountID   string
	CustomerID  string
	Keyword     string
	Status      string
	AssignedTo  string
	AssignedSOP uint
	Pinned      *bool
	Starred     *bool
	Muted       *bool
	Page        int
	PageSize    int
	OrderBy     string
	// Filter 语义筛选（specs/024 T604）：awaiting_first_reply = 客户在等、我们还没回。
	Filter string
	// T10 会话类型（"single" | "group"）与用户昵称（CRM 绑定人）筛选。
	ConversationType string
	Nickname         string
	// Grouped=true 时服务端先折叠群聊再分页，避免同一群跨页重复出现为多张卡。
	Grouped bool
}

type InboxAssignRequest struct {
	ConversationID uint
	Action         string
	ToType         string
	ToUserID       string
	ToSOPID        uint
	OperatorID     string
	Remark         string
}

type InboxStats struct {
	Total        int64            `json:"total"`
	Unread       int64            `json:"unread"`
	Open         int64            `json:"open"`
	Assigned     int64            `json:"assigned"`
	Closed       int64            `json:"closed"`
	ByPlatform   map[string]int64 `json:"by_platform"`
	ByAssignedTo map[string]int64 `json:"by_assigned_to"`
	OverdueCount int64            `json:"overdue_count"`
}

type ConversationKey struct {
	Platform   string
	AccountID  string
	CustomerID string
}

func (k ConversationKey) Key(ctx context.Context) string {
	return k.Platform + "|" + k.AccountID + "|" + k.CustomerID
}

func (s *InboxService) UpsertFromMessage(ctx context.Context, msg *model.MessageHub) error {
	if msg == nil {
		return nil
	}
	_, err := s.UpsertFromHubMessage(ctx, msg)
	return err
}

func (s *InboxService) UpsertFromHubMessage(ctx context.Context, msg *model.MessageHub) (*model.InboxConversation, error) {
	if s.inboxRepo == nil {
		return nil, nil
	}
	if msg == nil {
		return nil, nil
	}
	if err := s.upsertInternal(ctx, msg); err != nil {
		return nil, err
	}
	cid := inboxCustomerID(msg)
	conv, err := s.inboxRepo.FindByPlatformAccountCustomer(ctx, msg.Platform, msg.AccountID, cid)
	if err != nil {
		return nil, err
	}
	s.ensureCustomerFromHub(ctx, msg)
	return conv, nil
}

// messageClientSeq 返回可写入收件箱尾部的客户端自然序号；0/旧客户端返回 nil，
// 排序回落到 last_message_at + id，避免把无序号的历史行当成"最新序号 0"。
func messageClientSeq(msg *model.MessageHub) *int64 {
	if msg == nil || msg.ClientSeq == nil || *msg.ClientSeq <= 0 {
		return nil
	}
	v := *msg.ClientSeq
	return &v
}

func (s *InboxService) UpsertFromHubMessageTx(ctx context.Context, msg *model.MessageHub, hubRepo *repository.MessageHubRepository) (*model.InboxConversation, error) {
	if s.inboxRepo == nil || msg == nil {
		return nil, nil
	}
	if hubRepo == nil {
		return s.UpsertFromHubMessage(ctx, msg)
	}
	if msg.Platform == "" || msg.AccountID == "" {
		return nil, ErrInboxEmptyMerchant
	}
	customerID := inboxCustomerID(msg)
	if customerID == "" {
		return nil, ErrInboxInvalidCustomer
	}
	now := time.Now()
	lastMsgAt := msg.SentAt
	if lastMsgAt.IsZero() {
		lastMsgAt = now
	}
	// 预览按 200 字节上限，但必须回退到 rune 边界：s[:200] 会把 CJK 切半，
	// PG 22021 会让整笔入站事务回滚（S085-01 P0）。
	preview := text.TruncateUTF8Bytes(msg.Content, 200)
	from := InboxFromCustomer
	if msg.Direction == "outbound" {
		if msg.IsAIReply {
			from = InboxFromAI
		} else {
			from = InboxFromStaff
		}
	}
	input := repository.UpsertFromMessageInput{
		Platform:           msg.Platform,
		AccountID:          msg.AccountID,
		CustomerID:         customerID,
		CustomerName:       inboxCustomerName(msg),
		CustomerAvatar:     inboxCustomerAvatar(msg),
		ConversationID:     msg.ConversationID,
		LastMessageID:      msg.ID,
		LastMessagePreview: preview,
		LastMessageAt:      lastMsgAt,
		LastMessageSeq:     messageClientSeq(msg),
		LastMessageFrom:    from,
	}
	if err := hubRepo.CreateWithInboxTx(ctx, msg, s.inboxRepo, input); err != nil {
		return nil, err
	}
	conv, err := s.inboxRepo.FindByPlatformAccountCustomer(ctx, msg.Platform, msg.AccountID, customerID)
	if err != nil {
		return nil, err
	}
	s.ensureCustomerFromHub(ctx, msg)
	return conv, nil
}

// ensureCustomerFromHub 让统一收件箱里的每个单聊入站发送者都有 CDP 客户档案。
//
// 现状只有 SmartCSOrchestrator 对 wechat/douyin/xiaohongshu 三渠道建档，TikTok/
// 快手/闲鱼/TG/WA/邮件等桥接渠道的发送者一直只存在 inbox/message_hub，客户 360
// 与 OneID 里查不到（2026-11-28 深审计实测 customer_channels=0）。这里收口到
// InboxService（所有入站都会经过），用与线索发掘相同的稳定 UnifiedID 生成规则。
// 失败只告警：收件箱落库是主链路，客户档案是增强层。
func sanitizeInboundCustomerName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if len(runes) <= 1 {
		return ""
	}
	lettersOrDigits := 0
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			lettersOrDigits++
		}
	}
	if lettersOrDigits == 0 {
		return ""
	}
	for _, p := range []string{"加入了群聊", "移出了群聊", "撤回了一条消息", "拍了拍", "修改群名为"} {
		if strings.Contains(name, p) {
			return ""
		}
	}
	return name
}

func (s *InboxService) ensureCustomerFromHub(ctx context.Context, msg *model.MessageHub) {
	if s == nil || s.customerRepo == nil || msg == nil {
		return
	}
	if msg.Direction != "inbound" || msg.SenderID == "" || msg.Platform == "" {
		return
	}
	if msg.Extra != nil {
		if st, _ := msg.Extra["sender_type"].(string); st == "self" || st == "agent" || st == "system" {
			return
		}
	}
	senderName := sanitizeInboundCustomerName(msg.SenderName)
	platform := strings.ToLower(strings.TrimSpace(msg.Platform))
	now := time.Now()
	groupContext := inboundGroupContext(msg)
	cust := &model.Customer{
		Name:                 senderName,
		SourceChannel:        platform,
		SourceAccountID:      msg.AccountID,
		SourceConversationID: msg.ConversationID,
		SourceMessageID:      msg.MsgID,
		Tags:                 "[\"inbound\"]",
		ChurnRisk:            "low",
		FirstTouchAt:         &now,
		LastTouchAt:          &now,
	}
	if groupContext != nil {
		cust.CustomAttributes = mergeCustomerCustomAttributes("", groupContext)
	}
	var existing *model.Customer
	var created bool
	var err error
	switch {
	case isPersonalWechatPlatform(platform):
		cust.TenantID = msg.TenantID
		existing, created, err = resolvePersonalWechatCustomer(ctx, s.customerRepo, cust, msg.SenderID)
	case isWebVisitorPlatform(platform):
		cust.TenantID = msg.TenantID
		accountID, resolveErr := inboxVisitorAccountID(ctx, msg)
		if resolveErr != nil {
			logger.Warnf("[Inbox] 网页访客账号核对失败: %v", resolveErr)
			return
		}
		existing, created, err = resolveWebVisitorCustomer(ctx, s.customerRepo, cust, msg.SenderID, accountID)
	default:
		cust.UnifiedID = leadMiningUnifiedIDFor(platform, msg.AccountID, msg.SenderID)
		if cust.UnifiedID == "" {
			return
		}
		if msg.TenantID > 0 {
			ctx = tenant.WithTenantID(ctx, msg.TenantID)
		}
		existing, err = s.customerRepo.GetByUnifiedID(ctx, cust.UnifiedID)
	}
	if err != nil {
		logger.Warnf("[Inbox] 入站客户身份解析失败 platform=%s: %v", platform, err)
		return
	}
	if created {
		NotifyCustomerCreated(ctx, existing)
		return
	}
	if existing != nil {
		if existing.Name == "" && senderName != "" {
			existing.Name = senderName
		}
		if existing.SourceChannel == "" {
			existing.SourceChannel = platform
		}
		if existing.SourceAccountID == "" {
			existing.SourceAccountID = msg.AccountID
		}
		if existing.SourceConversationID == "" && msg.ConversationID != "" {
			existing.SourceConversationID = msg.ConversationID
		}
		if groupContext != nil {
			existing.CustomAttributes = mergeCustomerCustomAttributes(existing.CustomAttributes, groupContext)
		}
		existing.LastTouchAt = &now
		if uerr := s.customerRepo.Update(ctx, existing); uerr != nil {
			logger.Warnf("[Inbox] 客户档案补全失败 unified_id=%s: %v", existing.UnifiedID, uerr)
		}
		return
	}
	applyLeadMiningIdentity(cust, platform, msg.SenderID)
	if err := s.customerRepo.Create(ctx, cust); err != nil {
		if existing, gerr := s.customerRepo.GetByUnifiedID(ctx, cust.UnifiedID); gerr == nil && existing != nil {
			return
		}
		logger.Warnf("[Inbox] 入站客户建档失败 unified_id=%s: %v", cust.UnifiedID, err)
		return
	}
	NotifyCustomerCreated(ctx, cust)
}

func (s *InboxService) upsertInternal(ctx context.Context, msg *model.MessageHub) error {
	if s.inboxRepo == nil || msg == nil {
		return nil
	}
	if msg.Platform == "" || msg.AccountID == "" {
		return ErrInboxEmptyMerchant
	}
	customerID := inboxCustomerID(msg)
	if customerID == "" {
		return ErrInboxInvalidCustomer
	}

	now := time.Now()
	lastMsgAt := msg.SentAt
	if lastMsgAt.IsZero() {
		lastMsgAt = now
	}
	// 预览按 200 字节上限，但必须回退到 rune 边界：s[:200] 会把 CJK 切半，
	// PG 22021 会让整笔入站事务回滚（S085-01 P0）。
	preview := text.TruncateUTF8Bytes(msg.Content, 200)
	from := InboxFromCustomer
	if msg.Direction == "outbound" {
		if msg.IsAIReply {
			from = InboxFromAI
		} else {
			from = InboxFromStaff
		}
	}

	return s.inboxRepo.UpsertFromMessage(ctx, repository.UpsertFromMessageInput{
		Platform:           msg.Platform,
		AccountID:          msg.AccountID,
		CustomerID:         customerID,
		CustomerName:       inboxCustomerName(msg),
		CustomerAvatar:     inboxCustomerAvatar(msg),
		ConversationID:     msg.ConversationID,
		LastMessageID:      msg.ID,
		LastMessagePreview: preview,
		LastMessageAt:      lastMsgAt,
		LastMessageSeq:     messageClientSeq(msg),
		LastMessageFrom:    from,
	})
}

func (s *InboxService) List(ctx context.Context, q InboxQuery) ([]*model.InboxConversation, int64, error) {
	if s.inboxRepo == nil {
		return []*model.InboxConversation{}, 0, nil
	}
	list, total, err := s.inboxRepo.ListByQuery(ctx, repository.InboxConversationQuery{
		Platform:         q.Platform,
		AccountID:        q.AccountID,
		CustomerID:       q.CustomerID,
		Keyword:          q.Keyword,
		Status:           q.Status,
		AssignedTo:       q.AssignedTo,
		AssignedSOP:      q.AssignedSOP,
		Pinned:           q.Pinned,
		Starred:          q.Starred,
		Muted:            q.Muted,
		Page:             q.Page,
		PageSize:         q.PageSize,
		OrderBy:          q.OrderBy,
		Filter:           q.Filter,
		ConversationType: q.ConversationType,
		Nickname:         q.Nickname,
		Grouped:          q.Grouped,
	})
	if err != nil {
		return nil, 0, err
	}
	// T10 只读投影：会话类型是展示口径，不写库、不回填历史数据。
	if err := s.inboxRepo.AttachT10ConversationMeta(ctx, list); err != nil {
		logger.Warnf("[inbox] attach T10 conversation meta failed: %v", err)
	}
	return list, total, nil
}

func (s *InboxService) GetByID(ctx context.Context, id uint) (*model.InboxConversation, error) {
	if s.inboxRepo == nil {
		return nil, nil
	}
	conv, err := s.inboxRepo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInboxConversationMissing
		}
		return nil, err
	}
	return conv, nil
}

func (s *InboxService) MarkRead(ctx context.Context, conversationID uint) error {
	if s.inboxRepo == nil {
		return nil
	}
	return s.inboxRepo.MarkRead(ctx, conversationID)
}

func (s *InboxService) Pin(ctx context.Context, conversationID uint, pinned bool) error {
	if s.inboxRepo == nil {
		return nil
	}
	return s.inboxRepo.UpdateField(ctx, conversationID, "pinned", pinned)
}

func (s *InboxService) Star(ctx context.Context, conversationID uint, starred bool) error {
	if s.inboxRepo == nil {
		return nil
	}
	return s.inboxRepo.UpdateField(ctx, conversationID, "starred", starred)
}

func (s *InboxService) Mute(ctx context.Context, conversationID uint, muted bool) error {
	if s.inboxRepo == nil {
		return nil
	}
	return s.inboxRepo.UpdateField(ctx, conversationID, "muted", muted)
}

func (s *InboxService) AddTag(ctx context.Context, conversationID uint, tag string) error {
	if s.inboxRepo == nil || tag == "" {
		return nil
	}
	conv, err := s.GetByID(ctx, conversationID)
	if err != nil {
		return err
	}
	if conv.Tags == nil {
		conv.Tags = model.JSONArray{}
	}
	for _, t := range conv.Tags {
		if str, ok := t.(string); ok && str == tag {
			return nil
		}
	}
	conv.Tags = append(conv.Tags, tag)
	return s.inboxRepo.UpdateField(ctx, conversationID, "tags", conv.Tags)
}

func (s *InboxService) RemoveTag(ctx context.Context, conversationID uint, tag string) error {
	if s.inboxRepo == nil || tag == "" {
		return nil
	}
	conv, err := s.GetByID(ctx, conversationID)
	if err != nil {
		return err
	}
	if len(conv.Tags) == 0 {
		return nil
	}
	var newTags model.JSONArray
	for _, t := range conv.Tags {
		if str, ok := t.(string); ok && str != tag {
			newTags = append(newTags, t)
		}
	}
	return s.inboxRepo.UpdateField(ctx, conversationID, "tags", newTags)
}

// normalizeAssignToUser 把数字 user_id 或 username 归一为 username，并校验同租户/启用/角色合法。
// staffRepo 未装配（单测/legacy）时保持原值，不改变既有行为。
func (s *InboxService) normalizeAssignToUser(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrInboxInvalidAssignTo
	}
	if s.staffRepo == nil {
		return raw, nil
	}
	var user *model.SystemUser
	var err error
	if id, perr := strconv.ParseUint(raw, 10, 32); perr == nil && id > 0 {
		user, err = s.staffRepo.GetByID(ctx, uint(id))
	} else {
		user, err = s.staffRepo.GetByUsername(ctx, raw)
	}
	if err != nil || user == nil || user.Status != 1 || !user.Enabled || !model.IsValidSystemUserRole(user.Role) {
		return "", ErrInboxInvalidAssignTo
	}
	if tid := tenant.WriteTenantID(ctx); tid != 0 && user.TenantID != tid {
		return "", ErrInboxInvalidAssignTo
	}
	return user.Username, nil
}

func (s *InboxService) Assign(ctx context.Context, req InboxAssignRequest) (*model.InboxAssignment, error) {
	if s.inboxRepo == nil {
		return nil, nil
	}
	if req.ConversationID == 0 {
		return nil, ErrInboxConversationMissing
	}
	allowedActions := map[string]bool{
		InboxActionAssign: true, InboxActionReassign: true,
		InboxActionRelease: true, InboxActionClose: true, InboxActionReopen: true,
	}
	if !allowedActions[req.Action] {
		return nil, ErrInboxInvalidAction
	}
	if req.Action == InboxActionAssign || req.Action == InboxActionReassign {
		allowed := map[string]bool{InboxAssignToHuman: true, InboxAssignToSOP: true, InboxAssignToAI: true}
		if !allowed[req.ToType] {
			return nil, ErrInboxInvalidAssignTo
		}
		if req.ToType == InboxAssignToHuman && req.ToUserID == "" {
			return nil, ErrInboxInvalidAssignTo
		}
		if req.ToType == InboxAssignToSOP && req.ToSOPID == 0 {
			return nil, ErrInboxInvalidAssignTo
		}
		if req.ToType == InboxAssignToHuman {
			// assigned_to 列存 username；API 同时兼容数字 user_id，但必须归一成
			// 真实用户名，否则 cs01 看到 assigned_to="2" 会 403（2026-11-29 实测）。
			normalized, nerr := s.normalizeAssignToUser(ctx, req.ToUserID)
			if nerr != nil {
				return nil, nerr
			}
			req.ToUserID = normalized
		}
	}

	out, err := s.inboxRepo.AssignTx(ctx, repository.AssignTxInput{
		ConversationID: req.ConversationID,
		Action:         req.Action,
		ToType:         req.ToType,
		ToUserID:       req.ToUserID,
		ToSOPID:        req.ToSOPID,
		OperatorID:     req.OperatorID,
		Remark:         req.Remark,
	})
	if err != nil {
		if err.Error() == "conversation not found" {
			return nil, ErrInboxConversationMissing
		}
		return nil, err
	}
	if out == nil {
		return nil, nil
	}

	if out.OldAssignedTo != "" {
		s.releaseLoad(ctx, out.OldAssignedTo)
	}
	if out.NewAssignedTo != "" {
		s.addLoad(ctx, out.NewAssignedTo)
	}
	return out.History, nil
}

func (s *InboxService) AutoAssign(ctx context.Context, conversationID uint, candidates []string, operatorID string) (*model.InboxAssignment, error) {
	if len(candidates) == 0 {
		return nil, ErrInboxInvalidAssignTo
	}
	staff, err := s.pickStaff(ctx, candidates)
	if err != nil {
		return nil, err
	}
	return s.Assign(ctx, InboxAssignRequest{
		ConversationID: conversationID,
		Action:         InboxActionAssign,
		ToType:         InboxAssignToHuman,
		ToUserID:       staff,
		OperatorID:     operatorID,
		Remark:         "auto-assign",
	})
}

func (s *InboxService) RoundRobinAssign(ctx context.Context, conversationID uint, candidates []string, operatorID string) (*model.InboxAssignment, error) {
	if len(candidates) == 0 {
		return nil, ErrInboxInvalidAssignTo
	}
	staff, err := s.pickRoundRobin(ctx, candidates)
	if err != nil {
		return nil, err
	}
	return s.Assign(ctx, InboxAssignRequest{
		ConversationID: conversationID,
		Action:         InboxActionAssign,
		ToType:         InboxAssignToHuman,
		ToUserID:       staff,
		OperatorID:     operatorID,
		Remark:         "round-robin",
	})
}

func (s *InboxService) StaffLoad(ctx context.Context, staffUserID string) (int, error) {
	if s.inboxRepo == nil {
		return 0, nil
	}
	n, err := s.inboxRepo.CountByAssignedToStatus(ctx, staffUserID, []string{InboxStatusAssigned, InboxStatusOpen})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *InboxService) BatchAssign(ctx context.Context, reqs []InboxAssignRequest) ([]*model.InboxAssignment, []error) {
	results := make([]*model.InboxAssignment, 0, len(reqs))
	errs := make([]error, 0, len(reqs))
	for i := range reqs {
		r, e := s.Assign(ctx, reqs[i])
		results = append(results, r)
		errs = append(errs, e)
	}
	return results, errs
}

func (s *InboxService) ListAssignments(ctx context.Context, conversationID uint, page, pageSize int) ([]*model.InboxAssignment, int64, error) {
	if s.assignmentRepo == nil {
		return []*model.InboxAssignment{}, 0, nil
	}
	return s.assignmentRepo.ListByConversationID(ctx, conversationID, page, pageSize)
}

func (s *InboxService) GetStats(ctx context.Context) (*InboxStats, error) {
	if s.inboxRepo == nil {
		return &InboxStats{ByPlatform: map[string]int64{}, ByAssignedTo: map[string]int64{}}, nil
	}
	validStatuses := []string{InboxStatusUnread, InboxStatusOpen, InboxStatusAssigned, InboxStatusClosed}
	activeStatuses := []string{InboxStatusAssigned, InboxStatusOpen}
	threshold := time.Now().Add(-30 * time.Minute)

	res, err := s.inboxRepo.GetStats(ctx, validStatuses, activeStatuses, InboxFromCustomer, threshold)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return &InboxStats{ByPlatform: map[string]int64{}, ByAssignedTo: map[string]int64{}}, nil
	}
	return &InboxStats{
		Total:        res.Total,
		Unread:       res.Unread,
		Open:         res.Open,
		Assigned:     res.Assigned,
		Closed:       res.Closed,
		ByPlatform:   res.ByPlatform,
		ByAssignedTo: res.ByAssignedTo,
		OverdueCount: res.OverdueCount,
	}, nil
}

type ReconcileResult struct {
	Mode                 string `json:"mode"`
	UnreadReconciled     int64  `json:"unread_reconciled"`
	OverdueFound         int    `json:"overdue_found"`
	OverdueAssigned      int    `json:"overdue_assigned"`
	AssignedTo           string `json:"assigned_to,omitempty"`
	FixedNullConv        int64  `json:"fixed_null_conv_id"`
	Backfilled           int64  `json:"backfilled"`
	NormalizedConv       int64  `json:"normalized_conv"`
	PollutedInboxDeleted int64  `json:"polluted_inbox_deleted"`
	SyncGapFixed         int64  `json:"sync_gap_fixed"`
	Message              string `json:"message"`
}

func (s *InboxService) Reconcile(ctx context.Context, mode string) (*ReconcileResult, error) {
	if s.inboxRepo == nil {
		return nil, ErrInboxRepoNotReady
	}
	res := &ReconcileResult{Mode: mode}
	switch mode {
	case ReconcileModeOverdue:
		threshold := time.Now().Add(-InboxOverdueWindow(ctx))
		due, err := s.inboxRepo.FindOverdueConversations(ctx, threshold, 0)
		if err != nil {
			return nil, err
		}
		res.OverdueFound = len(due)
		agents, err := s.inboxRepo.ListOnlineAgentIDs(ctx)
		if err != nil {
			return nil, err
		}
		if len(agents) == 0 {
			res.Message = "无在线坐席，超时会话保留等待 AI/人工处理"
			return res, nil
		}
		target := agents[0]
		res.AssignedTo = target
		for _, conv := range due {
			if conv.AssignedTo == target {
				continue
			}
			if _, err := s.Assign(ctx, InboxAssignRequest{
				ConversationID: conv.ID,
				Action:         InboxActionAssign,
				ToType:         InboxAssignToHuman,
				ToUserID:       target,
				OperatorID:     "system-reconcile",
				Remark:         "超时未响应自动转人工",
			}); err != nil {
				continue
			}
			res.OverdueAssigned++
		}
		res.Message = fmt.Sprintf("已将 %d/%d 条超时会话分配给在线坐席 %s 处理", res.OverdueAssigned, res.OverdueFound, target)
		return res, nil
	case ReconcileModeBackfill:
		return s.reconcileBackfill(ctx)
	default:
		// 先归一历史脏状态（如 webhook 早期写入的 'active'），再按消息事实源重算
		normalized, err := s.inboxRepo.NormalizeStatuses(ctx)
		if err != nil {
			return nil, err
		}
		n, err := s.inboxRepo.ReconcileUnread(ctx)
		if err != nil {
			return nil, err
		}
		res.UnreadReconciled = n
		res.NormalizedConv = normalized
		if normalized > 0 {
			res.Message = fmt.Sprintf("归一 %d 条非标准状态会话，并按消息事实源重算 %d 条会话的未读/状态", normalized, n)
		} else {
			res.Message = fmt.Sprintf("已按消息事实源重算 %d 条会话的未读/状态", n)
		}
		return res, nil
	}
}

func deriveBackfillConversationID(m *model.MessageHub) string {
	if m.ConversationID != "" {
		return m.ConversationID
	}
	accountID := ""
	if m.Extra != nil {
		if v, ok := m.Extra["account_id"].(string); ok {
			accountID = v
		}
	}
	if accountID == "" {
		accountID = "unknown"
	}
	return m.Platform + ":" + accountID
}

func (s *InboxService) reconcileBackfill(ctx context.Context) (*ReconcileResult, error) {
	res := &ReconcileResult{Mode: ReconcileModeBackfill}
	if s.hubRepo == nil {
		return nil, ErrInboxRepoNotReady
	}

	nullRows, err := s.hubRepo.FindNullConversationIDRows(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nullRows {
		m := nullRows[i]
		convID := deriveBackfillConversationID(&m)
		if err := s.hubRepo.UpdateConversationID(ctx, m.ID, convID); err != nil {
			logger.Errorf("reconcile backfill: 修正 NULL conversation_id 失败 id=%d: %v", m.ID, err)
			continue
		}
		res.FixedNullConv++
	}

	normN, err := s.hubRepo.NormalizePollutedConversationIDs(ctx)
	if err != nil {
		return nil, err
	}
	res.NormalizedConv = normN
	if normT, err := s.hubRepo.NormalizePollutedTraceConversationIDs(ctx); err != nil {
		logger.Warnf("reconcile backfill: 归一 message_trace conversation_id 失败: %v", err)
	} else if normT > 0 {
		logger.Infof("reconcile backfill: 归一 message_trace conversation_id %d 条", normT)
		res.NormalizedConv += normT
	}

	delN, err := s.inboxRepo.DeletePollutedInboxRows(ctx)
	if err != nil {
		return nil, err
	}
	orphanN, err := s.inboxRepo.DeleteOrphanConvInboxRows(ctx)
	if err != nil {
		return nil, err
	}
	res.PollutedInboxDeleted = delN + orphanN

	missing, err := s.hubRepo.FindConversationIDsMissingInbox(ctx)
	if err != nil {
		return nil, err
	}
	for _, convID := range missing {
		latest, err := s.hubRepo.FindLatestByConversation(ctx, convID)
		if err != nil || latest == nil {
			continue
		}
		if _, err := s.UpsertFromHubMessage(ctx, latest); err != nil {
			logger.Warnf("reconcile backfill: 会话 %s 回填收件箱失败（已跳过）: %v", convID, err)
			continue
		}
		res.Backfilled++
	}

	gapConvs, err := s.hubRepo.FindSyncGapConversations(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil {
		return nil, err
	}
	for _, gc := range gapConvs {
		if gc.CustomerID == "" {
			continue
		}
		if err := s.reconcileSyncGapConversation(ctx, gc.Platform, gc.AccountID, gc.ConversationID, gc.CustomerID); err != nil {
			logger.Warnf("reconcile backfill: 会话 %s 修复失败（已跳过）: %v", gc.ConversationID, err)
			continue
		}
		res.SyncGapFixed++
	}

	res.Message = fmt.Sprintf("已修正 %d 条 NULL/空 conversation_id，归一 %d 条污染会话键，删除 %d 条污染收件箱行，补建 %d 个收件箱会话，修复 %d 个 sync_gap 会话",
		res.FixedNullConv, res.NormalizedConv, res.PollutedInboxDeleted, res.Backfilled, res.SyncGapFixed)
	logger.Infof("reconcile backfill 完成: %s", res.Message)
	return res, nil
}

func (s *InboxService) reconcileSyncGapConversation(ctx context.Context, platform, accountID, conversationID, customerID string) error {
	latest, err := s.hubRepo.FindLatestByConversation(ctx, conversationID)
	if err != nil || latest == nil {
		uerr := s.inboxRepo.UpsertFromMessage(ctx, repository.UpsertFromMessageInput{
			Platform:       platform,
			AccountID:      accountID,
			CustomerID:     customerID,
			CustomerName:   humanConversationTitle(conversationID),
			ConversationID: conversationID,
			LastMessageAt:  time.Now(),
		})
		return uerr
	}
	from := InboxFromCustomer
	if latest.Direction == "outbound" {
		if latest.IsAIReply {
			from = InboxFromAI
		} else {
			from = InboxFromStaff
		}
	}
	customerName := ""
	if latest.IsGroup {
		customerName = inboxPeerName(latest)
		if customerName == "" {
			customerName = inboxGroupName(latest)
		}
		if customerName == "" {
			customerName = humanConversationTitle(conversationID)
		}
	} else {
		customerName = latest.SenderName
		if customerName == "" {
			customerName = inboxPeerName(latest)
		}
		if customerName == "" && customerID == conversationID {
			customerName = humanConversationTitle(conversationID)
		} else if customerName == "" {
			customerName = latest.ReceiverName
		}
	}
	input := repository.UpsertFromMessageInput{
		Platform:           platform,
		AccountID:          accountID,
		CustomerID:         customerID,
		CustomerName:       customerName,
		ConversationID:     conversationID,
		LastMessageID:      latest.ID,
		LastMessagePreview: latest.Content,
		LastMessageAt:      latest.CreatedAt,
		LastMessageSeq:     messageClientSeq(latest),
		LastMessageFrom:    from,
	}
	if err := s.inboxRepo.UpsertFromMessage(ctx, input); err != nil {
		return err
	}
	_, err = s.inboxRepo.DeleteOrphanInboxByConversation(ctx, platform, accountID, conversationID, customerID)
	return err
}

// GetMessagesByConversation 拉取会话下的消息。
//
// 统一收件箱的消息来源有两套存储，必须合并后才能给坐席看到完整会话流：
//  1. message_hub：webhook / 渠道接入（企微、抖音等）的消息中台；
//
// inboxAISessionID 复刻 SmartCSOrchestrator.findOrCreateSession 的稳定会话键：
// sess_<platform>_<accountID>_<oneID>。收件箱合并 AI 回复时用它兜底，
// 权威来源仍是 customer_sessions 行（GetByUserID）。
func inboxAISessionID(platform, accountID, customerID string) string {
	p := strings.TrimSpace(platform)
	a := strings.TrimSpace(accountID)
	c := strings.TrimSpace(customerID)
	if p == "" || a == "" || c == "" {
		return ""
	}
	return fmt.Sprintf("sess_%s_%s_%s", p, a, c)
}

// InboxSessionIDCandidates 给「按收件箱会话找客服会话」的调用方（人工回复、
// 接管、消息合并）返回候选键：渠道原始 conversation_id + AI 会话稳定键。
// 桥接渠道两者不同（audit-conv-1 vs sess_tiktok_1_buyer），只查前者会让
// 收件箱人工回复 404「客服会话不存在」（2026-11-28 分支审计实测）。
func InboxSessionIDCandidates(platform, accountID, customerID, conversationID string) []string {
	out := make([]string, 0, 2)
	seen := make(map[string]struct{}, 2)
	for _, sid := range []string{strings.TrimSpace(conversationID), inboxAISessionID(platform, accountID, customerID)} {
		if sid == "" {
			continue
		}
		if _, dup := seen[sid]; dup {
			continue
		}
		seen[sid] = struct{}{}
		out = append(out, sid)
	}
	return out
}

//  2. session_messages：网页 widget 访客消息 + 坐席在客服会话里的回复，
//     以 session_id 关联（InboxConversation.ConversationID == SessionMessage.SessionID）。
//
// 只读 message_hub，导致网页端发的消息在统一收件箱点开后空白。
func (s *InboxService) GetMessagesByConversation(ctx context.Context, conversationID uint, page, pageSize int) ([]map[string]any, int64, error) {
	if s.inboxRepo == nil {
		return []map[string]any{}, 0, nil
	}
	conv, err := s.GetByID(ctx, conversationID)
	if err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}

	var hubs []*model.MessageHub
	hubQueryErr := error(nil)
	if s.hubRepo != nil {
		hubs, hubQueryErr = s.hubRepo.ListByInboxConversation(ctx, conv)
	}

	var sms []*model.SessionMessage
	if s.sessionMsgRepo != nil && s.sessionMsgRepo.HasTable(ctx) {
		// AI/坐席回复写在客服会话里（session_id=sess_<platform>_<account>_<oneID>），
		// 而收件箱会话键是渠道原始 conversation_id。只查后者会让 AI 回复在
		// 统一收件箱线程里完全不可见（2026-11-28 分支审计实测）。
		sessionIDs := []string{strings.TrimSpace(conv.ConversationID)}
		if s.sessionRepo != nil && strings.TrimSpace(conv.CustomerID) != "" {
			if rows, err := s.sessionRepo.GetByUserID(ctx, conv.CustomerID); err == nil {
				for _, sess := range rows {
					if sess == nil {
						continue
					}
					if sess.Platform == model.Platform(conv.Platform) && sess.AccountID == conv.AccountID {
						sessionIDs = append(sessionIDs, sess.SessionID)
					}
				}
			}
		}
		if aiSID := inboxAISessionID(conv.Platform, conv.AccountID, conv.CustomerID); aiSID != "" {
			sessionIDs = append(sessionIDs, aiSID)
		}
		seenSID := make(map[string]struct{}, len(sessionIDs))
		seen := make(map[uint]struct{}, len(sms))
		// AI 会话落库时会把客户消息再写一份到 session_messages；与 message_hub
		// 的同一句相差通常 <1s。合并线程时按「同发送者 + 同内容 + ≤2s」去重，
		// 否则客户会看到自己说的话出现两遍（2026-11-28 分支审计实测）。
		//
		// 时间锚点必须包含 created_at：message_hub.sent_at 在出站 ACK 时会被改写为
		// 实际送达时间，若只比较 sent_at，ACK 晚于 AI 落库（常见于桥接轮询）时同一句
		// AI 回复会在收件箱里出现两遍（2026-11-29 全链路实测）。
		withinEchoWindow := func(ts time.Time, sm *model.SessionMessage) bool {
			if ts.IsZero() || sm == nil {
				return false
			}
			dt := ts.Sub(sm.CreatedAt)
			if dt < 0 {
				dt = -dt
			}
			return dt <= 2*time.Second
		}
		isHubEcho := func(sm *model.SessionMessage) bool {
			if sm == nil {
				return false
			}
			content := strings.TrimSpace(sm.Content)
			for _, h := range hubs {
				if h == nil || strings.TrimSpace(h.Content) != content {
					continue
				}
				if strings.TrimSpace(h.SenderID) != strings.TrimSpace(sm.SenderID) {
					continue
				}
				if withinEchoWindow(h.CreatedAt, sm) || withinEchoWindow(h.SentAt, sm) {
					return true
				}
			}
			return false
		}
		for _, sid := range sessionIDs {
			sid = strings.TrimSpace(sid)
			if sid == "" {
				continue
			}
			if _, dup := seenSID[sid]; dup {
				continue
			}
			seenSID[sid] = struct{}{}
			rows, _ := s.sessionMsgRepo.ListAllBySessionID(ctx, sid)
			for _, sm := range rows {
				if sm == nil || isHubEcho(sm) {
					continue
				}
				if _, dup := seen[sm.ID]; dup {
					continue
				}
				seen[sm.ID] = struct{}{}
				sms = append(sms, sm)
			}
		}
	}

	type mergedMsg struct {
		ts   time.Time
		data map[string]any
	}
	merged := make([]mergedMsg, 0, len(hubs)+len(sms))
	for _, h := range hubs {
		data := inboxHubToMessage(h)
		// T10 新增字段均为附加；source_state 仍由本次查询的实际错误决定。
		data["source_state"] = inboxSourceState(hubQueryErr)
		merged = append(merged, mergedMsg{ts: h.SentAt, data: data})
	}
	for _, sm := range sms {
		merged = append(merged, mergedMsg{
			ts: sm.CreatedAt,
			data: map[string]any{
				"id":              sm.ID,
				"source":          "session",
				"conversation_id": sm.SessionID,
				"sender_id":       sm.SenderID,
				"sender_name":     sm.SenderName,
				"sender_type":     sm.SenderType,
				"content":         sm.Content,
				"content_type":    sm.ContentType,
				"media_url":       sm.MediaURL,
				"is_ai_reply":     sm.SenderType == "ai",
				"is_read":         sm.IsRead,
				// T10：session 侧自他同样由 sender_type 权威判定，不在前端猜。
				"is_self":       inboxPlatformSenderTypes[strings.ToLower(strings.TrimSpace(sm.SenderType))],
				"sender_avatar": "",
				"sent_at":       sm.CreatedAt,
				"created_at":    sm.CreatedAt,
			},
		})
	}

	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].ts.After(merged[j].ts)
	})

	total := int64(len(merged))
	start := (page - 1) * pageSize
	if start > len(merged) {
		start = len(merged)
	}
	end := start + pageSize
	if end > len(merged) {
		end = len(merged)
	}
	out := make([]map[string]any, 0, end-start)
	for _, m := range merged[start:end] {
		out = append(out, m.data)
	}
	return out, total, nil
}

// DeleteMessage 删除统一收件箱会话中的单条消息。
// source 取值："hub" 表示 message_hub 渠道接入记录，"session" 表示 session_messages 实时客服消息流。
// messageID 为对应数据表的自增 id（前端通过消息的 source 字段确定来源）。
func (s *InboxService) DeleteMessage(ctx context.Context, conversationID, messageID uint, source string) error {
	if s.inboxRepo == nil {
		return ErrInboxRepoNotReady
	}
	// 会话级归属校验（2026-11-02 对抗性复核实测）：
	// DELETE /api/inbox/conversations/{A}/messages/{B的消息} 原先只要 A 可见就成功，
	// 同租户内可以借一个可见会话删掉另一个会话的消息。消息 id 是全局自增，
	// 前端把 conversation 与 message 一起传正是为了限定范围，服务端不能只看前半段。
	conv, err := s.GetByID(ctx, conversationID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrInboxConversationMissing
		}
		return err
	}
	switch source {
	case "hub":
		if s.hubRepo == nil {
			return ErrInboxRepoNotReady
		}
		msg, err := s.hubRepo.GetByID(ctx, messageID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInboxMessageMissing
			}
			return err
		}
		if !hubBelongsToConversation(msg, conv) {
			// 归属不符按「查无」口径回，不泄露别的会话是否存在该消息
			return ErrInboxMessageMissing
		}
		if err := s.hubRepo.Delete(ctx, messageID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInboxMessageMissing
			}
			return err
		}
	case "session":
		if s.sessionMsgRepo == nil || !s.sessionMsgRepo.HasTable(ctx) {
			return ErrInboxRepoNotReady
		}
		// session_messages 按 session_id 归属：会话有会话键时双键删除，
		// 消息不属于该会话即 0 行 ⇒ 404；无会话键时退化为原行为（仅可见性约束）。
		var delErr error
		if conv.ConversationID != "" {
			delErr = s.sessionMsgRepo.DeleteInSession(ctx, conv.ConversationID, messageID)
		} else {
			delErr = s.sessionMsgRepo.Delete(ctx, messageID)
		}
		if delErr != nil {
			if errors.Is(delErr, gorm.ErrRecordNotFound) {
				return ErrInboxMessageMissing
			}
			return delErr
		}
	default:
		return fmt.Errorf("无效消息来源: %s", source)
	}
	return nil
}

func (s *InboxService) pickStaff(ctx context.Context, candidates []string) (string, error) {
	if len(candidates) == 0 {
		return "", ErrInboxInvalidAssignTo
	}
	loads := make([]int, len(candidates))
	s.mu.RLock()
	for i, c := range candidates {
		loads[i] = s.staffLoadCache[c]
	}
	s.mu.RUnlock()
	allZero := true
	for _, v := range loads {
		if v > 0 {
			allZero = false
			break
		}
	}
	if allZero {
		for i, c := range candidates {
			n, _ := s.StaffLoad(ctx, c)
			loads[i] = n
		}
	}
	minIdx := 0
	for i := range loads {
		if loads[i] < loads[minIdx] {
			minIdx = i
		}
	}
	if loads[minIdx] >= InboxStaffLoadLimit(ctx) {
		return "", fmt.Errorf("all staff at capacity")
	}
	return candidates[minIdx], nil
}

func (s *InboxService) pickRoundRobin(ctx context.Context, candidates []string) (string, error) {
	if len(candidates) == 0 {
		return "", ErrInboxInvalidAssignTo
	}
	got := make(map[string]int64, len(candidates))
	if s.assignmentRepo != nil {
		counts, _ := s.assignmentRepo.GroupCountByToUserID(ctx, candidates, InboxActionAssign)
		for _, c := range counts {
			got[c.AssignedTo] = c.N
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return got[candidates[i]] < got[candidates[j]]
	})
	if got[candidates[0]] == 0 {
		return candidates[0], nil
	}
	return candidates[0], nil
}

func (s *InboxService) addLoad(ctx context.Context, staff string) {
	if staff == "" {
		return
	}
	s.mu.Lock()
	s.staffLoadCache[staff]++
	s.mu.Unlock()
}

func (s *InboxService) releaseLoad(ctx context.Context, staff string) {
	if staff == "" {
		return
	}
	s.mu.Lock()
	if s.staffLoadCache[staff] > 0 {
		s.staffLoadCache[staff]--
	}
	s.mu.Unlock()
}

func inferFromType(assignedTo string, assignedSOP uint) string { //nolint:unused //// 仅被 *_test.go 引用，生产路径未用
	if assignedSOP > 0 {
		return InboxAssignToSOP
	}
	if assignedTo != "" {
		return InboxAssignToHuman
	}
	return "system"
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// hubBelongsToConversation 判定推送消息是否属于该收件箱会话。
//
// 判据优先级：平台+账号必须一致；会话有 conversation_id 时以它为界
// （群聊/多轮会话的权威键）；缺失时回落到"客户在收发双方之一"。
// inboxMessageCursor 稳定游标：时间 + 自增 ID，避免同时间消息分页漂移。
func inboxMessageCursor(at time.Time, id uint) string {
	return fmt.Sprintf("%d:%010d", at.UnixNano(), id)
}

// inboxSourceState 来源查询失败与「确实没有消息」分开表达；缺失通知不等于对方未说话。
func inboxSourceState(err error) string {
	if err != nil {
		return "unavailable"
	}
	return "complete"
}

func hubBelongsToConversation(msg *model.MessageHub, conv *model.InboxConversation) bool {
	if msg == nil || conv == nil {
		return false
	}
	if msg.Platform != conv.Platform || msg.AccountID != conv.AccountID {
		return false
	}
	if conv.ConversationID != "" {
		return msg.ConversationID == conv.ConversationID
	}
	if conv.CustomerID == "" {
		return true
	}
	return msg.SenderID == conv.CustomerID || msg.ReceiverID == conv.CustomerID
}

// Snooze 把会话置为「稍后处理」，到期由 worker 自动回到 open（specs/024 T601/T602）。
func (s *InboxService) Snooze(ctx context.Context, conversationID uint, until time.Time) (bool, error) {
	if s.inboxRepo == nil {
		return false, nil
	}
	return s.inboxRepo.SnoozeInboxConversation(ctx, conversationID, until)
}

// Unsnooze 手动取消稍后处理。
func (s *InboxService) Unsnooze(ctx context.Context, conversationID uint) (bool, error) {
	if s.inboxRepo == nil {
		return false, nil
	}
	return s.inboxRepo.UnsnoozeInboxConversation(ctx, conversationID)
}

// FirstReplyMetrics 首响时长 p50/p95（specs/024 T605）。
func (s *InboxService) FirstReplyMetrics(ctx context.Context, platform string, from, to time.Time) (*repository.FirstReplyMetrics, error) {
	if s.inboxRepo == nil {
		return &repository.FirstReplyMetrics{}, nil
	}
	return s.inboxRepo.FirstReplyMetrics(ctx, platform, from, to)
}

// inboundGroupContext 提取群聊语境，供客户画像与线索判定做标签/意图判断。
//
// 群名本身不写成标签：它是判断依据而不是结论。钩鱼群、相亲群这类语境由
// 画像智能体在读取对话时使用，最终标签仍由智能体按对话内容产出。
func inboundGroupContext(msg *model.MessageHub) map[string]any {
	if msg == nil || !msg.IsGroup {
		return nil
	}
	groupName := ""
	if msg.Extra != nil {
		groupName, _ = msg.Extra["group_name"].(string)
	}
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return nil
	}
	return map[string]any{
		"group_name": groupName,
		"group_id":   strings.TrimSpace(msg.GroupID),
	}
}

// mergeCustomerCustomAttributes 把群聊语境并入客户自定义属性，保留已有键。
func mergeCustomerCustomAttributes(raw string, incoming map[string]any) string {
	attributes := map[string]any{}
	if trimmed := strings.TrimSpace(raw); trimmed != "" && trimmed != "{}" {
		_ = json.Unmarshal([]byte(trimmed), &attributes)
	}
	for key, value := range incoming {
		attributes[key] = value
	}
	encoded, err := json.Marshal(attributes)
	if err != nil {
		return raw
	}
	return string(encoded)
}
