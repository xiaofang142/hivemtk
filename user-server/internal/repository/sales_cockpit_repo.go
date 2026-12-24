package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

type SalesCockpitRepository struct {
	db *gorm.DB
}

func NewSalesCockpitRepository() *SalesCockpitRepository {
	return NewSalesCockpitRepositoryWithDB(_db.GetDB())
}

func NewSalesCockpitRepositoryWithDB(db *gorm.DB) *SalesCockpitRepository {
	return &SalesCockpitRepository{db: db}
}

func (r *SalesCockpitRepository) CountWhere(ctx context.Context, table, cond string, args ...any) int64 {
	count, err := r.CountWhereWithError(ctx, table, cond, args...)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("table", table).Msg("sales cockpit count failed")
		return 0
	}
	return count
}

func (r *SalesCockpitRepository) CountWhereWithError(ctx context.Context, table, cond string, args ...any) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	query := r.db.WithContext(ctx).Table(table)
	if table == (model.SOPExecution{}).TableName() {
		query = query.Model(&model.SOPExecution{})
		if cond == "created_at >= ? AND (state IN ('running','pending','completed') OR status IN ('running','pending','completed'))" {
			cond = "created_at >= ? AND status IN ('running','pending','completed')"
		}
	}
	var n int64
	err := query.Where(cond, args...).Count(&n).Error
	return n, err
}

func (r *SalesCockpitRepository) LLMRouteStats(ctx context.Context, since string) ([]map[string]any, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	out := []map[string]any{}
	if err := r.db.WithContext(ctx).Table("llm_routing_logs").
		Select("scenario, provider, COUNT(*) AS calls, "+
			"COALESCE(AVG(latency_ms),0) AS avg_latency, COALESCE(SUM(cost),0) AS total_cost").
		Where("created_at >= ?", since).
		Group("scenario, provider").
		Order("calls DESC").Limit(10).
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *SalesCockpitRepository) ChannelHealth(ctx context.Context) ([]map[string]any, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	out := []map[string]any{}
	if err := r.db.WithContext(ctx).Table("platform_accounts").
		Select("group_code AS platform, status, COUNT(*) AS cnt").
		Group("group_code, status").
		Order("cnt DESC").Limit(30).
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *SalesCockpitRepository) IntentDistribution(ctx context.Context, since time.Time) ([]map[string]any, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	out := []map[string]any{}
	if err := r.db.WithContext(ctx).Table("intent_records").
		Select("intent_type AS intent, COUNT(*) AS cnt").
		Where("created_at >= ? AND source = 'fine_grained'", since).
		Group("intent_type").
		Order("cnt DESC").Limit(12).
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *SalesCockpitRepository) TopTools(ctx context.Context, since time.Time) ([]map[string]any, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	out := []map[string]any{}
	if err := r.db.WithContext(ctx).Table("message_trace").
		Select("node AS tool_name, COUNT(*) AS calls").
		Where("created_at >= ?", since).
		Group("node").
		Order("calls DESC").Limit(10).
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}
