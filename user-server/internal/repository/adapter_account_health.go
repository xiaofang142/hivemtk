package repository

import (
	"context"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

type AdapterAccountHealthRepository struct {
	db *gorm.DB
}

func NewAdapterAccountHealthRepository() *AdapterAccountHealthRepository {
	return &AdapterAccountHealthRepository{db: _db.GetDB()}
}

func NewAdapterAccountHealthRepositoryWithDB(db *gorm.DB) *AdapterAccountHealthRepository {
	return &AdapterAccountHealthRepository{db: db}
}

func (r *AdapterAccountHealthRepository) SetDB(_ context.Context, db *gorm.DB) {
	if r != nil && db != nil {
		r.db = db
	}
}

func (r *AdapterAccountHealthRepository) Create(ctx context.Context, rec *model.AdapterAccountHealth) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Create(rec).Error
}

func (r *AdapterAccountHealthRepository) GetLatestByAccountID(ctx context.Context, accountID uint) (*model.AdapterAccountHealth, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	var rec model.AdapterAccountHealth
	q := r.db.WithContext(ctx).Where("account_id = ?", accountID)
	if tid := tenant.WriteTenantID(ctx); tid != 0 {
		q = q.Where("tenant_id = ?", tid)
	}
	if err := q.Order("reported_at DESC, id DESC").First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *AdapterAccountHealthRepository) ListByAccountIDPaged(ctx context.Context, accountID uint, page, pageSize int) ([]model.AdapterAccountHealth, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&model.AdapterAccountHealth{}).Where("account_id = ?", accountID)
	if tid := tenant.WriteTenantID(ctx); tid != 0 {
		q = q.Where("tenant_id = ?", tid)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.AdapterAccountHealth
	err := q.Order("reported_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

func (r *AdapterAccountHealthRepository) Purge(ctx context.Context) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Where("1 = 1").Delete(&model.AdapterAccountHealth{})
	return res.Error
}
