package repository

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"

	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *InboxConversationRepository) DeletePollutedInboxRows(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Unscoped().
		Where("conversation_id LIKE ? OR customer_id LIKE ?", "conv:% %", "conv:% %").
		Delete(&model.InboxConversation{})
	return res.RowsAffected, res.Error
}

func (r *InboxConversationRepository) DeleteOrphanConvInboxRows(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	// NOT EXISTS 的子查询引用租户表 message_hub，但子查询写在 Where 字面量里，
	// 隔离 callback 注入不到（只管外层表）——必须显式带上租户相关条件，否则
	// on 模式下别租户同 conversation_id（conv: 前缀形态可撞）的 hub 行会压住
	// 本租户的孤儿清理。off 模式两侧恒为 1，相关条件恒真，行为逐字不变。
	res := r.db.WithContext(ctx).Unscoped().
		Where("conversation_id LIKE ? AND NOT EXISTS (SELECT 1 FROM message_hub m WHERE m.conversation_id = inbox_conversations.conversation_id AND m.tenant_id = inbox_conversations.tenant_id)",
			"conv:%").
		Delete(&model.InboxConversation{})
	return res.RowsAffected, res.Error
}

type InboxConversationRepository struct {
	db *gorm.DB
}

func NewInboxConversationRepository() *InboxConversationRepository {
	return &InboxConversationRepository{db: _db.GetDB()}
}

func NewInboxConversationRepositoryWithDB(db *gorm.DB) *InboxConversationRepository {
	return &InboxConversationRepository{db: db}
}

// NewInboxConversationRepositoryShared 以 WebhookEventRepository 的连接构造（AV-04c 批次7）。
//
// webhook 懒装配接缝：原先 service 从 eventRepo.GetDB() 取句柄再手工
// New+SetInboxConversationRepoDB，句柄在 service 层过手。改为仓储层共享构造——
// 来源仓储缺句柄时返回 nil，保持「无库不建仓」的懒装配语义（nil 由调用方照旧判空）。
func NewInboxConversationRepositoryShared(evRepo *WebhookEventRepository) *InboxConversationRepository {
	if evRepo == nil || evRepo.db == nil {
		return nil
	}
	return NewInboxConversationRepositoryWithDB(evRepo.db)
}

// SetInboxConversationRepoDB 工具函数（service 层使用）
func SetInboxConversationRepoDB(r *InboxConversationRepository, db *gorm.DB) {
	r.SetDB(context.Background(), db)
}

// AssignableAgentRow 收件箱「可分配坐席」的脱敏投影：分配下拉框只用的四列。
// （service.InboxAgent 是 controller 响应视图，带 json tag；本行结构是仓储投影，
// 两者字段一一对应，由 service 层做同构搬运。）
type AssignableAgentRow struct {
	ID       uint
	Username string
	RealName string
	Role     string
}

// ListAssignableAgents 列出能接手会话的在职坐席（客服／员工两档）。
//
// 原写在 service/inbox_scope.go（经 dbUtil.GetDB() 直查，AV-04c 批次6 下沉）：
// SQL 逐字保留 —— agent_statuses AS a JOIN system_users，只出 u.id/u.username/
// u.real_name/u.role 四列；坐席口径是「有坐席档案且未删除（a.deleted_at IS NULL），
// 且账号 enabled=true、status=1」（2026-11-04 T1 线上验收 BUG-2 口径修正：按档案
// join 而不是角色白名单，停用账号不进候选名单）；按 u.username 升序稳定输出。
func (r *InboxConversationRepository) ListAssignableAgents(ctx context.Context) ([]AssignableAgentRow, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var rows []AssignableAgentRow
	err := r.db.WithContext(ctx).Table("agent_statuses AS a").
		Select("u.id", "u.username", "u.real_name", "u.role").
		Joins("JOIN system_users AS u ON u.id = a.agent_id AND u.enabled = ? AND u.status = ?", true, 1).
		Where("a.deleted_at IS NULL").
		Order("u.username").
		Scan(&rows).Error
	return rows, err
}

// InboxConversationQuery 会话列表查询条件（与 service.InboxQuery 字段对齐）
type InboxConversationQuery struct {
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
	// Filter 语义筛选（specs/024 T604），与 Status 正交：
	//   ""                     不过滤
	//   "awaiting_first_reply" 客户在等、我们还没回（waiting_since 有值、first_reply_at 为空、未关闭）
	Filter string
	// ConversationType T10 会话类型筛选："single" | "group"（空=全部）。
	// 群聊判定不依赖新增列，见 inboxGroupConvPredicate。
	ConversationType string
	// Nickname T10 用户昵称筛选：匹配 customer_name / customer_id（CRM 绑定的具体人）。
	Nickname string
	// Grouped 按群卡片分页：先按同一口径折叠群聊再分页，
	// 避免同一群的成员会话散落在多页、前端二次折叠后出现重复群卡。
	Grouped bool
}

// SetDB 注入 db（用于测试）
func (r *InboxConversationRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

// FindLatestByPlatformAndPeer 按租户+平台+会话/客户键查找最新会话（渠道分发粘性选号用）。
// 只做数据过滤与 ORDER BY id DESC，不含账号状态等业务判断（留给 service）。
func (r *InboxConversationRepository) FindLatestByPlatformAndPeer(ctx context.Context, tenantID uint, platform string, byConversationID, peer string) (*model.InboxConversation, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	q := r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Scopes(messageHubGroupScope(platform)).Where("tenant_id = ?", tenantID)
	if byConversationID != "" {
		q = q.Where("conversation_id = ?", byConversationID)
	} else {
		q = q.Where("customer_id = ?", peer)
	}
	var conv model.InboxConversation
	if err := q.Order("id DESC").First(&conv).Error; err != nil {
		return nil, err
	}
	return &conv, nil
}

// FindByPlatformAccountCustomer 按平台/账号/客户查找会话
func (r *InboxConversationRepository) FindByPlatformAccountCustomer(ctx context.Context, platform, accountID, customerID string) (*model.InboxConversation, error) {
	var conv model.InboxConversation
	err := r.db.WithContext(ctx).Scopes(messageHubGroupScope(platform)).Where("account_id = ? AND customer_id = ?", accountID, customerID).First(&conv).Error
	if err != nil {
		return nil, err
	}
	return &conv, nil
}

// CreateOrUpdateByChannel 创建会话；并发撞唯一键 uk_inbox_conv_channel (platform,account_id,customer_id)
// 时退回查找并更新 last_message，保证 webhook 重发不产生重复会话。
func (r *InboxConversationRepository) CreateOrUpdateByChannel(ctx context.Context, conv *model.InboxConversation) error {
	if r == nil || r.db == nil {
		return nil
	}
	err := r.db.WithContext(ctx).Create(conv).Error
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrDuplicatedKey) && !strings.Contains(strings.ToLower(err.Error()), "duplicate") &&
		!strings.Contains(err.Error(), "SQLSTATE 23505") {
		return err
	}
	existing, findErr := r.FindByPlatformAccountCustomer(ctx, conv.Platform, conv.AccountID, conv.CustomerID)
	if findErr != nil || existing == nil {
		return err
	}
	return r.UpdateLastMessage(ctx, existing.ID, conv.LastMessagePreview, func() time.Time {
		if conv.LastMessageAt != nil {
			return *conv.LastMessageAt
		}
		return time.Now()
	}(), 1)
}

func (r *InboxConversationRepository) Create(ctx context.Context, conv *model.InboxConversation) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx).Create(conv).Error
}

// defaultPreviewMaxLen 预览长度兜底值，与参数中心 `misc.preview_max_len` 的 DefaultValue 一致。
const defaultPreviewMaxLen = 500

// previewMaxLenProvider 由装配层注入；未注入时回落默认值。
var previewMaxLenProvider = func() int { return defaultPreviewMaxLen }

// SetPreviewMaxLenProvider 注入读取函数（装配层调用；测试可注入桩）。nil 视为不注入。
func SetPreviewMaxLenProvider(fn func() int) {
	if fn != nil {
		previewMaxLenProvider = fn
	}
}

// previewMaxLen 取当前上限（非正数一律回落默认值）。
func previewMaxLen() int {
	if n := previewMaxLenProvider(); n > 0 {
		return n
	}
	return defaultPreviewMaxLen
}

// UpdateLastMessage 更新最后消息字段（含 unread_count 自增）
func (r *InboxConversationRepository) UpdateLastMessage(ctx context.Context, id uint, lastMessage string, lastMessageAt time.Time, unreadInc int) error {

	lastMessage = truncateUTF8Safe(lastMessage, previewMaxLen())
	return r.db.WithContext(ctx).Model(&model.InboxConversation{}).Where("id = ?", id).
		Updates(map[string]any{
			"last_message_preview": lastMessage,
			"last_message_at":      lastMessageAt,
			// 任意方向消息都算一次活动；这里不区分方向（调用方只给 unreadInc），
			// waiting_since/first_reply_at 由 UpsertFromMessageTx 按方向收口。
			"last_activity_at": lastMessageAt,
			"unread_count":     gorm.Expr("unread_count + ?", unreadInc),
		}).Error
}

// RecordOutbound 记录一条出站消息：刷新预览/活动时间/来源，总数 +1，未读不变。
// 与 UpdateLastMessage 分开，是因为出站不代表“客户发来一条”，不能加未读。
func (r *InboxConversationRepository) RecordOutbound(ctx context.Context, id uint, content string, at time.Time, from string) error {
	if r == nil || r.db == nil {
		return nil
	}
	content = truncateUTF8Safe(content, previewMaxLen())
	if strings.TrimSpace(from) == "" {
		from = "ai"
	}
	return r.db.WithContext(ctx).Model(&model.InboxConversation{}).Where("id = ?", id).
		Updates(map[string]any{
			"last_message_preview": content,
			"last_message_at":      at,
			"last_message_from":    from,
			"last_activity_at":     at,
			"total_count":          gorm.Expr("total_count + 1"),
		}).Error
}

func (r *InboxConversationRepository) GetByID(ctx context.Context, id uint) (*model.InboxConversation, error) {
	var conv model.InboxConversation
	err := r.db.WithContext(ctx).First(&conv, id).Error
	return &conv, err
}

func (r *InboxConversationRepository) ListByAccount(ctx context.Context, platform, accountID string, page, pageSize int) ([]*model.InboxConversation, int64, error) {
	var items []*model.InboxConversation
	var total int64
	query := r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Scopes(messageHubGroupScope(platform)).Where("account_id = ?", accountID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	err := query.Order("pinned DESC, last_message_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error
	return items, total, err
}

type UpsertFromMessageInput struct {
	Platform     string
	AccountID    string
	CustomerID   string
	CustomerName string
	// CustomerAvatar 客户头像 URL（M-2，2026-11-11）：落 inbox_conversations.sender_avatar，
	// 与 CustomerName 同款「新值优先、空值保旧」刷新语义；空串不清掉已有头像。
	CustomerAvatar     string
	ConversationID     string
	LastMessageID      uint
	LastMessagePreview string
	LastMessageAt      time.Time
	// LastMessageSeq 尾部消息的客户端自然序号；nil 表示旧客户端/补录行无序号。
	LastMessageSeq  *int64
	LastMessageFrom string
}

// UpsertFromMessage 根据消息 upsert 会话（事务封装在 repo 内）：
// 客户消息 unread_count+1 且 closed/assigned(无人) 转 unread；非客户消息重置未读。
func (r *InboxConversationRepository) UpsertFromMessage(ctx context.Context, in UpsertFromMessageInput) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return r.UpsertFromMessageTx(ctx, tx, in)
	})
}

// UpsertFromMessageTx 与 UpsertFromMessage 等价，但接受外部 tx（用于跨表事务）。
// 调用方负责事务边界（如 MessageHubRepository.CreateWithInboxTx）。
// tx 为 nil 时返回 nil（防御性短路，与 UpsertFromMessage 行为一致）。
func (r *InboxConversationRepository) UpsertFromMessageTx(ctx context.Context, tx *gorm.DB, in UpsertFromMessageInput) error {
	if r == nil || tx == nil {
		return nil
	}
	tx = tx.WithContext(ctx)

	in.LastMessagePreview = sanitizeUTF8(in.LastMessagePreview)
	in.CustomerName = sanitizeUTF8(in.CustomerName)
	in.CustomerAvatar = sanitizeUTF8(in.CustomerAvatar)
	var conv model.InboxConversation
	// 行锁把「读计数/状态 → 算更新 → 写回」收口成串行：无锁的读-改-写在
	// READ COMMITTED 下会按各自快照算 unread/total 并互相覆盖（丢增量），
	// 同时用陈旧快照重写 waiting_since/first_reply_at。锁住之后计数仍用
	// gorm.Expr 自增（防御 UpdateLastMessage/RecordOutbound 旁路写入）。
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Scopes(messageHubGroupScope(in.Platform)).Where("account_id = ? AND customer_id = ?", in.AccountID, in.CustomerID).
		First(&conv).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		conv = model.InboxConversation{
			Platform:           in.Platform,
			AccountID:          in.AccountID,
			CustomerID:         in.CustomerID,
			CustomerName:       in.CustomerName,
			SenderAvatar:       in.CustomerAvatar,
			ConversationID:     in.ConversationID,
			Status:             "unread",
			UnreadCount:        0,
			TotalCount:         1,
			LastMessageID:      in.LastMessageID,
			LastMessagePreview: in.LastMessagePreview,
			LastMessageAt:      &in.LastMessageAt,
			LastMessageSeq:     in.LastMessageSeq,
			LastMessageFrom:    in.LastMessageFrom,
			LastActivityAt:     &in.LastMessageAt,
		}
		if in.LastMessageFrom == "customer" {
			conv.UnreadCount = 1
			// 首条就是客户消息：等待首响从现在开始。
			waitingSince := in.LastMessageAt
			conv.WaitingSince = &waitingSince
		} else {

			conv.Status = "open"
			// 会话由我方消息开场的场景（主动触达/补录）：首响即本条。
			firstReplyAt := in.LastMessageAt
			conv.FirstReplyAt = &firstReplyAt
		}
		return tx.Create(&conv).Error
	}
	if err != nil {
		return err
	}

	// 尾部字段只在「本条不旧于当前尾部」时覆盖：乱序/补录的旧消息照常计数，
	// 但不能把 last_message_id/preview/from 指回更早那条（消费方按尾部做排序/
	// 未读预览）。last_message_at/last_activity_at 用 GREATEST 兜底（PG 的
	// GREATEST 忽略 NULL，全部为 NULL 才返回 NULL）。
	// 尾部判定：真实发生时间优先；同一毫秒用客户端自然序号破平，序号缺省按 0。
	// last_message_at/last_activity_at 仍用 GREATEST 兜底，不让乱序补录把时间倒退。
	var seq int64
	if in.LastMessageSeq != nil {
		seq = *in.LastMessageSeq
	}
	tailIsNewer := "last_message_at IS NULL OR last_message_at < ? OR (last_message_at = ? AND COALESCE(last_message_seq,0) <= ?)"
	updates := map[string]any{
		"last_message_id":      gorm.Expr("CASE WHEN "+tailIsNewer+" THEN ? ELSE last_message_id END", in.LastMessageAt, in.LastMessageAt, seq, in.LastMessageID),
		"last_message_preview": gorm.Expr("CASE WHEN "+tailIsNewer+" THEN ? ELSE last_message_preview END", in.LastMessageAt, in.LastMessageAt, seq, in.LastMessagePreview),
		"last_message_from":    gorm.Expr("CASE WHEN "+tailIsNewer+" THEN ? ELSE last_message_from END", in.LastMessageAt, in.LastMessageAt, seq, in.LastMessageFrom),
		"last_message_at":      gorm.Expr("GREATEST(last_message_at, ?)", in.LastMessageAt),
		"last_activity_at":     gorm.Expr("GREATEST(last_activity_at, ?)", in.LastMessageAt),
		"total_count":          gorm.Expr("total_count + 1"),
		"customer_name":        firstNonEmpty(in.CustomerName, conv.CustomerName),
		// 客户头像「新值优先、空值保旧」：与 customer_name 同语义，出站/空头像行不清掉已有值。
		"sender_avatar":   firstNonEmpty(in.CustomerAvatar, conv.SenderAvatar),
		"conversation_id": firstNonEmpty(in.ConversationID, conv.ConversationID),
	}
	if seq > 0 {
		updates["last_message_seq"] = gorm.Expr("CASE WHEN "+tailIsNewer+" THEN ? ELSE last_message_seq END", in.LastMessageAt, in.LastMessageAt, seq, seq)
	}
	if in.LastMessageFrom == "customer" {
		updates["unread_count"] = gorm.Expr("unread_count + 1")
		// 等待首响只覆盖「从无到有」：已在等待中再来的消息不刷新起点，
		// 否则客户连发会把等待时长清零（SLA 判定要看最早那条）。
		if conv.WaitingSince == nil {
			updates["waiting_since"] = in.LastMessageAt
		}
		if conv.Status == "closed" {
			updates["status"] = "unread"
			updates["closed_at"] = nil
			// 重开计数（specs/024 T603）：反复回来的客户需要被看见，
			// 只记最后状态会把「第三次回来」和「第一次来」当成一回事。
			updates["reopen_count"] = gorm.Expr("reopen_count + 1")
		} else if conv.Status == "assigned" && conv.AssignedTo == "" {
			updates["status"] = "unread"
		}
	} else {

		updates["unread_count"] = 0
		// 我方消息（人工或 AI）落库即「已响应」：等待标记收口，首响只写一次。
		updates["waiting_since"] = nil
		if conv.FirstReplyAt == nil {
			updates["first_reply_at"] = in.LastMessageAt
		}
		if conv.Status == "unread" {
			updates["status"] = "open"
		}
	}
	return tx.Model(&model.InboxConversation{}).
		Where("id = ?", conv.ID).
		Updates(updates).Error
}

// DeleteOrphanInboxByConversation 删除同一 (platform, account_id, conversation_id) 下
// customer_id 与 keepCustomerID 不一致的孤儿收件箱行（群聊 sender_id 被时间戳污染产生的碎片行）。
func (r *InboxConversationRepository) DeleteOrphanInboxByConversation(ctx context.Context, platform, accountID, conversationID, keepCustomerID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Unscoped().
		Scopes(messageHubGroupScope(platform)).Where("account_id = ? AND conversation_id = ? AND customer_id <> ?", accountID, conversationID, keepCustomerID).
		Delete(&model.InboxConversation{})
	return res.RowsAffected, res.Error
}

func sanitizeUTF8(s string) string {
	if s == "" {
		return s
	}
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "�")
}

// truncateUTF8Safe 按字节上限截断，但截断点回退到 rune 边界，再兜底清洗
// 非法字节。直接 s[:limit] 可能把 3 字节 CJK 字符切成两半，PostgreSQL 的
// text/varchar 拒收非法 UTF-8（`invalid byte sequence for encoding "UTF8"`），
// 结果是整条会话尾部/回执更新失败而不是写入一个短预览。
func truncateUTF8Safe(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return sanitizeUTF8(s)
}

func (r *InboxConversationRepository) MarkRead(ctx context.Context, conversationID uint) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Where("id = ?", conversationID).
		Updates(map[string]any{
			"unread_count": 0,
			"status":       "open",
		}).Error
}

func (r *InboxConversationRepository) UpdateField(ctx context.Context, conversationID uint, field string, value any) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Where("id = ?", conversationID).
		Update(field, value).Error
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
