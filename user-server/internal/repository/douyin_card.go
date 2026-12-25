package repository

import (
	"context"
	"fmt"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

type CardListFilter struct {
	Page     int
	PageSize int
	Keyword  string
	IsActive *bool
}

type DouyinCardRepository interface {
	Create(ctx context.Context, card *model.DouyinCard) (*model.DouyinCard, error)
	Update(ctx context.Context, card *model.DouyinCard) (*model.DouyinCard, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*model.DouyinCard, error)
	GetList(ctx context.Context, req CardListFilter) ([]model.DouyinCard, int64, error)
	IncrementViewCount(ctx context.Context, id uint) (*model.DouyinCard, error)
	IncrementLikeCount(ctx context.Context, id uint) error
	IncrementShareCount(ctx context.Context, id uint) error
}

type douyinCardRepository struct {
	db *gorm.DB
}

func NewDouyinCardRepository(db *gorm.DB) DouyinCardRepository {
	return &douyinCardRepository{db: db}
}

func (r *douyinCardRepository) Create(ctx context.Context, card *model.DouyinCard) (*model.DouyinCard, error) {
	card.Platform = model.CardPlatformDouyin
	if err := r.db.WithContext(ctx).Create(card).Error; err != nil {
		return nil, err
	}
	return card, nil
}

func (r *douyinCardRepository) Update(ctx context.Context, card *model.DouyinCard) (*model.DouyinCard, error) {
	logger.Infof("更新抖音卡片，ID: %d, ShortLinkID: %d", card.ID, card.ShortLinkID)

	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("id = ?", card.ID).Update("short_link_id", card.ShortLinkID).Error; err != nil {
		return nil, fmt.Errorf("更新short_link_id失败: %v", err)
	}

	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("id = ?", card.ID).Updates(map[string]any{
		"title":          card.Title,
		"description":    card.Description,
		"image_url":      card.ImageURL,
		"redirect_url":   card.RedirectURL,
		"domain_pool_id": card.DomainPoolID,
		"tags":           card.Tags,
		"view_count":     card.ViewCount,
		"is_active":      card.IsActive,
	}).Error; err != nil {
		return nil, fmt.Errorf("更新其他字段失败: %v", err)
	}

	logger.Infof("更新抖音卡片成功")

	updatedCard, err := findCardRecord(ctx, r.db, model.CardPlatformDouyin, card.ID)
	if err != nil {
		return nil, err
	}

	return updatedCard, nil
}

func (r *douyinCardRepository) Delete(ctx context.Context, id uint) error {
	result := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("id = ?", id).Delete(&model.Card{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *douyinCardRepository) GetByID(ctx context.Context, id uint) (*model.DouyinCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformDouyin, id)
}

func (r *douyinCardRepository) GetList(ctx context.Context, req CardListFilter) ([]model.DouyinCard, int64, error) {
	var cards []model.DouyinCard
	var total int64

	query := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin)

	if req.Keyword != "" {
		query = query.Where("(title LIKE ? OR description LIKE ? OR tags LIKE ?)",
			"%"+req.Keyword+"%", "%"+req.Keyword+"%", "%"+req.Keyword+"%")
	}

	if req.IsActive != nil {
		query = query.Where("is_active = ?", *req.IsActive)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if req.Page > 0 && req.PageSize > 0 {
		offset := (req.Page - 1) * req.PageSize
		query = query.Offset(offset).Limit(req.PageSize)
	}

	if err := query.Order("created_at DESC, id DESC").Find(&cards).Error; err != nil {
		return nil, 0, err
	}

	return cards, total, nil
}

func (r *douyinCardRepository) IncrementViewCount(ctx context.Context, id uint) (*model.DouyinCard, error) {
	res := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).
		Where("id = ?", id).
		Update("view_count", gorm.Expr("view_count + ?", 1))
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}

	return findCardRecord(ctx, r.db, model.CardPlatformDouyin, id)
}

func (r *douyinCardRepository) IncrementLikeCount(ctx context.Context, id uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("id = ?", id).Update("like_count", gorm.Expr("like_count + ?", 1)).Error
}

func (r *douyinCardRepository) IncrementShareCount(ctx context.Context, id uint) error {
	if _, err := findCardRecord(ctx, r.db, model.CardPlatformDouyin, id); err != nil {
		return err
	}
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformDouyin).Where("id = ?", id).Update("share_count", gorm.Expr("share_count + ?", 1)).Error
}
