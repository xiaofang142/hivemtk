package repository

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type BusinessAccountAuthRepository interface {
	Upsert(ctx context.Context, a *model.BusinessAccountAuthorization) error
	ListByUser(ctx context.Context, userID uint) ([]model.BusinessAccountAuthorization, error)
	ListByTenant(ctx context.Context) ([]model.BusinessAccountAuthorization, error)
	Delete(ctx context.Context, id int64) error
	IsAuthorized(ctx context.Context, userID uint, channel, accountID string) (bool, error)
}

type businessAccountAuthRepository struct{}

func NewBusinessAccountAuthRepository() BusinessAccountAuthRepository {
	return &businessAccountAuthRepository{}
}
func (r *businessAccountAuthRepository) db(ctx context.Context) *gorm.DB { return dbFromCtx(ctx) }

func (r *businessAccountAuthRepository) Upsert(ctx context.Context, a *model.BusinessAccountAuthorization) error {
	if a == nil {
		return gorm.ErrInvalidValue
	}
	tid, err := grantTenant(ctx)
	if err != nil {
		return err
	}
	a.TenantID = tid
	if a.ID == 0 {
		return r.db(ctx).Create(a).Error
	}
	return db.EnsureAffected(r.db(ctx).Model(a).
		Scopes(legacyColumnGroupScope("channel", a.Channel)).Where("tenant_id = ? AND user_id = ? AND account_id = ? AND deleted_at IS NULL", tid, a.UserID, a.AccountID).
		Select("scope", "granted_by", "updated_at").Updates(a))
}

func (r *businessAccountAuthRepository) ListByUser(ctx context.Context, userID uint) ([]model.BusinessAccountAuthorization, error) {
	tid, err := grantTenant(ctx)
	if err != nil {
		return nil, err
	}
	var items []model.BusinessAccountAuthorization
	err = r.db(ctx).Where("tenant_id=? AND user_id=? AND deleted_at IS NULL", tid, userID).Find(&items).Error
	return items, err
}

func (r *businessAccountAuthRepository) ListByTenant(ctx context.Context) ([]model.BusinessAccountAuthorization, error) {
	tid, err := grantTenant(ctx)
	if err != nil {
		return nil, err
	}
	var items []model.BusinessAccountAuthorization
	err = r.db(ctx).Where("tenant_id=? AND deleted_at IS NULL", tid).Find(&items).Error
	return items, err
}

func (r *businessAccountAuthRepository) Delete(ctx context.Context, id int64) error {
	tid, err := grantTenant(ctx)
	if err != nil {
		return err
	}
	return db.EnsureAffected(r.db(ctx).Where("tenant_id=? AND id=? AND deleted_at IS NULL", tid, id).Delete(&model.BusinessAccountAuthorization{}))
}

func (r *businessAccountAuthRepository) IsAuthorized(ctx context.Context, userID uint, channel, accountID string) (bool, error) {
	tid, err := grantTenant(ctx)
	if err != nil {
		return false, err
	}
	var count int64
	err = r.db(ctx).Model(&model.BusinessAccountAuthorization{}).
		Scopes(legacyColumnGroupScope("channel", channel)).Where("tenant_id=? AND user_id=? AND account_id=? AND deleted_at IS NULL", tid, userID, accountID).
		Count(&count).Error
	return count > 0, err
}
