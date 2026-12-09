package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrTenantEditionStoreUnavailable = errors.New("tenant edition store unavailable")

type TenantEditionRepository struct {
	db *gorm.DB
}

func NewTenantEditionRepository(gormDB *gorm.DB) *TenantEditionRepository {
	return &TenantEditionRepository{db: gormDB}
}

func NewTenantEditionRepositoryDefault() *TenantEditionRepository {
	return NewTenantEditionRepository(_db.GetDB())
}

func (r *TenantEditionRepository) Available() bool {
	return r != nil && r.db != nil
}

func (r *TenantEditionRepository) Get(ctx context.Context, tenantID uint) (string, bool, error) {
	if !r.Available() || tenantID == 0 {
		return "", false, ErrTenantEditionStoreUnavailable
	}
	var row model.TenantEditionSetting
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.VersionType, true, nil
}

func (r *TenantEditionRepository) Upsert(ctx context.Context, tenantID uint, versionType string, updatedBy uint) error {
	if !r.Available() || tenantID == 0 {
		return ErrTenantEditionStoreUnavailable
	}
	row := model.TenantEditionSetting{TenantID: tenantID, VersionType: versionType, UpdatedBy: updatedBy}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"version_type", "updated_by", "updated_at"}),
	}).Create(&row).Error
}

func (r *TenantEditionRepository) Delete(ctx context.Context, tenantID uint) (bool, error) {
	if !r.Available() || tenantID == 0 {
		return false, ErrTenantEditionStoreUnavailable
	}
	result := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Delete(&model.TenantEditionSetting{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
