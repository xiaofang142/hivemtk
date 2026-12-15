package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	dbpkg "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type FollowUpReminderStore interface {
	Create(ctx context.Context, r *model.FollowUpReminder) error
	GetByID(ctx context.Context, id string) (*model.FollowUpReminder, error)
	Update(ctx context.Context, r *model.FollowUpReminder) error
	ListPending(ctx context.Context, ownerID string, limit int) ([]*model.FollowUpReminder, error)
	ListOverdue(ctx context.Context, ownerID string, now time.Time) ([]*model.FollowUpReminder, error)
	ListRange(ctx context.Context, ownerID string, start, end time.Time) ([]*model.FollowUpReminder, error)
}

var ErrReminderProcessed = errors.New("提醒已处理")

type FollowUpReminderRepository struct{ db *gorm.DB }

func NewFollowUpReminderRepositoryWithDB(db *gorm.DB) *FollowUpReminderRepository {
	if db == nil {
		db = dbpkg.GetDB()
	}
	return &FollowUpReminderRepository{db: db}
}

func NewFollowUpReminderRepository() *FollowUpReminderRepository {
	return NewFollowUpReminderRepositoryWithDB(nil)
}

func (r *FollowUpReminderRepository) scoped(ctx context.Context) *gorm.DB {
	tenantID := tenant.WriteTenantID(ctx)
	query := withTx(ctx, r.db).Model(&model.FollowUpReminder{})
	if tenantID == 0 {
		_ = query.AddError(errors.New("缺少租户上下文"))
	}
	return query.Where("tenant_id = ?", tenantID)
}

func (r *FollowUpReminderRepository) Create(ctx context.Context, row *model.FollowUpReminder) error {
	if row == nil {
		return errors.New("提醒为空")
	}
	row.TenantID = tenant.WriteTenantID(ctx)
	if row.TenantID == 0 {
		return errors.New("缺少租户上下文")
	}
	if row.Status == "" {
		row.Status = "pending"
	}
	return withTx(ctx, r.db).Create(row).Error
}

func (r *FollowUpReminderRepository) GetByID(ctx context.Context, id string) (*model.FollowUpReminder, error) {
	q := r.scoped(ctx)
	var row model.FollowUpReminder
	if err := q.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *FollowUpReminderRepository) Update(ctx context.Context, row *model.FollowUpReminder) error {
	res := r.scoped(ctx).Where("id = ? AND status = ? AND customer_id = ? AND owner_id = ?", row.ID, "pending", row.CustomerID, row.OwnerID).
		Select("Status", "CompletedAt", "Description", "DueAt", "SourceAccountID").Updates(row)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrReminderProcessed
	}
	return nil
}

func (r *FollowUpReminderRepository) ListPending(ctx context.Context, ownerID string, limit int) ([]*model.FollowUpReminder, error) {
	q := r.scoped(ctx)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows := []*model.FollowUpReminder{}
	err := q.Where("status = ?", "pending").Order("priority DESC, due_at ASC").Find(&rows).Error
	return rows, err
}

func (r *FollowUpReminderRepository) ListOverdue(ctx context.Context, ownerID string, now time.Time) ([]*model.FollowUpReminder, error) {
	q := r.scoped(ctx)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	rows := []*model.FollowUpReminder{}
	err := q.Where("status = ? AND due_at < ?", "pending", now).Order("due_at ASC").Find(&rows).Error
	return rows, err
}

func (r *FollowUpReminderRepository) ListRange(ctx context.Context, ownerID string, start, end time.Time) ([]*model.FollowUpReminder, error) {
	q := r.scoped(ctx)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	rows := []*model.FollowUpReminder{}
	err := q.Where("status = ? AND due_at >= ? AND due_at < ?", "pending", start, end).
		Order("due_at ASC").Find(&rows).Error
	return rows, err
}

func (r *FollowUpReminderRepository) GetByActionKey(ctx context.Context, actionKey string) (*model.FollowUpReminder, error) {
	if actionKey == "" {
		return nil, nil
	}
	var row model.FollowUpReminder
	err := r.scoped(ctx).Where("action_key = ?", actionKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *FollowUpReminderRepository) ListByCustomerIDs(ctx context.Context, customerIDs []string) ([]*model.FollowUpReminder, error) {
	if len(customerIDs) == 0 {
		return []*model.FollowUpReminder{}, nil
	}
	rows := []*model.FollowUpReminder{}
	err := r.scoped(ctx).Where("customer_id IN ?", customerIDs).Order("due_at ASC, id ASC").Find(&rows).Error
	return rows, err
}
