package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type EmailUnsubscribeRepository interface {
	Create(ctx context.Context, record *model.EmailUnsubscribe) error
	Update(ctx context.Context, record *model.EmailUnsubscribe) error
	Reactivate(ctx context.Context, record *model.EmailUnsubscribe) (bool, error)
	GetByEmail(ctx context.Context, email string) (*model.EmailUnsubscribe, error)
	ExistsByEmail(ctx context.Context, email string) (bool, error)
	DeleteByEmail(ctx context.Context, email string) error
	List(ctx context.Context, page, limit int, keyword string) ([]*model.EmailUnsubscribe, int64, error)
	ListAll(ctx context.Context) ([]*model.EmailUnsubscribe, error)
	// FindTenantIDByJobID 按邮件任务 ID 反查租户（公开退订入口的引导查询）。
	FindTenantIDByJobID(ctx context.Context, jobID string) (uint, error)
}

type emailUnsubscribeRepo struct {
	db *gorm.DB
}

func NewEmailUnsubscribeRepository(db *gorm.DB) EmailUnsubscribeRepository {
	if db == nil {
		db = _db.GetDB()
	}
	return &emailUnsubscribeRepo{db: db}
}

func (r *emailUnsubscribeRepo) Create(ctx context.Context, record *model.EmailUnsubscribe) error {
	return r.db.WithContext(ctx).Create(record).Error
}

func (r *emailUnsubscribeRepo) Update(ctx context.Context, record *model.EmailUnsubscribe) error {
	return saveWholeRow(r.db.WithContext(ctx), record)
}

func (r *emailUnsubscribeRepo) GetByEmail(ctx context.Context, email string) (*model.EmailUnsubscribe, error) {
	var record model.EmailUnsubscribe
	err := r.db.WithContext(ctx).Where("email = ?", email).First(&record).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &record, nil
}

func (r *emailUnsubscribeRepo) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.EmailUnsubscribe{}).Where("email = ?", email).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// Reactivate 把同邮箱的既有记录（含已被软删的）恢复为有效并刷新字段。
//
// 必须 Unscoped：email 唯一索引包含软删行，重新退订时若只用 Create 会撞 23505，
// 上层 IsUnsubscribed 恒 false ⇒ 用户退订后邮件继续发送（合规事故）。
// 返回 false 表示该邮箱没有任何历史记录。
func (r *emailUnsubscribeRepo) Reactivate(ctx context.Context, record *model.EmailUnsubscribe) (bool, error) {
	updates := map[string]any{
		"deleted_at":      nil,
		"reason":          record.Reason,
		"source_link":     record.SourceLink,
		"ip":              record.IP,
		"ua":              record.UA,
		"unsubscribed_at": record.UnsubscribedAt,
		"updated_at":      time.Now(),
	}
	if record.JobID != "" {
		updates["job_id"] = record.JobID
	}
	res := r.db.WithContext(ctx).Unscoped().Model(&model.EmailUnsubscribe{}).
		Where("email = ?", record.Email).Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *emailUnsubscribeRepo) DeleteByEmail(ctx context.Context, email string) error {
	return r.db.WithContext(ctx).Where("email = ?", email).Delete(&model.EmailUnsubscribe{}).Error
}

func (r *emailUnsubscribeRepo) List(ctx context.Context, page, limit int, keyword string) ([]*model.EmailUnsubscribe, int64, error) {
	var records []*model.EmailUnsubscribe
	var total int64

	query := r.db.WithContext(ctx).Model(&model.EmailUnsubscribe{})
	if keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("email LIKE ? OR reason LIKE ?", like, like)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := query.Order("unsubscribed_at DESC").Offset(offset).Limit(limit).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	return records, total, nil
}

func (r *emailUnsubscribeRepo) ListAll(ctx context.Context) ([]*model.EmailUnsubscribe, error) {
	var records []*model.EmailUnsubscribe
	if err := r.db.WithContext(ctx).Order("unsubscribed_at DESC").Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

// FindTenantIDByJobID 是公开退订入口的租户引导：调用方 ctx 尚无租户，
// 只能按全局唯一主键 system-scope 反查，再由上层把结果钉进业务 ctx。
func (r *emailUnsubscribeRepo) FindTenantIDByJobID(ctx context.Context, jobID string) (uint, error) {
	if jobID == "" {
		return 0, nil
	}
	var tenantID uint
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).
		Model(&model.EmailJobs{}).
		Select("tenant_id").
		Where("id = ?", jobID).
		Scan(&tenantID).Error
	return tenantID, err
}
