package repository

import (
	"context"
	_db "hivemtk-user/internal/pkg/db"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type HCArticleRowRepo struct {
	ID        uint64    `gorm:"column:id"`
	Title     string    `gorm:"column:title"`
	Category  string    `gorm:"column:category"`
	Summary   string    `gorm:"column:summary"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

type HCCategoryRow struct {
	Category string `gorm:"column:category"`
	Cnt      int64  `gorm:"column:cnt"`
}

type HCTopArticleRow struct {
	ID    uint64 `gorm:"column:id"`
	Title string `gorm:"column:title"`
	Views int64  `gorm:"column:views"`
}

type HelpCenterTestRecordRow = model.HelpCenterTestRecord

type HelpCenterRepository struct {
	db *gorm.DB
}

func NewHelpCenterRepository() *HelpCenterRepository {
	return NewHelpCenterRepositoryWithDB(_db.GetDB())
}

func NewHelpCenterRepositoryWithDB(db *gorm.DB) *HelpCenterRepository {
	return &HelpCenterRepository{db: db}
}

func (r *HelpCenterRepository) CategoryStats(ctx context.Context) ([]HCCategoryRow, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var rows []HCCategoryRow
	err := r.db.WithContext(ctx).
		Table("knowledge_documents").
		Select("COALESCE(NULLIF(category,''),'未分类') AS category, COUNT(*) AS cnt").
		Where("public_visible = ? AND hc_status = ?", true, "published").
		Group("category").Order("cnt DESC").
		Scan(&rows).Error
	return rows, err
}

func (r *HelpCenterRepository) TopArticlesByViews(ctx context.Context, limit int) ([]HCTopArticleRow, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	out := []HCTopArticleRow{}
	err := r.db.WithContext(ctx).
		Model(&model.KnowledgeDocument{}).
		Select("id, title, hc_views AS views").
		Where("public_visible = ? AND hc_status = ?", true, "published").
		Order("hc_views DESC").Limit(limit).
		Scan(&out).Error
	return out, err
}

func (r *HelpCenterRepository) IncArticleViews(ctx context.Context, id uint64) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).
		Model(&model.KnowledgeDocument{}).
		Where("id = ?", id).
		UpdateColumn("hc_views", gorm.Expr("hc_views + 1")).Error
}

func (r *HelpCenterRepository) ListPublicArticles(ctx context.Context, category, q string, limit int) ([]HCArticleRowRepo, map[uint64]string, error) {
	if r == nil || r.db == nil {
		return nil, nil, gorm.ErrInvalidDB
	}
	qry := r.db.WithContext(ctx).
		Table("knowledge_documents").
		Select("id, title, COALESCE(NULLIF(category,''),'未分类') AS category, updated_at").
		Where("public_visible = ? AND hc_status = ?", true, "published")
	if category != "" && category != "未分类" {
		qry = qry.Where("category = ?", category)
	} else if category == "未分类" {
		qry = qry.Where("category = ''")
	}
	if q != "" {
		like := "%" + q + "%"
		qry = qry.Where("title ILIKE ? OR id IN (SELECT document_id FROM knowledge_chunks WHERE content ILIKE ? AND knowledge_chunks.tenant_id = knowledge_documents.tenant_id)", like, like)
	}
	rows := []HCArticleRowRepo{}
	if err := qry.Order("updated_at DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}

	summaries := map[uint64]string{}
	if len(rows) > 0 {
		ids := make([]uint64, 0, len(rows))
		for _, a := range rows {
			ids = append(ids, a.ID)
		}
		type ck struct {
			DocumentID uint64 `gorm:"column:document_id"`
			Content    string `gorm:"column:content"`
		}
		var cks []ck
		if err := r.db.WithContext(ctx).
			Table("knowledge_chunks").
			Select("DISTINCT ON (document_id) document_id, content").
			Where("document_id IN ?", ids).
			Order("document_id ASC, chunk_index ASC").Find(&cks).Error; err == nil {
			for _, c := range cks {
				summaries[c.DocumentID] = c.Content
			}
		}
	}
	return rows, summaries, nil
}

func (r *HelpCenterRepository) GetPublicArticle(ctx context.Context, id uint64) (map[string]any, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var doc struct {
		ID        uint64
		Title     string
		Category  string
		UpdatedAt time.Time
	}
	err := r.db.WithContext(ctx).
		Table("knowledge_documents").
		Select("id, title, COALESCE(NULLIF(category,''),'未分类') AS category, updated_at").
		Where("id = ? AND public_visible = ? AND hc_status = ?", id, true, "published").
		Scan(&doc).Error
	if err != nil {
		return nil, err
	}
	if doc.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var cks []struct {
		Content string
	}
	if err := r.db.WithContext(ctx).
		Table("knowledge_chunks").
		Select("content").
		Where("document_id = ?", id).
		Order("chunk_index ASC").Limit(100).
		Scan(&cks).Error; err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, c := range cks {
		sb.WriteString(c.Content)
		sb.WriteString("\n\n")
	}
	return map[string]any{
		"id": doc.ID, "title": doc.Title, "category": doc.Category,
		"updated_at": doc.UpdatedAt, "content": sb.String(),
	}, nil
}

func (r *HelpCenterRepository) SetArticleVisibility(ctx context.Context, docID uint64, visible bool) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	updates := map[string]any{"public_visible": visible}
	if visible {
		updates["hc_status"] = "published"
	} else {
		updates["hc_status"] = gorm.Expr("CASE WHEN hc_status = ? THEN ? ELSE hc_status END", "published", "draft")
	}
	res := r.db.WithContext(ctx).
		Table("knowledge_documents").
		Where("id = ?", docID).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *HelpCenterRepository) SetArticleStatus(ctx context.Context, docID uint64, status string) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).
		Table("knowledge_documents").
		Where("id = ?", docID).
		Updates(map[string]any{"hc_status": status, "public_visible": status == "published"})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *HelpCenterRepository) CreateTestRecord(ctx context.Context, rec *HelpCenterTestRecordRow) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Create(rec).Error
}
