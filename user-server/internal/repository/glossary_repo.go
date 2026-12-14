package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

type GlossaryRepository struct {
	db *gorm.DB
}

func NewGlossaryRepository() *GlossaryRepository {
	return &GlossaryRepository{db: _db.GetDB()}
}

func NewGlossaryRepositoryWithDB(db *gorm.DB) *GlossaryRepository {
	if db == nil {
		return &GlossaryRepository{db: _db.GetDB()}
	}
	return &GlossaryRepository{db: db}
}

func (r *GlossaryRepository) SetDB(_ context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

func (r *GlossaryRepository) GetDB(ctx context.Context) *gorm.DB {
	if r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx)
}

func (r *GlossaryRepository) Create(ctx context.Context, g *model.Glossary) error {
	if g == nil {
		return errors.New("glossary: nil entity")
	}
	var existing model.Glossary
	if err := r.db.WithContext(ctx).Unscoped().
		Where("term_id = ?", g.TermID).First(&existing).Error; err == nil && existing.DeletedAt.Valid {
		now := time.Now()
		if err := r.db.WithContext(ctx).Unscoped().Model(&model.Glossary{}).
			Where("id = ?", existing.ID).
			Updates(map[string]any{
				"category":     g.Category,
				"preserve":     g.Preserve,
				"translations": g.Translations,
				"pattern":      g.Pattern,
				"status":       g.Status,
				"deleted_at":   nil,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		g.ID = existing.ID
		g.TenantID = existing.TenantID
		g.CreatedAt = existing.CreatedAt
		g.UpdatedAt = now
		g.DeletedAt = gorm.DeletedAt{}
		return nil
	}
	now := time.Now()
	if g.CreatedAt.IsZero() {
		g.CreatedAt = now
	}
	g.UpdatedAt = now
	return r.db.WithContext(ctx).Create(g).Error
}

func (r *GlossaryRepository) Update(ctx context.Context, g *model.Glossary) error {
	if g == nil {
		return errors.New("glossary: nil entity")
	}
	if g.ID == 0 {
		return errors.New("glossary: id required")
	}
	g.UpdatedAt = time.Now()
	res := r.db.WithContext(ctx).Model(&model.Glossary{}).
		Where("id = ?", g.ID).
		Select("term_id", "category", "preserve", "translations", "pattern", "status").
		Updates(g)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *GlossaryRepository) Delete(ctx context.Context, termID string) error {
	if termID == "" {
		return errors.New("glossary: empty term_id")
	}
	res := r.db.WithContext(ctx).
		Where("term_id = ?", termID).
		Delete(&model.Glossary{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *GlossaryRepository) GetByTermID(ctx context.Context, termID string) (*model.Glossary, error) {
	if termID == "" {
		return nil, errors.New("glossary: empty term_id")
	}
	var g model.Glossary
	if err := r.db.WithContext(ctx).Where("term_id = ?", termID).First(&g).Error; err != nil {
		return nil, err
	}
	return &g, nil
}

func (r *GlossaryRepository) GetByID(ctx context.Context, id int64) (*model.Glossary, error) {
	var g model.Glossary
	if err := r.db.WithContext(ctx).First(&g, id).Error; err != nil {
		return nil, err
	}
	return &g, nil
}

func (r *GlossaryRepository) ListActive(ctx context.Context) ([]*model.Glossary, error) {
	var list []*model.Glossary
	err := r.db.WithContext(ctx).
		Where("status = ?", "active").
		Order("created_at ASC, id ASC").
		Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (r *GlossaryRepository) ListByCategory(ctx context.Context, category string) ([]*model.Glossary, error) {
	if category == "" {
		return nil, errors.New("glossary: empty category")
	}
	var list []*model.Glossary
	err := r.db.WithContext(ctx).
		Where("status = ? AND category = ?", "active", category).
		Order("created_at ASC, id ASC").
		Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (r *GlossaryRepository) ListAll(ctx context.Context, category, status, keyword string, page, pageSize int) ([]*model.Glossary, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	query, err := tenant.ScopeQuery(ctx, r.db.WithContext(ctx).Model(&model.Glossary{}))
	if err != nil {
		return nil, 0, err
	}
	if category != "" {
		query = query.Where("category = ?", category)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if keyword != "" {
		query = query.Where(`(starts_with(term_id, ?) OR EXISTS (
			SELECT 1 FROM jsonb_each_text(CASE WHEN jsonb_typeof(translations) = 'object' THEN translations END) AS translation
			WHERE strpos(lower(translation.value), lower(?)) > 0
		))`, keyword, keyword)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []*model.Glossary
	if err := query.
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}
