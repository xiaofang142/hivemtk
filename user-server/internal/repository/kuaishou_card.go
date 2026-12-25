package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type KuaishouCardRepository interface {
	Create(ctx context.Context, card *model.KuaishouCard) (*model.KuaishouCard, error)
	Update(ctx context.Context, card *model.KuaishouCard) (*model.KuaishouCard, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*model.KuaishouCard, error)
	GetList(ctx context.Context, req CardListFilter) ([]model.KuaishouCard, int64, error)
	IncrementViewCount(ctx context.Context, id uint) (*model.KuaishouCard, error)
	IncrementLikeCount(ctx context.Context, id uint) error
	IncrementShareCount(ctx context.Context, id uint) error
	CreateActivity(ctx context.Context, activity *model.KuaishouCardActivity) error
	UpdateShortLinkID(ctx context.Context, id uint, shortLinkID uint) error
}

type kuaishouCardRepository struct {
	db *gorm.DB
}

func NewKuaishouCardRepository(db *gorm.DB) KuaishouCardRepository {
	return &kuaishouCardRepository{db: db}
}

func (r *kuaishouCardRepository) Create(ctx context.Context, card *model.KuaishouCard) (*model.KuaishouCard, error) {
	card.Platform = model.CardPlatformKuaishou
	if err := r.db.WithContext(ctx).Create(card).Error; err != nil {
		return nil, err
	}
	return card, nil
}

func (r *kuaishouCardRepository) Update(ctx context.Context, card *model.KuaishouCard) (*model.KuaishouCard, error) {
	card.Platform = model.CardPlatformKuaishou
	if err := _db.SaveWholeRow(r.db.WithContext(ctx), card); err != nil {
		return nil, err
	}
	return card, nil
}

func (r *kuaishouCardRepository) Delete(ctx context.Context, id uint) error {
	return _db.EnsureAffected(cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("id = ?", id).Delete(&model.Card{}))
}

func (r *kuaishouCardRepository) GetByID(ctx context.Context, id uint) (*model.KuaishouCard, error) {
	return findCardRecord(ctx, r.db, model.CardPlatformKuaishou, id)
}

func (r *kuaishouCardRepository) GetList(ctx context.Context, req CardListFilter) ([]model.KuaishouCard, int64, error) {
	var cards []model.KuaishouCard
	var total int64

	query := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou)

	if req.Keyword != "" {
		query = query.Where("title LIKE ? OR tags LIKE ?", "%"+req.Keyword+"%", "%"+req.Keyword+"%")
	}
	if req.IsActive != nil {
		query = query.Where("is_active = ?", *req.IsActive)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page, pageSize := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	if err := query.Order("created_at DESC").Offset(offset).Limit(pageSize).Find(&cards).Error; err != nil {
		return nil, 0, err
	}

	return cards, total, nil
}

func (r *kuaishouCardRepository) IncrementViewCount(ctx context.Context, id uint) (*model.KuaishouCard, error) {
	if err := cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error; err != nil {
		return nil, err
	}
	return r.GetByID(ctx, id)
}

func (r *kuaishouCardRepository) IncrementLikeCount(ctx context.Context, id uint) error {
	if _, err := findCardRecord(ctx, r.db, model.CardPlatformKuaishou, id); err != nil {
		return err
	}
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("id = ?", id).UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error
}

func (r *kuaishouCardRepository) IncrementShareCount(ctx context.Context, id uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("id = ?", id).UpdateColumn("share_count", gorm.Expr("share_count + 1")).Error
}

func (r *kuaishouCardRepository) CreateActivity(ctx context.Context, activity *model.KuaishouCardActivity) error {
	activity.Platform = model.CardPlatformKuaishou
	if activity.ActivityType == "" {
		return errors.New("kuaishou card activity type required")
	}
	return r.db.WithContext(ctx).Create(activity).Error
}

func (r *kuaishouCardRepository) UpdateShortLinkID(ctx context.Context, id uint, shortLinkID uint) error {
	return cardRecordQuery(r.db.WithContext(ctx), model.CardPlatformKuaishou).Where("id = ?", id).Update("short_link_id", shortLinkID).Error
}
