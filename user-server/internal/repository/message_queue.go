package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type MessageQueueRepository struct {
	db *gorm.DB
}

func NewMessageQueueRepository() *MessageQueueRepository {
	return &MessageQueueRepository{db: _db.GetDB()}
}

func NewMessageQueueRepositoryWithDB(db *gorm.DB) *MessageQueueRepository {
	return &MessageQueueRepository{db: db}
}

func (r *MessageQueueRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

func (r *MessageQueueRepository) CreateBatch(ctx context.Context, status *model.WhatsAppQueueStatus, messages []*model.WhatsAppMessageQueue) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(status).Error; err != nil {
			return err
		}
		return tx.CreateInBatches(&messages, 500).Error
	})
}

func (r *MessageQueueRepository) ListMessagesByQueueID(ctx context.Context, queueID string) ([]model.WhatsAppMessageQueue, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var rows []model.WhatsAppMessageQueue
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, errors.New("群发队列缺少租户")
	}
	q := applyListLimit(r.db.WithContext(ctx).Where("tenant_id = ? AND queue_id = ?", tenantID, queueID).Order("id ASC"), 500)
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *MessageQueueRepository) RecordOutcome(ctx context.Context, record *model.WhatsappGroupMessage, queueStatus string) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || record == nil || record.TenantID != tenantID {
		return errors.New("群发回执租户无效")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		message := tx.Model(&model.WhatsAppMessageQueue{}).
			Where("tenant_id = ? AND queue_id = ? AND message_id = ? AND status = ?", tenantID, record.QueueID, record.MessageID, "pending").
			Update("status", record.Status)
		if message.Error != nil {
			return message.Error
		}
		if message.RowsAffected != 1 {
			return errors.New("待处理队列消息不存在或不唯一")
		}
		changes := map[string]any{"updated_at": gorm.Expr("NOW()")}
		switch record.Status {
		case "sent":
			changes["sent"] = gorm.Expr("sent + 1")
		case "failed":
			changes["failed"] = gorm.Expr("failed + 1")
		}
		if queueStatus != "pending" {
			changes["status"] = queueStatus
		}
		queue := tx.Model(&model.WhatsAppQueueStatus{}).
			Where("tenant_id = ? AND queue_id = ?", tenantID, record.QueueID).UpdateColumns(changes)
		if queue.Error != nil {
			return queue.Error
		}
		if queue.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return tx.Create(record).Error
	})
}

func (r *MessageQueueRepository) GetQueueStatusByQueueID(ctx context.Context, queueID string) (*model.WhatsAppQueueStatus, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var status model.WhatsAppQueueStatus
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, errors.New("群发队列缺少租户")
	}
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND queue_id = ?", tenantID, queueID).First(&status).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &status, nil
}

func (r *MessageQueueRepository) ListQueueStatuses(ctx context.Context, page, limit int) ([]model.WhatsAppQueueStatus, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, gorm.ErrInvalidDB
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, 0, errors.New("群发队列缺少租户")
	}
	var total int64
	q := r.db.WithContext(ctx).Model(&model.WhatsAppQueueStatus{}).Where("tenant_id = ?", tenantID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 || limit < 1 || total == 0 || int64(page-1) > (total-1)/int64(limit) {
		return nil, total, nil
	}
	var rows []model.WhatsAppQueueStatus
	err := q.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&rows).Error
	return rows, total, err
}
