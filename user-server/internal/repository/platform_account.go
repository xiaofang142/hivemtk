package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

// PlatformAccountRepository 平台账号仓库接口
type PlatformAccountRepository interface {
	Create(ctx context.Context, account *model.PlatformAccount) error
	GetByID(ctx context.Context, id uint) (*model.PlatformAccount, error)
	GetAll(ctx context.Context) ([]*model.PlatformAccount, error)
	GetByPlatform(ctx context.Context, platform model.Platform) ([]*model.PlatformAccount, error)
	Update(ctx context.Context, account *model.PlatformAccount) error
	Delete(ctx context.Context, id uint) error
	UpdateStatus(ctx context.Context, id uint, status int) error
	UpdateLastSync(ctx context.Context, id uint) error
}

type platformAccountRepo struct {
	db *gorm.DB
}

// NewPlatformAccountRepository 创建平台账号仓库
func NewPlatformAccountRepository() PlatformAccountRepository {
	return &platformAccountRepo{db: _db.GetDB()}
}

func (r *platformAccountRepo) Create(ctx context.Context, account *model.PlatformAccount) error {
	return r.db.WithContext(ctx).Create(account).Error
}

func (r *platformAccountRepo) GetByID(ctx context.Context, id uint) (*model.PlatformAccount, error) {
	var account model.PlatformAccount
	err := r.db.WithContext(ctx).First(&account, id).Error
	return &account, err
}

func (r *platformAccountRepo) GetAll(ctx context.Context) ([]*model.PlatformAccount, error) {
	var accounts []*model.PlatformAccount
	err := r.db.WithContext(ctx).Order("created_at DESC").Find(&accounts).Error
	return accounts, err
}

func (r *platformAccountRepo) GetByPlatform(ctx context.Context, platform model.Platform) ([]*model.PlatformAccount, error) {
	var accounts []*model.PlatformAccount
	err := r.db.WithContext(ctx).Scopes(messageHubGroupScope(string(platform))).Find(&accounts).Error
	return accounts, err
}

func (r *platformAccountRepo) Update(ctx context.Context, account *model.PlatformAccount) error {
	return r.db.WithContext(ctx).Save(account).Error
}

func (r *platformAccountRepo) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.PlatformAccount{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *platformAccountRepo) UpdateStatus(ctx context.Context, id uint, status int) error {
	return r.db.WithContext(ctx).Model(&model.PlatformAccount{}).Where("id = ?", id).Update("status", status).Error
}

func (r *platformAccountRepo) UpdateLastSync(ctx context.Context, id uint) error {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.PlatformAccount{}).Where("id = ?", id).Update("last_sync_at", now).Error
}
