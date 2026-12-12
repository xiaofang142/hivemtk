package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type AIPerformanceRepository struct {
	db *gorm.DB
}

func NewAIPerformanceRepository(db *gorm.DB) *AIPerformanceRepository {
	return &AIPerformanceRepository{db: db}
}

func NewAIPerformanceRepositoryFromGlobal() *AIPerformanceRepository {
	return &AIPerformanceRepository{db: GetDB()}
}

func (r *AIPerformanceRepository) CountSessionsSince(ctx context.Context, since time.Time, cond string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	if cond == "(agent_id IS NULL OR agent_id = '')" {
		cond = "(agent_id IS NULL OR agent_id = 0)"
	}
	var n int64
	q := r.db.WithContext(ctx).Model(&model.CustomerSession{}).Where("created_at >= ?", since)
	if cond != "" {
		q = q.Where(cond)
	}
	err := q.Count(&n).Error
	return n, err
}

type LLMRoutingScenarioRow struct {
	Scenario string  `gorm:"column:scenario"`
	Cnt      int64   `gorm:"column:cnt"`
	Cost     float64 `gorm:"column:cost"`
}

func (r *AIPerformanceRepository) SumLLMRoutingByScenario(ctx context.Context, since time.Time) ([]LLMRoutingScenarioRow, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var lrs []LLMRoutingScenarioRow
	err := r.db.WithContext(ctx).Model(&model.LLMRoutingLog{}).
		Select("scenario, COUNT(*) AS cnt, COALESCE(SUM(cost),0) AS cost").
		Where("created_at >= ?", since).
		Group("scenario").Scan(&lrs).Error
	return lrs, err
}
