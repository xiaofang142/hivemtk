package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type TikTokActivityFilter struct {
	CardID uint
	Start  time.Time
	Until  time.Time
}

type TikTokDailyViews struct {
	Date      string
	ViewCount int64
}

type TikTokCardRepository interface {
	Create(ctx context.Context, card *model.TikTokCard) (*model.TikTokCard, error)
	Update(ctx context.Context, card *model.TikTokCard) (*model.TikTokCard, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*model.TikTokCard, error)
	GetList(ctx context.Context, req CardListFilter) ([]model.TikTokCard, int64, error)
	IncrementViewCount(ctx context.Context, id uint) error
	CreateActivity(ctx context.Context, activity *model.TikTokCardActivity) error
	GetOverallStats(ctx context.Context) (int64, int64, int64, []model.TikTokCard, error)
	CountViewsByDate(ctx context.Context, filter TikTokActivityFilter) ([]TikTokDailyViews, error)
	ListRecentActivities(ctx context.Context, filter TikTokActivityFilter, limit int) ([]model.TikTokCardActivity, error)
}

type tiktokCardRepository struct {
	db *gorm.DB
}

func NewTikTokCardRepositoryDefault() TikTokCardRepository {
	return NewTikTokCardRepository(GetDB())
}

func NewTikTokCardRepository(db *gorm.DB) TikTokCardRepository {
	return &tiktokCardRepository{db: db}
}

func (r *tiktokCardRepository) Create(ctx context.Context, card *model.TikTokCard) (*model.TikTokCard, error) {
	card.Platform = model.CardPlatformTiktok
	if err := r.db.WithContext(ctx).Create(card).Error; err != nil {
		return nil, err
	}
	return card, nil
}

func (r *tiktokCardRepository) Update(ctx context.Context, card *model.TikTokCard) (*model.TikTokCard, error) {
	if card == nil {
		return nil, errors.New("tiktok card: nil 不是更新对象")
	}
	card.Platform = model.CardPlatformTiktok
	if err := _db.SaveWholeRow(r.db.WithContext(ctx), card); err != nil {
		return nil, err
	}
	return card, nil
}

func (r *tiktokCardRepository) Delete(ctx context.Context, id uint) error {
	return _db.EnsureAffected(cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).Where("id = ?", id).Delete(&model.Card{}))
}

func (r *tiktokCardRepository) GetByID(ctx context.Context, id uint) (*model.TikTokCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformTiktok, id)
}

func (r *tiktokCardRepository) GetList(ctx context.Context, req CardListFilter) ([]model.TikTokCard, int64, error) {
	var cards []model.TikTokCard
	var total int64

	page := 1
	pageSize := 20
	if req.Page > 0 {
		page = req.Page
	}
	if req.PageSize > 0 {
		pageSize = req.PageSize
	}
	if pageSize > 200 {
		pageSize = 200
	}

	base := func() *gorm.DB {
		q := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok)
		if req.Keyword != "" {
			like := "%" + req.Keyword + "%"
			q = q.Where("title LIKE ? OR description LIKE ? OR tags LIKE ?", like, like, like)
		}
		if req.IsActive != nil {
			q = q.Where("is_active = ?", *req.IsActive)
		}
		return q
	}

	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := base().Order("created_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Find(&cards).Error; err != nil {
		return nil, 0, err
	}

	return cards, total, nil
}

func (r *tiktokCardRepository) IncrementViewCount(ctx context.Context, id uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).
		Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error
}

func (r *tiktokCardRepository) CreateActivity(ctx context.Context, activity *model.TikTokCardActivity) error {
	activity.Platform = model.CardPlatformTiktok
	return r.db.WithContext(ctx).Create(activity).Error
}

func (r *tiktokCardRepository) GetOverallStats(ctx context.Context) (int64, int64, int64, []model.TikTokCard, error) {
	var totalCards, activeCards, totalViews int64

	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).Count(&totalCards).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).Where("is_active = ?", true).Count(&activeCards).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).Select("COALESCE(SUM(view_count), 0)").Row().Scan(&totalViews); err != nil {
		return 0, 0, 0, nil, err
	}

	var popular []model.TikTokCard
	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok).Order("view_count DESC").Limit(5).Find(&popular).Error; err != nil {
		return 0, 0, 0, nil, err
	}

	return totalCards, activeCards, totalViews, popular, nil
}

func (r *tiktokCardRepository) activities(ctx context.Context, filter TikTokActivityFilter) *gorm.DB {
	query := cardActivityRecordQuery(r.db.WithContext(ctx), model.CardPlatformTiktok)
	if filter.CardID != 0 {
		query = query.Where("card_id = ?", filter.CardID)
	}
	if !filter.Start.IsZero() {
		query = query.Where("created_at >= ?", filter.Start)
	}
	if !filter.Until.IsZero() {
		query = query.Where("created_at < ?", filter.Until)
	}
	return query
}

func (r *tiktokCardRepository) CountViewsByDate(ctx context.Context, filter TikTokActivityFilter) ([]TikTokDailyViews, error) {
	var counts []TikTokDailyViews
	err := r.activities(ctx, filter).Where("activity_type = ?", "view").
		Select("TO_CHAR(created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS date, COUNT(*) AS view_count").
		Group("date").Find(&counts).Error
	return counts, err
}

func (r *tiktokCardRepository) ListRecentActivities(ctx context.Context, filter TikTokActivityFilter, limit int) ([]model.TikTokCardActivity, error) {
	if limit < 1 {
		limit = 10
	}
	if limit > 200 {
		limit = 200
	}
	var list []model.TikTokCardActivity
	if err := r.activities(ctx, filter).Order("created_at DESC, id DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
