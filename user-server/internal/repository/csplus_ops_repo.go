// csplus_ops_repo.go 客服增强操作聚合仓储（DLQ/会话优先级/暂缓/自定义属性）（五层 L5）
package repository

import (
	"context"
	"errors"
	_db "hivemtk-user/internal/pkg/db"
	"time"

	"gorm.io/gorm"
)

// ErrCSPlusOpsStoreUnavailable 表示仓储没有可用的 DB 句柄（装配错误）。
// 不能返回 (0, nil)：管理端会把"0 条失败消息"当成健康的空队列。
var ErrCSPlusOpsStoreUnavailable = errors.New("csplus ops repository: db not ready")

// CSPlusOpsRepository 客服增强 DB 操作收口
type CSPlusOpsRepository struct {
	db *gorm.DB
}

// NewCSPlusOpsRepository 构造（无参，内部取全局 DB；对齐 customer_session.go 先例）
func NewCSPlusOpsRepository() *CSPlusOpsRepository {
	return &CSPlusOpsRepository{db: _db.GetDB()}
}

// NewCSPlusOpsRepositoryWithDB 显式注入 DB（测试用）
func NewCSPlusOpsRepositoryWithDB(db *gorm.DB) *CSPlusOpsRepository {
	return &CSPlusOpsRepository{db: db}
}

// DLQFailedMessageRow 死信列表行
type DLQFailedMessageRow struct {
	ID        uint
	Platform  string
	MsgID     string
	Direction string
	Content   string
	Extra     []byte
	UpdatedAt time.Time
}

// CountFailedMessages 统计 failed 消息总数
func (r *CSPlusOpsRepository) CountFailedMessages(ctx context.Context) (int64, error) {
	if r.db == nil {
		return 0, ErrCSPlusOpsStoreUnavailable
	}
	var total int64
	err := r.db.WithContext(ctx).Table("message_hub").Where("status = 'failed'").Count(&total).Error
	return total, err
}

// ListFailedMessages 死信列表（最近发送失败优先）
//
// 排序键必须写列名 `sent_at`：Select 里 `sent_at AS updated_at` 之后，
// `ORDER BY updated_at` 在 PG 里解析到的是**输出列**（即 sent_at），
// 既没有 NULLS LAST 也不是注释承诺的"更新时间倒序"。
func (r *CSPlusOpsRepository) ListFailedMessages(ctx context.Context, limit int) ([]DLQFailedMessageRow, error) {
	if r.db == nil {
		return nil, ErrCSPlusOpsStoreUnavailable
	}
	var src []DLQFailedMessageRow
	err := r.db.WithContext(ctx).Table("message_hub").
		Select("id, group_code AS platform, msg_id, direction, content, extra, sent_at AS updated_at").
		Where("status = 'failed'").
		Order("sent_at DESC NULLS LAST, id DESC").Limit(limit).Scan(&src).Error
	return src, err
}

// RetryFailedMessage 单条重试: failed→pending，返回是否命中
func (r *CSPlusOpsRepository) RetryFailedMessage(ctx context.Context, id uint) (bool, error) {
	if r.db == nil {
		return false, ErrCSPlusOpsStoreUnavailable
	}
	res := r.db.WithContext(ctx).Table("message_hub").
		Where("id = ? AND status = 'failed'", id).
		Update("status", "pending")
	return res.RowsAffected > 0, res.Error
}

// DropFailedMessage 丢弃死信（删除），返回是否命中
func (r *CSPlusOpsRepository) DropFailedMessage(ctx context.Context, id uint) (bool, error) {
	if r.db == nil {
		return false, ErrCSPlusOpsStoreUnavailable
	}
	res := r.db.WithContext(ctx).Table("message_hub").Where("id = ? AND status = 'failed'", id).Delete(nil)
	return res.RowsAffected > 0, res.Error
}

// BatchRetryFailed 批量重试（单批上限 500 防风暴）
//
// GORM 的 UPDATE 只会渲染 UPDATE/SET/WHERE（callbacks.go: updateClauses），
// 直接链上的 Limit(500) 被静默丢弃 —— 一条语句会把整个 failed 积压全部翻成
// pending。这里把批次约束放进子查询，并重新带上 status='failed' 谓词，
// 使 SELECT 与 UPDATE 之间的状态变化不会被无条件覆盖。
func (r *CSPlusOpsRepository) BatchRetryFailed(ctx context.Context) (int64, error) {
	if r.db == nil {
		return 0, ErrCSPlusOpsStoreUnavailable
	}
	ids := r.db.WithContext(ctx).Table("message_hub").
		Select("id").Where("status = 'failed'").Order("id ASC").Limit(500)
	res := r.db.WithContext(ctx).Table("message_hub").
		Where("status = 'failed'").
		Where("id IN (?)", ids).
		Update("status", "pending")
	return res.RowsAffected, res.Error
}

// UpdateSessionFieldBySessionID 按 session_id 更新会话字段，返回是否命中
func (r *CSPlusOpsRepository) UpdateSessionFieldBySessionID(ctx context.Context, sessionID, field string, value any) (bool, error) {
	if r.db == nil {
		return false, ErrCSPlusOpsStoreUnavailable
	}
	res := r.db.WithContext(ctx).Table("customer_sessions").
		Where("session_id = ?", sessionID).
		Update(field, value)
	return res.RowsAffected > 0, res.Error
}

// RecoverSnoozed cron 到期恢复：snoozed_until 已过 → 置 NULL（返回恢复条数）
func (r *CSPlusOpsRepository) RecoverSnoozed(ctx context.Context) (int64, error) {
	if r.db == nil {
		return 0, ErrCSPlusOpsStoreUnavailable
	}
	res := r.db.WithContext(ctx).Table("customer_sessions").
		Where("snoozed_until IS NOT NULL AND snoozed_until < NOW()").
		Update("snoozed_until", nil)
	return res.RowsAffected, res.Error
}

// GetCustomerCustomAttributes 读客户 custom_attributes 原文
func (r *CSPlusOpsRepository) GetCustomerCustomAttributes(ctx context.Context, customerID string) (string, error) {
	if r.db == nil {
		return "", ErrCSPlusOpsStoreUnavailable
	}
	var curStr string
	err := r.db.WithContext(ctx).Table("customers").
		Select("COALESCE(NULLIF(custom_attributes::text,''), '{}')").
		Where("id = ?", customerID).Scan(&curStr).Error
	return curStr, err
}

// UpdateCustomerCustomAttributes 写客户 custom_attributes，返回是否命中
func (r *CSPlusOpsRepository) UpdateCustomerCustomAttributes(ctx context.Context, customerID, raw string) (bool, error) {
	if r.db == nil {
		return false, ErrCSPlusOpsStoreUnavailable
	}
	res := r.db.WithContext(ctx).Table("customers").
		Where("id = ?", customerID).
		Update("custom_attributes", raw)
	return res.RowsAffected > 0, res.Error
}
