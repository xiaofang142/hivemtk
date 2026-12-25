package repository

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type KuaishouCardStatsDailyResult struct {
	Date         string
	ActivityType string
	Count        int
}

type KuaishouRecentActivity struct {
	ID        uint
	CardID    uint
	CardTitle string
	Action    string
	UserIP    string
	UserAgent string
	ExtraData string
	CreatedAt time.Time
}

type KuaishouCardStatsRepository interface {
	GetCardByID(ctx context.Context, cardID uint) (*model.KuaishouCard, error)
	CountCardViews(ctx context.Context, cardID uint) (int64, error)
	CountCardViewsInRange(ctx context.Context, cardID uint, startDate, endDate time.Time) (int64, error)
	GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate time.Time, groupBy string) ([]KuaishouCardStatsDailyResult, error)
	CountTotalCards(ctx context.Context) (int64, error)
	CountActiveCards(ctx context.Context) (int64, error)
	CountTotalViews(ctx context.Context, startDate, endDate time.Time) (int64, error)
	GetPopularCards(ctx context.Context, limit int) ([]model.KuaishouCard, error)
	GetOverallDailyStats(ctx context.Context, startDate, endDate time.Time, groupBy string) ([]KuaishouCardStatsDailyResult, error)
	GetRecentActivitiesWithJoin(ctx context.Context, limit int) ([]KuaishouRecentActivity, error)
	GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]KuaishouRecentActivity, error)
	CreateActivity(ctx context.Context, activity *model.KuaishouCardActivity) error
	IncrementViewCount(ctx context.Context, id uint) error
}

type kuaishouCardStatsRepository struct {
	db *gorm.DB
}

func NewKuaishouCardStatsRepository(db *gorm.DB) KuaishouCardStatsRepository {
	return &kuaishouCardStatsRepository{db: db}
}

func (r *kuaishouCardStatsRepository) GetCardByID(ctx context.Context, cardID uint) (*model.KuaishouCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformKuaishou, cardID)
}

func (r *kuaishouCardStatsRepository) CountCardViews(ctx context.Context, cardID uint) (int64, error) {
	var n int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Where("card_id = ? AND activity_type = ?", cardID, "view").
		Count(&n).Error
	return n, err
}

func dateGroupExpr(groupBy string) string {
	switch groupBy {
	case "week":
		return "TO_CHAR(DATE_TRUNC('week', created_at), 'YYYY-MM-DD')"
	case "month":
		return "TO_CHAR(DATE_TRUNC('month', created_at), 'YYYY-MM-DD')"
	default:
		return "TO_CHAR(DATE(created_at), 'YYYY-MM-DD')"
	}
}

func (r *kuaishouCardStatsRepository) CountCardViewsInRange(ctx context.Context, cardID uint, startDate, endDate time.Time) (int64, error) {
	var n int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Where("card_id = ? AND activity_type = ? AND created_at >= ? AND created_at <= ?", cardID, "view", startDate, endDate).
		Count(&n).Error
	return n, err
}

func (r *kuaishouCardStatsRepository) GetCardDailyStats(ctx context.Context, cardID uint, startDate, endDate time.Time, groupBy string) ([]KuaishouCardStatsDailyResult, error) {
	var results []KuaishouCardStatsDailyResult
	expr := dateGroupExpr(groupBy)
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Select(expr+" as date, activity_type, COUNT(*) as count").
		Where("card_id = ? AND created_at BETWEEN ? AND ?", cardID, startDate, endDate).
		Group(expr + ", activity_type").
		Order("date ASC").
		Scan(&results).Error
	return results, err
}

func (r *kuaishouCardStatsRepository) CountTotalCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Count(&n).Error
	return n, err
}

func (r *kuaishouCardStatsRepository) CountActiveCards(ctx context.Context) (int64, error) {
	var n int64
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("is_active = ?", true).Count(&n).Error
	return n, err
}

func (r *kuaishouCardStatsRepository) CountTotalViews(ctx context.Context, startDate, endDate time.Time) (int64, error) {
	var n int64
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Where("activity_type = ? AND created_at BETWEEN ? AND ?", "view", startDate, endDate).
		Count(&n).Error
	return n, err
}

func (r *kuaishouCardStatsRepository) GetPopularCards(ctx context.Context, limit int) ([]model.KuaishouCard, error) {
	var cards []model.KuaishouCard
	err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("is_active = ?", true).
		Order("view_count DESC").Limit(limit).Find(&cards).Error
	return cards, err
}

func (r *kuaishouCardStatsRepository) GetOverallDailyStats(ctx context.Context, startDate, endDate time.Time, groupBy string) ([]KuaishouCardStatsDailyResult, error) {
	dateExpr := "TO_CHAR(DATE(created_at), 'YYYY-MM-DD')"
	switch groupBy {
	case "week":
		dateExpr = "TO_CHAR(DATE_TRUNC('week', created_at), 'YYYY-MM-DD')"
	case "month":
		dateExpr = "TO_CHAR(DATE_TRUNC('month', created_at), 'YYYY-MM-DD')"
	}

	var results []KuaishouCardStatsDailyResult
	err := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Select(dateExpr+" as date, activity_type, COUNT(*) as count").
		Where("created_at BETWEEN ? AND ?", startDate, endDate).
		Group(dateExpr + ", activity_type").
		Order("date ASC").
		Scan(&results).Error
	return results, err
}

func (r *kuaishouCardStatsRepository) GetRecentActivitiesWithJoin(ctx context.Context, limit int) ([]KuaishouRecentActivity, error) {
	var results []KuaishouRecentActivity
	err := r.db.WithContext(ctx).
		Table("card_activities AS ca").
		Select("ca.id, ca.card_id, c.title as card_title, ca.activity_type as action, ca.ip_address as user_ip, ca.user_agent, ca.extra_data, ca.created_at").
		Joins("LEFT JOIN cards AS c ON ca.platform = c.platform AND ca.card_id = c.id").
		Where("ca.platform = ? AND c.platform = ? AND ca.activity_type = ?", model.CardPlatformKuaishou, model.CardPlatformKuaishou, "view").
		Order("ca.created_at DESC").
		Limit(limit).
		Scan(&results).Error
	return results, err
}

func (r *kuaishouCardStatsRepository) GetRecentActivitiesByCard(ctx context.Context, cardID uint, limit int) ([]KuaishouRecentActivity, error) {
	var results []KuaishouRecentActivity
	err := r.db.WithContext(ctx).
		Table("card_activities AS ca").
		Select("ca.id, ca.card_id, c.title as card_title, ca.activity_type as action, ca.ip_address as user_ip, ca.user_agent, ca.extra_data, ca.created_at").
		Joins("LEFT JOIN cards AS c ON ca.platform = c.platform AND ca.card_id = c.id").
		Where("ca.platform = ? AND c.platform = ? AND ca.card_id = ? AND ca.activity_type = ?", model.CardPlatformKuaishou, model.CardPlatformKuaishou, cardID, "view").
		Order("ca.created_at DESC").
		Limit(limit).
		Scan(&results).Error
	return results, err
}

func (r *kuaishouCardStatsRepository) CreateActivity(ctx context.Context, activity *model.KuaishouCardActivity) error {
	activity.Platform = model.CardPlatformKuaishou
	if err := r.db.WithContext(ctx).Create(activity).Error; err != nil {
		return fmt.Errorf("记录活动失败: %w", err)
	}
	return nil
}

func (r *kuaishouCardStatsRepository) IncrementViewCount(ctx context.Context, id uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).
		Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error
}
