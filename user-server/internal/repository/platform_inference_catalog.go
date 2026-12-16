package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type PlatformInferenceCatalogRepository struct {
	db *gorm.DB
}

func NewPlatformInferenceCatalogRepository() *PlatformInferenceCatalogRepository {
	return &PlatformInferenceCatalogRepository{db: GetDB()}
}

func NewPlatformInferenceCatalogRepositoryWithDB(db *gorm.DB) *PlatformInferenceCatalogRepository {
	return &PlatformInferenceCatalogRepository{db: db}
}

func (r *PlatformInferenceCatalogRepository) ReplaceProviders(ctx context.Context, capability string, rows []model.PlatformInferenceProvider) (int, error) {
	if r.db == nil {
		return 0, ErrDBNotReady
	}
	now := time.Now()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("capability = ?", capability).Delete(&model.PlatformInferenceProvider{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		prepared := make([]model.PlatformInferenceProvider, 0, len(rows))
		for _, row := range rows {
			row.ID = 0
			row.Capability = capability
			if row.Source == "" {
				row.Source = "platform"
			}
			row.CreatedAt = now
			row.UpdatedAt = now
			prepared = append(prepared, row)
		}
		return tx.Create(&prepared).Error
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

func (r *PlatformInferenceCatalogRepository) ListProviders(ctx context.Context, capability string) ([]model.PlatformInferenceProvider, error) {
	if r.db == nil {
		return nil, ErrDBNotReady
	}
	var rows []model.PlatformInferenceProvider
	if err := r.db.WithContext(ctx).Where("capability = ?", capability).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
