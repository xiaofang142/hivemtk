package repository

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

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

// Upsert 新建/整行回写一条业务账号授权。
//
// 两条硬约束（S014-01 P0）：
//  1. 租户一律取 ctx，**不**采信调用方带来的 TenantID；
//  2. 不用裸 Save：UPDATE 命中 0 行时 GORM 会回退成
//     `INSERT ... ON CONFLICT (id) DO UPDATE`，把别家租户同 id 的行整行搬进本租户。
//     saveWholeRow 的 Select("*") 关掉该回退，0 行（不存在/跨租户/已删）⇒
//     gorm.ErrRecordNotFound。调用方带 id 的写因此只能是本租户内的 UPDATE，
//     新建必须由服务端分配主键。
func (r *businessAccountAuthRepository) Upsert(ctx context.Context, a *model.BusinessAccountAuthorization) error {
	if a == nil {
		return gorm.ErrInvalidValue
	}
	a.TenantID = tenant.WriteTenantID(ctx)
	if a.ID == 0 {
		// 新建必须由服务端分配主键：Create 而不是 Save。Save 在 ID=0 时会先
		// UPDATE（带租户谓词命中 0 行），Select("*") 又关掉了 INSERT 回退，
		// 结果新建永远 ErrRecordNotFound。
		return r.db(ctx).Create(a).Error
	}
	return saveWholeRow(r.db(ctx).Where("tenant_id = ?", a.TenantID), a)
}

func (r *businessAccountAuthRepository) ListByUser(ctx context.Context, userID uint) ([]model.BusinessAccountAuthorization, error) {
	tid := tenant.WriteTenantID(ctx)
	var items []model.BusinessAccountAuthorization
	err := r.db(ctx).Where("tenant_id=? AND user_id=?", tid, userID).Find(&items).Error
	return items, err
}

func (r *businessAccountAuthRepository) ListByTenant(ctx context.Context) ([]model.BusinessAccountAuthorization, error) {
	tid := tenant.WriteTenantID(ctx)
	var items []model.BusinessAccountAuthorization
	err := r.db(ctx).Where("tenant_id=?", tid).Find(&items).Error
	return items, err
}

func (r *businessAccountAuthRepository) Delete(ctx context.Context, id int64) error {
	tid := tenant.WriteTenantID(ctx)
	return r.db(ctx).Where("tenant_id=? AND id=?", tid, id).Delete(&model.BusinessAccountAuthorization{}).Error
}

func (r *businessAccountAuthRepository) IsAuthorized(ctx context.Context, userID uint, channel, accountID string) (bool, error) {
	tid := tenant.WriteTenantID(ctx)
	var count int64
	err := r.db(ctx).Model(&model.BusinessAccountAuthorization{}).
		Where("tenant_id=? AND user_id=? AND channel=? AND account_id=?", tid, userID, channel, accountID).
		Count(&count).Error
	return count > 0, err
}
