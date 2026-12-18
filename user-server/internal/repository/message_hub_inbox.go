package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

type MessageHubRepository struct {
	db                 *gorm.DB
	deliveryPage       bool
	afterInboundCreate func(context.Context, *gorm.DB, *model.MessageHub) error
	afterInboundCommit func(context.Context, *model.MessageHub) error
}

func NewMessageHubRepository() *MessageHubRepository {
	return &MessageHubRepository{db: _db.GetDB()}
}

func NewMessageHubRepositoryWithDB(db *gorm.DB) *MessageHubRepository {
	return &MessageHubRepository{db: db}
}

// NewMessageHubRepositoryShared 以 WebhookEventRepository 的连接构造（AV-04c 批次7）。
//
// webhook 懒装配接缝：原先 service 从 eventRepo.GetDB() 取句柄再手工
// New+SetMessageHubRepoDB，句柄在 service 层过手。改为仓储层共享构造——
// 来源仓储缺句柄时返回 nil，保持「无库不建仓」的懒装配语义（nil 由调用方照旧判空）。
func NewMessageHubRepositoryShared(evRepo *WebhookEventRepository) *MessageHubRepository {
	if evRepo == nil || evRepo.db == nil {
		return nil
	}
	return NewMessageHubRepositoryWithDB(evRepo.db)
}

func (r *MessageHubRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

func (r *MessageHubRepository) withAfterInboundCreate(callback func(context.Context, *gorm.DB, *model.MessageHub) error) *MessageHubRepository {
	if r == nil || callback == nil {
		return r
	}
	local := *r
	previous := local.afterInboundCreate
	local.afterInboundCreate = func(ctx context.Context, tx *gorm.DB, hub *model.MessageHub) error {
		if previous != nil {
			if err := previous(ctx, tx, hub); err != nil {
				return err
			}
		}
		return callback(ctx, tx, hub)
	}
	return &local
}

func (r *MessageHubRepository) withAfterInboundCommit(callback func(context.Context, *model.MessageHub) error) *MessageHubRepository {
	if r == nil || callback == nil {
		return r
	}
	local := *r
	previous := local.afterInboundCommit
	local.afterInboundCommit = func(ctx context.Context, hub *model.MessageHub) error {
		if previous != nil {
			if err := previous(ctx, hub); err != nil {
				return err
			}
		}
		return callback(ctx, hub)
	}
	return &local
}

func (r *MessageHubRepository) runAfterInboundCommit(ctx context.Context, hub *model.MessageHub) {
	if r == nil || r.afterInboundCommit == nil || hub == nil || hub.ID == 0 || hub.Direction != "inbound" {
		return
	}
	if err := r.afterInboundCommit(ctx, hub); err != nil {
		logger.Warnf("[Inbox] inbound post-commit callback failed: %v", err)
	}
}

func (r *MessageHubRepository) RunInboundPostCommit(ctx context.Context, hub *model.MessageHub) {
	r.runAfterInboundCommit(ctx, hub)
}

func SetMessageHubRepoDB(r *MessageHubRepository, db *gorm.DB) {
	r.SetDB(context.Background(), db)
}

func (r *MessageHubRepository) Create(ctx context.Context, hub *model.MessageHub) error {
	_, err := r.CreateWithStatus(ctx, hub)
	return err
}

func (r *MessageHubRepository) CreateWithStatus(ctx context.Context, hub *model.MessageHub) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return r.createHubTx(ctx, tx, hub)
	})
	if err != nil {
		return false, err
	}
	r.runAfterInboundCommit(ctx, hub)
	return true, nil
}

func (r *MessageHubRepository) createHubTx(ctx context.Context, tx *gorm.DB, hub *model.MessageHub) error {
	if err := r.resolveFreeClientSeq(ctx, tx, hub); err != nil {
		return err
	}
	inbound := hub != nil && hub.Direction == "inbound"
	if inbound {
		if err := setMessageCreationTime(tx, &hub.CreatedAt); err != nil {
			return err
		}
	}
	if err := tx.Create(hub).Error; err != nil {
		return err
	}
	if inbound && r.afterInboundCreate != nil {
		return r.afterInboundCreate(ctx, tx, hub)
	}
	return nil
}

func (r *MessageHubRepository) GetByID(ctx context.Context, id uint) (*model.MessageHub, error) {
	var hub model.MessageHub
	err := r.db.WithContext(ctx).First(&hub, id).Error
	return &hub, err
}

func (r *MessageHubRepository) GetByMsgID(ctx context.Context, msgID string) (*model.MessageHub, error) {
	var hub model.MessageHub
	err := r.db.WithContext(ctx).Where("msg_id = ?", msgID).First(&hub).Error
	return &hub, err
}

func (r *MessageHubRepository) CorrectBridgeHistoryDirection(ctx context.Context, platform, accountID, msgID, conversationID, direction, senderType, senderID, senderName string) error {
	if r == nil || r.db == nil || msgID == "" {
		return nil
	}
	hub, err := r.GetByEventIDInScope(ctx, platform, accountID, conversationID, msgID)
	if err != nil {
		return err
	}
	hub.Direction = direction
	hub.SenderID = senderID
	hub.SenderName = senderName
	if senderType != "" {
		if hub.Extra == nil {
			hub.Extra = model.JSONMap{}
		}
		hub.Extra["sender_type"] = senderType
	}
	return r.db.WithContext(ctx).
		Model(hub).
		Select("direction", "sender_id", "sender_name", "extra").
		Updates(hub).Error
}

// GetRecentByMsgIDAnyConv 错归去重闸的查找：同一条裸 msg_id（内容哈希，无 #N 后缀）在时间窗内
// 是否已在**任意会话**入库。不带会话界是故意的——查的就是「别的会话已经收过这条」，但必须带
// 时间界：msg_id 即内容哈希，不设窗就是「历史上任何会话说过的原话，今天再在别的会话里说一遍
// 被静默吞」（与 GetByContentHash 注释同一陷阱）。
func (r *MessageHubRepository) GetRecentByMsgIDAnyConv(ctx context.Context, msgID string, since time.Time) (*model.MessageHub, error) {
	var hub model.MessageHub
	err := r.db.WithContext(ctx).
		Where("msg_id = ? AND created_at > ?", msgID, since).
		Order("created_at DESC").
		First(&hub).Error
	return &hub, err
}

// GetByContentHash 按「内容哈希即 msg_id」的幂等键查行。会话与时间界都是必需的：
// msg_id 只在 (platform,msg_id,conversation_id) 复合索引下唯一，内容哈希又不带会话，
// 不锁会话就是「任一会话命中即算命中」；不看 sent_at 就是「历史里说过的原话再说一遍被静默吞」。
// conversationID 为空表示调用方确实没有会话键，此时不加这条 WHERE。
func (r *MessageHubRepository) GetByContentHash(ctx context.Context, canonicalHash, conversationID string, since time.Time) (*model.MessageHub, error) {
	if canonicalHash == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var hub model.MessageHub
	q := r.db.WithContext(ctx).Where("msg_id = ? AND sent_at > ?", canonicalHash, since)
	if conversationID != "" {
		q = q.Where("conversation_id = ?", conversationID)
	}
	err := q.First(&hub).Error
	return &hub, err
}

// GetByPlatformContent 出站回声嗅探：锁本会话、且只回看出站回声窗口内（sent_at > since）的行。
func (r *MessageHubRepository) GetByPlatformContent(ctx context.Context, platform, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	if platform == "" || content == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var hub model.MessageHub
	q := r.db.WithContext(ctx).
		Where("platform = ? AND direction = 'outbound' AND md5(content) = md5(?) AND sent_at > ?", platform, content, since)
	if conversationID != "" {
		q = q.Where("conversation_id = ?", conversationID)
	}
	err := q.Order("sent_at DESC").First(&hub).Error
	return &hub, err
}

// GetByPlatformContentNormalized 同上，只是把空白折叠掉再比（DOM 抖动重报的形态）。
func (r *MessageHubRepository) GetByPlatformContentNormalized(ctx context.Context, platform, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	if platform == "" || content == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var hub model.MessageHub
	q := r.db.WithContext(ctx).
		Where("platform = ? AND direction = 'outbound' AND md5(regexp_replace(content, '\\s+', '', 'g')) = md5(regexp_replace(?, '\\s+', '', 'g')) AND sent_at > ?", platform, content, since)
	if conversationID != "" {
		q = q.Where("conversation_id = ?", conversationID)
	}
	err := q.Order("sent_at DESC").First(&hub).Error
	return &hub, err
}

func (r *MessageHubRepository) ListByConversation(ctx context.Context, conversationID string, page, pageSize int) ([]*model.MessageHub, int64, error) {
	var items []*model.MessageHub
	var total int64
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("conversation_id = ?", conversationID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	err := query.Order("sent_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error
	return items, total, err
}

// Update 更新已存在的消息行（新建走 Create）
//
// 不用 Save：0 行命中会退化成按裸主键 ON CONFLICT，跨租户能把整行搬走/复活。
// 这里用列 map + WHERE id（租户谓词由隔离 callback 注入），0 行即 NotFound。
func (r *MessageHubRepository) Update(ctx context.Context, hub *model.MessageHub) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", hub.ID).
		Updates(map[string]any{
			"platform":        hub.Platform,
			"msg_id":          hub.MsgID,
			"account_id":      hub.AccountID,
			"direction":       hub.Direction,
			"status":          hub.Status,
			"msg_type":        hub.MsgType,
			"sender_id":       hub.SenderID,
			"sender_name":     hub.SenderName,
			"receiver_id":     hub.ReceiverID,
			"receiver_name":   hub.ReceiverName,
			"content":         hub.Content,
			"media_url":       hub.MediaURL,
			"conversation_id": hub.ConversationID,
			"is_group":        hub.IsGroup,
			"group_id":        hub.GroupID,
			"is_ai_reply":     hub.IsAIReply,
			"ai_agent":        hub.AIAgent,
			"trace_id":        hub.TraceID,
			"dedup_hash":      hub.DedupHash,
			"claimed_at":      hub.ClaimedAt,
			"push_attempts":   hub.PushAttempts,
			"push_error":      hub.PushError,
			"is_read":         hub.IsRead,
			"read_at":         hub.ReadAt,
			"sent_at":         hub.SentAt,
			"extra":           hub.Extra,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *MessageHubRepository) Delete(ctx context.Context, id uint) error {
	if r == nil || r.db == nil {
		return nil
	}
	// message_hub 是消息流/出站队列表，claim SQL 按 status 取行不感知软删，
	// 软删行可能被重新领取发送，故保持物理删除。
	//
	// 命中 0 行必须报 ErrRecordNotFound（与 _db.EnsureAffected 同口径）：
	// 此前直接返回 res.Error，删一个不存在的消息也回 200「删除成功」并把该 id
	// 原样回显（2026-11-02 API 全量回归实测），调用方无法区分「删掉了」与
	// 「这个 id 根本不存在」，前端/脚本里的错 id 永远不会暴露。
	return _db.EnsureAffected(r.db.WithContext(ctx).Unscoped().Where("id = ?", id).Delete(&model.MessageHub{}))
}

func (r *MessageHubRepository) GetByPlatformAccountMsgID(ctx context.Context, platform, accountID, msgID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND msg_id = ?", platform, accountID, msgID).
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *MessageHubRepository) GetByDedupHash(ctx context.Context, platform, dedupHash string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || dedupHash == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("platform = ? AND dedup_hash = ?", platform, dedupHash).
		Order("id DESC").
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

type HubListQuery struct {
	Platform       string
	Status         string
	AccountID      string
	ConversationID string
	SenderID       string
	Direction      string
	MsgType        string
	Keyword        string
	IsRead         *bool
	IsGroup        *bool
	StartTime      *time.Time
	EndTime        *time.Time
	Page           int
	PageSize       int
	OrderBy        string
}

func (r *MessageHubRepository) ListByHubQuery(ctx context.Context, q HubListQuery) ([]*model.MessageHub, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 200 {
		q.PageSize = 20
	}

	tx := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	if q.Platform != "" {
		tx = tx.Where("platform = ?", q.Platform)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.AccountID != "" {
		tx = tx.Where("account_id = ?", q.AccountID)
	}
	if q.ConversationID != "" {
		tx = tx.Where("conversation_id = ?", q.ConversationID)
	}
	if q.SenderID != "" {
		tx = tx.Where("sender_id = ?", q.SenderID)
	}
	if q.Direction != "" {
		tx = tx.Where("direction = ?", q.Direction)
	}
	if q.MsgType != "" {
		tx = tx.Where("msg_type = ?", q.MsgType)
	}
	if q.Keyword != "" {
		tx = tx.Where("content LIKE ?", "%"+q.Keyword+"%")
	}
	if q.IsRead != nil {
		tx = tx.Where("is_read = ?", *q.IsRead)
	}
	if q.IsGroup != nil {
		tx = tx.Where("is_group = ?", *q.IsGroup)
	}
	if q.StartTime != nil {
		tx = tx.Where("sent_at >= ?", *q.StartTime)
	}
	if q.EndTime != nil {
		tx = tx.Where("sent_at <= ?", *q.EndTime)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderBy := "sent_at DESC"
	switch q.OrderBy {
	case "sent_at ASC", "sent_at DESC", "created_at ASC", "created_at DESC", "id ASC", "id DESC":
		orderBy = q.OrderBy
	}

	var rows []*model.MessageHub
	if err := tx.Order(orderBy).
		Offset((q.Page - 1) * q.PageSize).
		Limit(q.PageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *MessageHubRepository) GetLastByConversation(ctx context.Context, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	if conversationID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var msg model.MessageHub
	err := r.db.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order(hubNaturalOrder).First(&msg).Error
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

// MessageHubHistoryScope 的账号引用必须由调用方解析为同一真实账号；不得用客户关联扩大集合。
type MessageHubHistoryScope struct {
	Platform   string
	AccountIDs []string
	IsGroup    bool
}

var ErrMessageHubHistoryScope = errors.New("消息历史缺少明确租户、平台或账号作用域")

// ListHistoryConversationRefs 为旧共享上下文 API 判定精确外部引用，不返回消息内容。
// 只查已验证账号引用；不从客户跨账号关联扩大证据范围。
func (r *MessageHubRepository) ListHistoryConversationRefs(ctx context.Context, scope MessageHubHistoryScope, conversationID string) ([]model.MessageHub, error) {
	if strings.TrimSpace(conversationID) == "" {
		return nil, ErrMessageHubHistoryScope
	}
	if _, err := r.historyQuery(ctx, scope, 1); err != nil {
		return nil, err
	}
	tid, _ := tenant.FromContext(ctx)
	var rows []model.MessageHub
	err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Select("platform, is_group, CASE WHEN is_group AND group_id <> '' THEN group_id ELSE conversation_id END AS conversation_id").Distinct().
		Where("tenant_id = ? AND platform = ? AND account_id IN ?", tid, scope.Platform, scope.AccountIDs).
		Where("conversation_id = ? OR (is_group = ? AND group_id = ?)", conversationID, true, conversationID).
		Limit(2).Find(&rows).Error
	return rows, err
}

func (r *MessageHubRepository) historyQuery(ctx context.Context, scope MessageHubHistoryScope, limit int) (*gorm.DB, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || strings.TrimSpace(scope.Platform) == "" || len(scope.AccountIDs) == 0 {
		return nil, ErrMessageHubHistoryScope
	}
	for _, ref := range scope.AccountIDs {
		if strings.TrimSpace(ref) == "" {
			return nil, ErrMessageHubHistoryScope
		}
	}
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND platform = ? AND account_id IN ? AND is_group = ?", tid, scope.Platform, scope.AccountIDs, scope.IsGroup).
		Order(hubNaturalOrder).Limit(limit), nil
}

// ListRecentByConversation 获取来源账号同一会话的双向消息，返回稳定倒序。
func (r *MessageHubRepository) ListRecentByConversation(ctx context.Context, scope MessageHubHistoryScope, conversationID string, limit int) ([]model.MessageHub, error) {
	if strings.TrimSpace(conversationID) == "" {
		return nil, ErrMessageHubHistoryScope
	}
	q, err := r.historyQuery(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	var hubs []model.MessageHub
	err = q.Where("conversation_id = ?", conversationID).Find(&hubs).Error
	return hubs, err
}

// ListRecentByGroup 同一来源账号、同群全部已采集成员，不按当前发送者收窄。
func (r *MessageHubRepository) ListRecentByGroup(ctx context.Context, scope MessageHubHistoryScope, groupID string, limit int) ([]model.MessageHub, error) {
	if !scope.IsGroup || strings.TrimSpace(groupID) == "" {
		return nil, ErrMessageHubHistoryScope
	}
	q, err := r.historyQuery(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	var hubs []model.MessageHub
	err = q.Where("group_id = ?", groupID).Find(&hubs).Error
	return hubs, err
}

// ListRecentBySender 仅用于缺少会话ID的私聊；双向匹配对方，不能跨明确会话或群取证。
func (r *MessageHubRepository) ListRecentBySender(ctx context.Context, scope MessageHubHistoryScope, senderID string, limit int) ([]model.MessageHub, error) {
	if scope.IsGroup || strings.TrimSpace(senderID) == "" {
		return nil, ErrMessageHubHistoryScope
	}
	q, err := r.historyQuery(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	var hubs []model.MessageHub
	err = q.Where("conversation_id = ? AND group_id = ?", "", "").
		Where("sender_id = ? OR receiver_id = ?", senderID, senderID).Find(&hubs).Error
	return hubs, err
}

type MessageHubHistoryWindow struct {
	ConversationID string
	StablePeerID   string
}

func (r *MessageHubRepository) CountSince(ctx context.Context, scope MessageHubHistoryScope, window MessageHubHistoryWindow, afterID uint) (int64, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || strings.TrimSpace(scope.Platform) == "" || len(scope.AccountIDs) == 0 {
		return 0, ErrMessageHubHistoryScope
	}
	if scope.IsGroup && strings.TrimSpace(window.ConversationID) == "" {
		return 0, ErrMessageHubHistoryScope
	}
	if !scope.IsGroup && strings.TrimSpace(window.ConversationID) == "" && strings.TrimSpace(window.StablePeerID) == "" {
		return 0, ErrMessageHubHistoryScope
	}
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND platform = ? AND account_id IN ? AND is_group = ?", tid, scope.Platform, scope.AccountIDs, scope.IsGroup).
		Where("id > ?", afterID).
		Where("direction = ? AND COALESCE(is_ai_reply, false) = false AND recalled_at IS NULL", "inbound").
		Where("TRIM(COALESCE(content, '')) <> ''").
		Where("COALESCE(msg_type, '') IN ('', 'text')")
	if scope.IsGroup {
		q = q.Where("group_id = ?", window.ConversationID)
	} else if strings.TrimSpace(window.ConversationID) != "" {
		q = q.Where("conversation_id = ?", window.ConversationID)
	} else {
		q = q.Where("conversation_id = ? AND group_id = ?", "", "").
			Where("sender_id = ? OR receiver_id = ?", window.StablePeerID, window.StablePeerID)
	}
	var total int64
	err := q.Count(&total).Error
	return total, err
}

// DistinctInboundSenders 返回某群内发过言的成员 sender_id 列表（按发言量降序）。
//
// 画像按会话触发，只会给触发者一人打标签；群内其他成员需要各建一份归属，
// 因此要能一次取出该群的真实发言人。排除 excludeSender 避免重复处理当前客户，
// 并限制上限防止万人大群把一次画像拖成全表扫描。
func (r *MessageHubRepository) DistinctInboundSenders(ctx context.Context, platform, accountID, groupID, excludeSender string) ([]string, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || strings.TrimSpace(platform) == "" || strings.TrimSpace(groupID) == "" {
		return nil, ErrMessageHubHistoryScope
	}
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	const maxGroupMembersPerRun = 500
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Select("sender_id").
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND is_group = true AND group_id = ?",
			tid, platform, accountID, groupID).
		Where("direction = ? AND sender_id <> ''", "inbound")
	if sender := strings.TrimSpace(excludeSender); sender != "" {
		q = q.Where("sender_id <> ?", sender)
	}
	var senders []string
	err := q.Group("sender_id").
		Order("count(*) DESC").
		Limit(maxGroupMembersPerRun).
		Pluck("sender_id", &senders).Error
	return senders, err
}

func (r *MessageHubRepository) CountInboundSinceSender(ctx context.Context, scope MessageHubHistoryScope, window MessageHubHistoryWindow, afterID uint, senderID string) (int64, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || strings.TrimSpace(scope.Platform) == "" || len(scope.AccountIDs) == 0 {
		return 0, ErrMessageHubHistoryScope
	}
	if scope.IsGroup && strings.TrimSpace(window.ConversationID) == "" {
		return 0, ErrMessageHubHistoryScope
	}
	if !scope.IsGroup && strings.TrimSpace(window.ConversationID) == "" && strings.TrimSpace(window.StablePeerID) == "" {
		return 0, ErrMessageHubHistoryScope
	}
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND platform = ? AND account_id IN ? AND is_group = ?", tid, scope.Platform, scope.AccountIDs, scope.IsGroup).
		Where("id > ?", afterID).
		Where("direction = ? AND COALESCE(is_ai_reply, false) = false AND recalled_at IS NULL", "inbound").
		Where("TRIM(COALESCE(content, '')) <> ''").
		Where("COALESCE(msg_type, '') IN ('', 'text')")
	if strings.TrimSpace(senderID) != "" {
		q = q.Where("sender_id = ?", strings.TrimSpace(senderID))
	}
	if scope.IsGroup {
		q = q.Where("group_id = ?", window.ConversationID)
	} else if strings.TrimSpace(window.ConversationID) != "" {
		q = q.Where("conversation_id = ?", window.ConversationID)
	} else {
		q = q.Where("conversation_id = ? AND group_id = ?", "", "").
			Where("sender_id = ? OR receiver_id = ?", window.StablePeerID, window.StablePeerID)
	}
	var total int64
	err := q.Count(&total).Error
	return total, err
}
