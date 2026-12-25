package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func setMessageCreationTime(database *gorm.DB, createdAt *time.Time) error {
	if !createdAt.IsZero() {
		return nil
	}
	return database.Raw("SELECT clock_timestamp()").Row().Scan(createdAt)
}

func (r *MessageHubRepository) inMessageAccount(ctx context.Context, platform, accountID string) *MessageHubRepository {
	scoped := *r
	scoped.db = r.db.WithContext(ctx).
		Where("tenant_id = ? AND account_id = ?", tenant.WriteTenantID(ctx), accountID).
		Scopes(groupCodeScope(platform)).
		Session(&gorm.Session{})
	return &scoped
}

func (r *MessageHubRepository) GetByEventIDInScope(ctx context.Context, platform, accountID, conversationID, msgID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || msgID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.inMessageAccount(ctx, platform, accountID).db.
		Where("conversation_id = ? AND msg_id = ?", conversationID, msgID).First(&existing).Error
	return &existing, err
}

func (r *MessageHubRepository) GetByContentHashInAccount(ctx context.Context, platform, accountID, hash, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByContentHash(ctx, hash, conversationID, since)
}

func (r *MessageHubRepository) GetByContentInAccount(ctx context.Context, platform, accountID, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByPlatformContent(ctx, platform, content, conversationID, since)
}

func (r *MessageHubRepository) GetByNormalizedContentInAccount(ctx context.Context, platform, accountID, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByPlatformContentNormalized(ctx, platform, content, conversationID, since)
}

func (r *MessageHubRepository) GetByMessageIdentity(ctx context.Context, message *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil || message == nil || message.MsgID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND direction = ? AND msg_id = ?",
			tenant.WriteTenantID(ctx), message.AccountID, message.ConversationID, message.Direction, message.MsgID).
		Scopes(sourceChannelMessageHubGroupScope(message.GroupCode)).
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *MessageHubRepository) ResolveMessageCreateError(ctx context.Context, message *model.MessageHub, createErr error) error {
	if !isDuplicateKeyErr(createErr) {
		return createErr
	}
	if _, err := r.GetByMessageIdentity(ctx, message); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.Join(createErr, err)
	}
	return createErr
}

// resolveFreeClientSeq 在 client_seq 已被同一会话的其它消息占用时，取该会话的下一个可用序号。
//
// SageX 的 client_seq 由客户端本地计数器分配（nextClientSeq 是 SELECT MAX(...)+1
// 的非原子读-改-写），计数器被清空/重装/迁移后会重新从低位分配，撞上服务端已有的
// 历史序号。uk_mh_client_seq 把这些键拼成唯一索引，碰撞时 INSERT 直接 23505，
// CreateWithInboxTx 原样上抛，消息被丢弃——实测 6 小时丢 145 条（约 16%）。
//
// 顺延而不是丢弃：client_seq 只参与「occurred_at 相同」时的次序兜底
// （hubNaturalOrder 以 COALESCE(occurred_at,sent_at) 为主序），顺延不会打乱消息
// 时间线；而丢掉一条客户消息是不可恢复的。真正判重靠
// (platform,msg_id,conversation_id,direction)，与 client_seq 无关。
func (r *MessageHubRepository) resolveFreeClientSeq(ctx context.Context, tx *gorm.DB, hub *model.MessageHub) error {
	if hub == nil || hub.ClientSeq == nil {
		return nil
	}
	seq := *hub.ClientSeq
	for attempt := 0; attempt < 1000; attempt++ {
		var occupied int
		err := tx.WithContext(ctx).
			Table("message_hub").Scopes(groupCodeScope(hub.GroupCode)).Where(`tenant_id = ? AND account_id = ?
			       AND COALESCE(NULLIF(conversation_key, ''), conversation_id) = ?
			       AND COALESCE(NULLIF(installation_id, ''), '') = ?
			       AND client_seq = ? AND deleted_at IS NULL`,
			tenant.WriteTenantID(ctx), hub.AccountID, hubConversationScopeKey(hub),
			hub.InstallationID, seq).
			Select("count(*)").Scan(&occupied).Error
		if err != nil {
			return err
		}
		if occupied == 0 {
			hub.ClientSeq = &seq
			return nil
		}
		seq++
	}
	hub.ClientSeq = &seq
	return nil
}

// hubConversationScopeKey 复刻 uk_mh_client_seq 里 conversation_key 的归一表达式。
func hubConversationScopeKey(hub *model.MessageHub) string {
	if hub.ConversationKey != "" {
		return hub.ConversationKey
	}
	return hub.ConversationID
}

// isClientSeqConflict 判断这次 23505 是否只来自 client_seq 唯一索引。
//
// 必须按约束名区分：同一次 Create 还可能撞 msg_id 身份索引（那是真重复，
// 该按既有的「已存在即成功」处理，重试没有意义）。带序号的消息才可能重试，
// 无 client_seq 的消息一律不重试。
func isClientSeqConflict(hub *model.MessageHub, err error) bool {
	if hub == nil || hub.ClientSeq == nil || !isDuplicateKeyErr(err) {
		return false
	}
	var pgxErr *pgconn.PgError
	if !errors.As(err, &pgxErr) {
		return false
	}
	return pgxErr.ConstraintName == clientSeqUniqueIndexName
}

// clientSeqUniqueIndexName 是 message_hub 上按安装实例隔离的消息序号唯一索引。
const clientSeqUniqueIndexName = "uk_mh_client_seq"
