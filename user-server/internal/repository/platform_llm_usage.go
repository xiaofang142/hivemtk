package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrDBNotReady = errors.New("db handle not ready")

type PlatformLLMUsageRepository struct {
	db *gorm.DB
}

func NewPlatformLLMUsageRepository() *PlatformLLMUsageRepository {
	return &PlatformLLMUsageRepository{db: GetDB()}
}

func NewPlatformLLMUsageRepositoryWithDB(db *gorm.DB) *PlatformLLMUsageRepository {
	return &PlatformLLMUsageRepository{db: db}
}

func (r *PlatformLLMUsageRepository) InsertUsageRecord(ctx context.Context, rec *model.PlatformLLMUsageRecord) error {
	if r.db == nil {
		return ErrDBNotReady
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(rec).Error
}

func (r *PlatformLLMUsageRepository) UpsertProviders(ctx context.Context, rows []model.LLMProvider) (int, error) {
	if r.db == nil {
		return 0, ErrDBNotReady
	}
	now := time.Now()
	n := 0
	var firstErr error
	for _, row := range rows {
		row.UpdatedAt = now
		row.CreatedAt = now
		if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "tenant_id"}, {Name: "name"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"display_name", "model", "api_type", "vendor",
				"source", "plan_code", "updated_at",
				"input_price_per_1k_cents", "output_price_per_1k_cents",
			}),
		}).Create(&row).Error; err != nil {
			logger.Warnf("[llm-provider] 平台 provider 落库失败 %s: %v", row.Name, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		n++
	}
	return n, firstErr
}

func (r *PlatformLLMUsageRepository) DeletePlatformProvidersExcept(ctx context.Context, tenantID uint, keepNames []string) error {
	if r.db == nil {
		return ErrDBNotReady
	}
	query := r.db.WithContext(ctx).Where("tenant_id = ? AND source = ?", tenantID, model.LLMSourcePlatform)
	if len(keepNames) > 0 {
		query = query.Where("name NOT IN ?", keepNames)
	}
	return query.Delete(&model.LLMProvider{}).Error
}

func (r *PlatformLLMUsageRepository) GetPlatformPlanPriceByCode(ctx context.Context, planCode string) (inputCents, outputCents int64, err error) {
	if r.db == nil {
		return 0, 0, ErrDBNotReady
	}
	code := strings.TrimSpace(planCode)
	if code == "" {
		return 0, 0, nil
	}
	var row model.LLMProvider
	qerr := r.db.WithContext(ctx).
		Where("source = ? AND plan_code = ?", model.LLMSourcePlatform, code).
		Order("updated_at DESC, id DESC").First(&row).Error
	if errors.Is(qerr, gorm.ErrRecordNotFound) {
		return 0, 0, nil
	}
	if qerr != nil {
		return 0, 0, qerr
	}
	return row.InputPricePer1kCents, row.OutputPricePer1kCents, nil
}

func (r *PlatformLLMUsageRepository) ListUsageRecords(ctx context.Context, page, pageSize int) ([]*model.PlatformLLMUsageRecord, int64, error) {
	if r.db == nil {
		return nil, 0, ErrDBNotReady
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&model.PlatformLLMUsageRecord{})
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []*model.PlatformLLMUsageRecord
	err := base().Order("occurred_at DESC, id DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).Find(&out).Error
	return out, total, err
}
