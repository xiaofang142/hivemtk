package repository

import (
	"context"
	"fmt"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type DouyinCardStatsTempStat struct {
	Date   string
	Action string
	Count  int
}

type DouyinCardStatsRepository interface {
	GetCardByID(ctx context.Context, cardID uint) (*model.DouyinCard, error)
	CountCardViews(ctx context.Context, cardID uint) (int64, error)
	GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate, groupBy string) ([]DouyinCardStatsTempStat, error)
	GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]model.DouyinCardActivity, error)
	CountTotalCards(ctx context.Context) (int64, error)
	CountActiveCards(ctx context.Context) (int64, error)
	CountTotalViews(ctx context.Context) (int64, error)
	GetTopCards(ctx context.Context, limit int) ([]model.DouyinCard, error)
	GetOverallDailyStats(ctx context.Context, startDate, endDate, groupBy string) ([]DouyinCardStatsTempStat, error)
	GetRecentActivities(ctx context.Context, limit int) ([]model.DouyinCardActivity, error)
	CreateActivity(ctx context.Context, activity *model.DouyinCardActivity) error
	IncrementCardViewCount(ctx context.Context, cardID uint) error
}

type douyinCardStatsRepository struct {
	db *gorm.DB
}

func NewDouyinCardStatsRepository(db *gorm.DB) DouyinCardStatsRepository {
	return &douyinCardStatsRepository{db: db}
}

func (r *douyinCardStatsRepository) GetCardByID(ctx context.Context, cardID uint) (*model.DouyinCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformDouyin, cardID)
}

func (r *douyinCardStatsRepository) CountCardViews(ctx context.Context, cardID uint) (int64, error) {
	var views int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).
		Where("card_id = ? AND activity_type = ?", cardID, "view").
		Count(&views).Error
	return views, err
}

func applyDouyinStatsGroupBy(query *gorm.DB, groupBy string) *gorm.DB {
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

func (r *douyinCardStatsRepository) GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate, groupBy string) ([]DouyinCardStatsTempStat, error) {
	query := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("card_id = ?", cardID)
	if startDate != "" {
		query = query.Where("created_at >= ?::date", startDate)
	}
	if endDate != "" {
		query = query.Where("created_at < (?::date + interval '1 day')", endDate)
	}
	query = applyDouyinStatsGroupBy(query, groupBy)
	var stats []DouyinCardStatsTempStat
	if err := query.Scan(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

func (r *douyinCardStatsRepository) GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]model.DouyinCardActivity, error) {
	var activities []model.DouyinCardActivity
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).
		Where("card_id = ? AND activity_type = ?", cardID, "view").
		Order("created_at DESC").Limit(limit).Find(&activities).Error
	return activities, err
}

func (r *douyinCardStatsRepository) CountTotalCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Count(&n).Error
	return n, err
}

func (r *douyinCardStatsRepository) CountActiveCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("is_active = ?", true).Count(&n).Error
	return n, err
}

func (r *douyinCardStatsRepository) CountTotalViews(ctx context.Context) (int64, error) {
	var n int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("activity_type = ?", "view").Count(&n).Error
	return n, err
}

func (r *douyinCardStatsRepository) GetTopCards(ctx context.Context, limit int) ([]model.DouyinCard, error) {
	var cards []model.DouyinCard
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Order("view_count DESC").Limit(limit).Find(&cards).Error
	return cards, err
}

func (r *douyinCardStatsRepository) GetOverallDailyStats(ctx context.Context, startDate, endDate, groupBy string) ([]DouyinCardStatsTempStat, error) {
	query := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin)
	if startDate != "" {
		query = query.Where("created_at >= ?::date", startDate)
	}
	if endDate != "" {
		query = query.Where("created_at < (?::date + interval '1 day')", endDate)
	}
	query = applyDouyinStatsGroupBy(query, groupBy)
	var stats []DouyinCardStatsTempStat
	if err := query.Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

func (r *douyinCardStatsRepository) GetRecentActivities(ctx context.Context, limit int) ([]model.DouyinCardActivity, error) {
	var activities []model.DouyinCardActivity
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("activity_type = ?", "view").
		Order("created_at DESC").Limit(limit).Find(&activities).Error
	return activities, err
}

func (r *douyinCardStatsRepository) CreateActivity(ctx context.Context, activity *model.DouyinCardActivity) error {
	activity.Platform = model.CardPlatformDouyin
	if err := r.db.WithContext(ctx).Create(activity).Error; err != nil {
		return fmt.Errorf("记录活动失败: %w", err)
	}
	return nil
}

func (r *douyinCardStatsRepository) IncrementCardViewCount(ctx context.Context, cardID uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).
		Where("id = ?", cardID).
		Update("view_count", gorm.Expr("view_count + 1")).Error
}
