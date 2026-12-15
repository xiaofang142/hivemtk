package repository

import (
	"context"

	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type CrossAccountSearchRow struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Phone           string `json:"phone,omitempty"`
	Email           string `json:"email,omitempty"`
	SourceChannel   string `json:"source_channel"`
	SourceAccountID string `json:"source_account_id,omitempty"`
	CompanyID       *int64 `json:"company_id"`
}

type CrossAccountSearchRepository interface {
	SearchCustomersByScope(ctx context.Context, tid uint, filter CustomerScopeFilter) ([]CrossAccountSearchRow, int64, error)
}

type crossAccountSearchRepo struct {
	db *gorm.DB
}

func NewCrossAccountSearchRepository() CrossAccountSearchRepository {
	return &crossAccountSearchRepo{db: db.GetDB()}
}

func NewCrossAccountSearchRepositoryWithDB(dbh *gorm.DB) CrossAccountSearchRepository {
	return &crossAccountSearchRepo{db: dbh}
}

func (r *crossAccountSearchRepo) SearchCustomersByScope(ctx context.Context, tid uint, filter CustomerScopeFilter) ([]CrossAccountSearchRow, int64, error) {
	current, ok := tenant.FromContext(ctx)
	if !ok || current != tid || tenant.IsSystemScope(ctx) || r.db == nil {
		return nil, 0, gorm.ErrInvalidValue
	}
	if filter.DenyAll || (filter.RestrictedAccounts && len(filter.SourceAccountIDs) == 0 && len(filter.AccountRules) == 0) {
		return []CrossAccountSearchRow{}, 0, nil
	}
	if ctx.Value(txContextKey{}) == nil {
		ctx = context.WithValue(ctx, txContextKey{}, r.db.WithContext(ctx))
	}
	filter.ExcludeMerged = true
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 || filter.PageSize > 100 {
		filter.PageSize = 20
	}
	query := scopedCustomerRows(ctx, filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]CrossAccountSearchRow, 0, filter.PageSize)
	err := query.Select("id, name, phone, email, source_channel, source_account_id, company_id").
		Order("updated_at DESC, id DESC").Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize).Find(&rows).Error
	return rows, total, err
}
