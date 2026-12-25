package repository

import (
	"context"
	"fmt"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type XiaohongshuCardStatsTempStat struct {
	Date   string
	Action string
	Count  int
}

type XiaohongshuCardStatsRepository interface {
	GetCardByID(ctx context.Context, cardID uint) (*model.XiaohongshuCard, error)
	CountCardViews(ctx context.Context, cardID uint) (int64, error)
	GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate, groupBy string) ([]XiaohongshuCardStatsTempStat, error)
	GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]model.XiaohongshuCardActivity, error)
	CountTotalCards(ctx context.Context) (int64, error)
	CountActiveCards(ctx context.Context) (int64, error)
	CountTotalViews(ctx context.Context) (int64, error)
	GetTopCards(ctx context.Context, limit int) ([]model.XiaohongshuCard, error)
	GetOverallDailyStats(ctx context.Context, startDate, endDate, groupBy string) ([]XiaohongshuCardStatsTempStat, error)
	GetRecentActivities(ctx context.Context, limit int) ([]model.XiaohongshuCardActivity, error)
	CreateActivity(ctx context.Context, activity *model.XiaohongshuCardActivity) error
	IncrementCardViewCount(ctx context.Context, cardID uint) error
}

type xiaohongshuCardStatsRepository struct {
	db *gorm.DB
}

func NewXiaohongshuCardStatsRepository(db *gorm.DB) XiaohongshuCardStatsRepository {
	return &xiaohongshuCardStatsRepository{db: db}
}

func (r *xiaohongshuCardStatsRepository) GetCardByID(ctx context.Context, cardID uint) (*model.XiaohongshuCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformXiaohongshu, cardID)
}

func (r *xiaohongshuCardStatsRepository) CountCardViews(ctx context.Context, cardID uint) (int64, error) {
	var views int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).
		Where("card_id = ? AND activity_type = ?", cardID, "view").
		Count(&views).Error
	return views, err
}

func applyXiaohongshuCardStatsGroupBy(query *gorm.DB, groupBy string) *gorm.DB {
	bucket := "DATE(created_at)"
	switch groupBy {
	case "week":
		bucket = "TO_CHAR(DATE_TRUNC('week', created_at), 'YYYY-MM-DD')"
	case "month":
		bucket = "TO_CHAR(created_at, 'YYYY-MM')"
	}
	return query.Select(bucket + " as date, activity_type as action, COUNT(*) as count").
		Group(bucket + ", activity_type").
		Order("date, action")
}

func (r *xiaohongshuCardStatsRepository) GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate, groupBy string) ([]XiaohongshuCardStatsTempStat, error) {
	query := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("card_id = ?", cardID)
	if startDate != "" {
		query = query.Where("created_at >= ?::date", startDate)
	}
	if endDate != "" {
		query = query.Where("created_at < (?::date + interval '1 day')", endDate)
	}
	query = applyXiaohongshuCardStatsGroupBy(query, groupBy)
	var stats []XiaohongshuCardStatsTempStat
	if err := query.Scan(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

func clampStatsLimit(limit int) int {
	if limit < 1 {
		return 100
	}
	if limit > 1000 {
		return 1000
	}
	return limit
}

func (r *xiaohongshuCardStatsRepository) GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]model.XiaohongshuCardActivity, error) {
	var activities []model.XiaohongshuCardActivity
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).
		Where("card_id = ? AND activity_type = ?", cardID, "view").
		Order("created_at DESC").Limit(clampStatsLimit(limit)).Find(&activities).Error
	return activities, err
}

func (r *xiaohongshuCardStatsRepository) CountTotalCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Count(&n).Error
	return n, err
}

func (r *xiaohongshuCardStatsRepository) CountActiveCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("is_active = ?", true).Count(&n).Error
	return n, err
}

func (r *xiaohongshuCardStatsRepository) CountTotalViews(ctx context.Context) (int64, error) {
	var n int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("activity_type = ?", "view").Count(&n).Error
	return n, err
}

func (r *xiaohongshuCardStatsRepository) GetTopCards(ctx context.Context, limit int) ([]model.XiaohongshuCard, error) {
	var cards []model.XiaohongshuCard
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).
		Order("view_count DESC").Limit(clampStatsLimit(limit)).Find(&cards).Error
	return cards, err
}

func (r *xiaohongshuCardStatsRepository) GetOverallDailyStats(ctx context.Context, startDate, endDate, groupBy string) ([]XiaohongshuCardStatsTempStat, error) {
	query := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu)
	if startDate != "" {
		query = query.Where("created_at >= ?::date", startDate)
	}
	if endDate != "" {
		query = query.Where("created_at < (?::date + interval '1 day')", endDate)
	}
	query = applyXiaohongshuCardStatsGroupBy(query, groupBy)
	var stats []XiaohongshuCardStatsTempStat
	if err := query.Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

func (r *xiaohongshuCardStatsRepository) GetRecentActivities(ctx context.Context, limit int) ([]model.XiaohongshuCardActivity, error) {
	var activities []model.XiaohongshuCardActivity
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).
		Where("activity_type = ?", "view").
		Order("created_at DESC").Limit(clampStatsLimit(limit)).Find(&activities).Error
	return activities, err
}

func (r *xiaohongshuCardStatsRepository) CreateActivity(ctx context.Context, activity *model.XiaohongshuCardActivity) error {
	activity.Platform = model.CardPlatformXiaohongshu
	if err := r.db.WithContext(ctx).Create(activity).Error; err != nil {
		return fmt.Errorf("记录活动失败: %w", err)
	}
	return nil
}

func (r *xiaohongshuCardStatsRepository) IncrementCardViewCount(ctx context.Context, cardID uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).
		Where("id = ?", cardID).
		Update("view_count", gorm.Expr("view_count + 1")).Error
}
