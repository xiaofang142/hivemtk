package repository

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ChannelAccountAuthorizationRepository interface {
	ListByUser(ctx context.Context, userID uint) ([]model.ChannelAccountAuthorization, error)
}

type ChannelAccountGrantStore interface {
	ChannelAccountAuthorizationRepository
	ListByTenant(ctx context.Context) ([]model.ChannelAccountAuthorization, error)
	SaveOne(ctx context.Context, row *model.ChannelAccountAuthorization) error
	Replace(ctx context.Context, tenantID, userID uint, rows []model.ChannelAccountAuthorization) error
	Revoke(ctx context.Context, tenantID, userID, accountID uint) error
}

type channelAccountAuthorizationRepository struct{}

func NewChannelAccountAuthorizationRepository() ChannelAccountAuthorizationRepository {
	return &channelAccountAuthorizationRepository{}
}

func NewChannelAccountGrantStore() ChannelAccountGrantStore {
	return &channelAccountAuthorizationRepository{}
}

func grantTenant(ctx context.Context) (uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return 0, gorm.ErrInvalidValue
	}
	return tid, nil
}

func (r *channelAccountAuthorizationRepository) ListByUser(ctx context.Context, userID uint) ([]model.ChannelAccountAuthorization, error) {
	tid, err := grantTenant(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.ChannelAccountAuthorization
	err = dbFromCtx(ctx).Where("tenant_id = ? AND user_id = ?", tid, userID).Order("id").Find(&rows).Error
	return rows, err
}

func (r *channelAccountAuthorizationRepository) ListByTenant(ctx context.Context) ([]model.ChannelAccountAuthorization, error) {
	tid, err := grantTenant(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.ChannelAccountAuthorization
	err = dbFromCtx(ctx).Where("tenant_id = ?", tid).Order("user_id, id").Find(&rows).Error
	return rows, err
}

func withGrantEmployee(ctx context.Context, tenantID, userID uint, change func(*gorm.DB) error) error {
	tid, err := grantTenant(ctx)
	if err != nil || tid != tenantID || userID == 0 {
		return gorm.ErrInvalidValue
	}
	return dbFromCtx(ctx).Transaction(func(tx *gorm.DB) error {
		var employee model.SystemUser
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("tenant_id = ? AND id = ?", tid, userID).First(&employee).Error; err != nil {
			return err
		}
		return change(tx)
	})
}

func (r *channelAccountAuthorizationRepository) SaveOne(ctx context.Context, row *model.ChannelAccountAuthorization) error {
	if row == nil || row.ChannelAccountID == 0 {
		return gorm.ErrInvalidValue
	}
	return withGrantEmployee(ctx, row.TenantID, row.UserID, func(tx *gorm.DB) error {
		query := tx.Model(&model.ChannelAccountAuthorization{}).Where("tenant_id = ? AND user_id = ? AND channel_account_id = ?", row.TenantID, row.UserID, row.ChannelAccountID)
		if row.ID == 0 {
			var count int64
			if err := query.Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return gorm.ErrDuplicatedKey
			}
			return tx.Create(row).Error
		}
		return db.EnsureAffected(query.Where("id = ?", row.ID).Clauses(clause.Returning{}).Model(row).Select("role", "visible_industry_scope", "updated_at").Updates(row))
	})
}

func (r *channelAccountAuthorizationRepository) Replace(ctx context.Context, tenantID, userID uint, rows []model.ChannelAccountAuthorization) error {
	if len(rows) == 0 {
		return gorm.ErrInvalidValue
	}
	for _, row := range rows {
		if row.TenantID != tenantID || row.UserID != userID || row.ChannelAccountID == 0 || row.ID != 0 {
			return gorm.ErrInvalidValue
		}
	}
	return withGrantEmployee(ctx, tenantID, userID, func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND user_id = ?", tenantID, userID).Delete(&model.ChannelAccountAuthorization{}).Error; err != nil {
			return err
		}
		return tx.Create(&rows).Error
	})
}

func (r *channelAccountAuthorizationRepository) Revoke(ctx context.Context, tenantID, userID, accountID uint) error {
	tid, err := grantTenant(ctx)
	if err != nil || tid != tenantID || userID == 0 || accountID == 0 {
		return gorm.ErrInvalidValue
	}
	return db.EnsureAffected(dbFromCtx(ctx).Where("tenant_id = ? AND user_id = ? AND channel_account_id = ?", tid, userID, accountID).Delete(&model.ChannelAccountAuthorization{}))
}
