package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var ErrCustomerProfileTenantRequired = errors.New("客户画像域访问缺少已确认的租户上下文")

type CustomerProfileRuleRepository interface {
	GetByScope(ctx context.Context, scope string, scopeID uint) (*model.CustomerProfileRule, error)
	Create(ctx context.Context, m *model.CustomerProfileRule) error
	Update(ctx context.Context, id int64, updates map[string]any) error
	Delete(ctx context.Context, id int64) error
}

type customerProfileRuleRepo struct {
	db *gorm.DB
}

func NewCustomerProfileRuleRepository() CustomerProfileRuleRepository {
	return &customerProfileRuleRepo{db: _db.GetDB()}
}

func NewCustomerProfileRuleRepositoryWithDB(db *gorm.DB) CustomerProfileRuleRepository {
	return &customerProfileRuleRepo{db: db}
}

func (r *customerProfileRuleRepo) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, gorm.ErrInvalidDB
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return nil, 0, ErrCustomerProfileTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	return r.db.WithContext(ctx).Where("tenant_id = ?", tid), tid, nil
}

func (r *customerProfileRuleRepo) GetByScope(ctx context.Context, scope string, scopeID uint) (*model.CustomerProfileRule, error) {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var m model.CustomerProfileRule
	err = q.Where("scope = ? AND scope_id = ?", scope, scopeID).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *customerProfileRuleRepo) Create(ctx context.Context, m *model.CustomerProfileRule) error {
	_, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if m == nil {
		return errors.New("规则为空")
	}
	m.TenantID = tid
	row := struct {
		Rule    *model.CustomerProfileRule `gorm:"embedded"`
		Enabled bool                       `gorm:"column:enabled"`
	}{Rule: m, Enabled: m.Enabled}
	return r.db.WithContext(ctx).Table(m.TableName()).Create(&row).Error
}

func (r *customerProfileRuleRepo) Update(ctx context.Context, id int64, updates map[string]any) error {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	res := q.Model(&model.CustomerProfileRule{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *customerProfileRuleRepo) Delete(ctx context.Context, id int64) error {
	q, _, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	return q.Where("id = ?", id).Delete(&model.CustomerProfileRule{}).Error
}
