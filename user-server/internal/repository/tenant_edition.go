package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrTenantEditionStoreUnavailable = errors.New("tenant_edition_settings: 未装配数据库句柄")

type TenantEditionRepository interface {
	Available() bool
	Get(ctx context.Context, tenantID uint) (*model.TenantEditionSetting, error)
	Upsert(ctx context.Context, tenantID uint, versionType string, updatedBy uint) error
	// Delete 移除本地设置，使版本类型回落到平台心跳/环境变量。
	// 返回是否确有行被删除，供「恢复跟随平台」区分幂等与真实变更。
	Delete(ctx context.Context, tenantID uint) (bool, error)
}

type tenantEditionRepo struct {
	db *gorm.DB
}

func NewTenantEditionRepository() TenantEditionRepository {
	return &tenantEditionRepo{db: _db.GetDB()}
}

func NewTenantEditionRepositoryWithDB(gormDB *gorm.DB) TenantEditionRepository {
	return &tenantEditionRepo{db: gormDB}
}

func (r *tenantEditionRepo) Available() bool { return r != nil && r.db != nil }

func (r *tenantEditionRepo) Get(ctx context.Context, tenantID uint) (*model.TenantEditionSetting, error) {
	if !r.Available() {
		return nil, ErrTenantEditionStoreUnavailable
	}
	if tenantID == 0 {
		return nil, ErrTenantEditionStoreUnavailable
	}
	var row model.TenantEditionSetting
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *tenantEditionRepo) Upsert(ctx context.Context, tenantID uint, versionType string, updatedBy uint) error {
	if !r.Available() {
		return ErrTenantEditionStoreUnavailable
	}
	if tenantID == 0 {
		return ErrTenantEditionStoreUnavailable
	}
	row := model.TenantEditionSetting{TenantID: tenantID, VersionType: versionType, UpdatedBy: updatedBy}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"version_type", "updated_by", "updated_at"}),
	}).Create(&row).Error
}

func (r *tenantEditionRepo) Delete(ctx context.Context, tenantID uint) (bool, error) {
	if !r.Available() || tenantID == 0 {
		return false, ErrTenantEditionStoreUnavailable
	}
	result := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Delete(&model.TenantEditionSetting{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
