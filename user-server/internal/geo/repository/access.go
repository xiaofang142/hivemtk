package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/geo/model"
	hivemodel "hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type GeoAccessRepository interface {
	HasExplicitAccess(ctx context.Context) (bool, error)
}

type geoAccessRepo struct {
	db *gorm.DB
}

func NewGeoAccessRepository() GeoAccessRepository {
	return &geoAccessRepo{db: _db.GetDB()}
}

func NewGeoAccessRepositoryWithDB(db *gorm.DB) GeoAccessRepository {
	return &geoAccessRepo{db: db}
}

func (r *geoAccessRepo) HasExplicitAccess(ctx context.Context) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("geo access repository not initialized")
	}
	var configCount int64
	if err := r.db.WithContext(ctx).Model(&model.GeoConfig{}).Count(&configCount).Error; err != nil {
		return false, err
	}
	if configCount > 0 {
		return true, nil
	}
	var moduleCount int64
	err := r.db.WithContext(ctx).Model(&hivemodel.TenantModule{}).
		Where("module_key = ?", hivemodel.ModuleGEO).
		Where("status = ?", hivemodel.TenantModuleActive).
		Where("expires_at IS NULL OR expires_at > ?", time.Now()).
		Where("source IN ?", []string{
			hivemodel.TenantModuleSourcePurchase,
			hivemodel.TenantModuleSourceDependency,
			hivemodel.TenantModuleSourceManual,
		}).
		Count(&moduleCount).Error
	if err != nil {
		return false, err
	}
	return moduleCount > 0, nil
}
