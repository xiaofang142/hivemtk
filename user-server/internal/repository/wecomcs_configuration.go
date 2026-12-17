package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

var ErrWeComCSAccountExists = errors.New("该企业的微信客服账号已配置")
var ErrWeComCSAccountMissing = errors.New("微信客服账号不存在")

func (r *WeComCSAccountRepository) CreateLinked(ctx context.Context, account *model.WeComCSAccount) (*model.ChannelAccount, error) {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	account.TenantID = tenantID
	var linked *model.ChannelAccount
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		catalog := tx.WithContext(tenant.WithSystemScope(ctx))
		now := time.Now()
		if err := catalog.Model(&model.Channel{}).Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
			"tenant_id": ChannelGlobalTenantID, "code": model.ChannelWeComCS, "type": "dm", "enabled": true, "name": "企业微信客服", "created_at": now, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		var channel model.Channel
		if err := catalog.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ? AND tenant_id IN ?", model.ChannelWeComCS, []uint{ChannelGlobalTenantID, tenantID}).Take(&channel).Error; err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&model.WeComCSAccount{}).Where("tenant_id = ? AND corp_id = ? AND open_kfid = ?", tenantID, account.CorpID, account.OpenKfID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrWeComCSAccountExists
		}
		if err := tx.Create(account).Error; err != nil {
			return err
		}
		linked, err = NewPlatformChannelAccountRepositoryWithDB(tx).Resolve(ctx, model.ChannelWeComCS, strconv.FormatUint(uint64(account.ID), 10))
		return err
	})
	return linked, err
}

func (r *WeComCSAccountRepository) ListConfigured(ctx context.Context) ([]model.WeComCSAccount, error) {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	var accounts []model.WeComCSAccount
	err = r.db.WithContext(ctx).Omit("Secret", "AESKey", "Token", "SyncCursor").Where("tenant_id = ?", tenantID).Order("id ASC").Find(&accounts).Error
	return accounts, err
}

func (r *WeComCSAccountRepository) GetConfigured(ctx context.Context, id uint) (*model.WeComCSAccount, error) {
	account, err := r.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWeComCSAccountMissing
	}
	if err != nil {
		return nil, err
	}
	return account, nil
}

func (r *WeComCSAccountRepository) UpdateConfiguration(ctx context.Context, id uint, changes map[string]any) (*model.WeComCSAccount, error) {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	var account model.WeComCSAccount
	result := r.db.WithContext(ctx).Model(&account).Clauses(clause.Returning{}).Where("id = ? AND tenant_id = ?", id, tenantID).Updates(changes)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrWeComCSAccountMissing
	}
	return &account, nil
}

func (r *WeComCSAccountRepository) DeleteConfigured(ctx context.Context, id uint) error {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&model.WeComCSAccount{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrWeComCSAccountMissing
	}
	return nil
}
