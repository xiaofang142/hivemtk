package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type XiaohongshuCardRepository interface {
	Create(ctx context.Context, card *model.XiaohongshuCard) (*model.XiaohongshuCard, error)
	Update(ctx context.Context, card *model.XiaohongshuCard) (*model.XiaohongshuCard, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*model.XiaohongshuCard, error)
	GetList(ctx context.Context, req CardListFilter) ([]model.XiaohongshuCard, int64, error)
	IncrementViewCount(ctx context.Context, id uint) (*model.XiaohongshuCard, error)
	CreateActivity(ctx context.Context, activity *model.XiaohongshuCardActivity) error
	UpdateShortLinkID(ctx context.Context, id uint, shortLinkID uint) error
}

type xiaohongshuCardRepository struct {
	db *gorm.DB
}

func NewXiaohongshuCardRepository(db *gorm.DB) XiaohongshuCardRepository {
	return &xiaohongshuCardRepository{
		db: db,
	}
}

func (r *xiaohongshuCardRepository) Create(ctx context.Context, card *model.XiaohongshuCard) (*model.XiaohongshuCard, error) {
	card.Platform = model.CardPlatformXiaohongshu
	if err := r.db.WithContext(ctx).Create(card).Error; err != nil {
		return nil, err
	}
	return card, nil
}

func (r *xiaohongshuCardRepository) Update(ctx context.Context, card *model.XiaohongshuCard) (*model.XiaohongshuCard, error) {
	if card == nil || card.ID == 0 {
		return nil, errors.New("xiaohongshu card: 缺主键，不能整行回写")
	}
	card.Platform = model.CardPlatformXiaohongshu
	if err := _db.SaveWholeRow(r.db.WithContext(ctx), card); err != nil {
		return nil, err
	}
	return card, nil
}

func (r *xiaohongshuCardRepository) Delete(ctx context.Context, id uint) error {
	return _db.EnsureAffected(cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("id = ?", id).Delete(&model.Card{}))
}

func (r *xiaohongshuCardRepository) GetByID(ctx context.Context, id uint) (*model.XiaohongshuCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformXiaohongshu, id)
}

func (r *xiaohongshuCardRepository) GetList(ctx context.Context, req CardListFilter) ([]model.XiaohongshuCard, int64, error) {
	var cards []model.XiaohongshuCard
	var total int64

	page, pageSize := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	base := func() *gorm.DB {
		q := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu)
		if req.Keyword != "" {
			q = q.Where("title LIKE ? OR description LIKE ? OR tags LIKE ?",
				"%"+req.Keyword+"%", "%"+req.Keyword+"%", "%"+req.Keyword+"%")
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

func (r *xiaohongshuCardRepository) IncrementViewCount(ctx context.Context, id uint) (*model.XiaohongshuCard, error) {
	card, err := findCardRecord(ctx, r.db, model.CardPlatformXiaohongshu, id)
	if err != nil {
		return nil, err
	}
	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error; err != nil {
		return nil, err
	}
	card.ViewCount++

	return card, nil
}

func (r *xiaohongshuCardRepository) CreateActivity(ctx context.Context, activity *model.XiaohongshuCardActivity) error {
	activity.Platform = model.CardPlatformXiaohongshu
	return r.db.WithContext(ctx).Create(activity).Error
}

func (r *xiaohongshuCardRepository) UpdateShortLinkID(ctx context.Context, id uint, shortLinkID uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformXiaohongshu).Where("id = ?", id).Update("short_link_id", shortLinkID).Error
}
