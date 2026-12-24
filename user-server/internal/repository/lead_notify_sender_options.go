package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
)

var ErrLeadNotifySenderOptionsRepositoryUnavailable = errors.New("lead notify sender options repository unavailable")

type LeadNotifySenderOptionsRepository interface {
	ListWeCom(ctx context.Context) ([]model.WeComAccount, error)
	ListFeishu(ctx context.Context) ([]model.FeishuAccount, error)
	ListTelegram(ctx context.Context) ([]model.TelegramAccount, error)
	ListMappings(ctx context.Context, platform string) ([]model.PlatformChannelAccount, error)
}

type leadNotifySenderOptionsRepository struct {
	db *gorm.DB
}

func NewLeadNotifySenderOptionsRepository(database *gorm.DB) LeadNotifySenderOptionsRepository {
	if database == nil {
		database = _db.GetDB()
	}
	return &leadNotifySenderOptionsRepository{db: database}
}

func (r *leadNotifySenderOptionsRepository) ListWeCom(ctx context.Context) ([]model.WeComAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.WeComAccount{}) {
		return nil, nil
	}
	var accounts []model.WeComAccount
	err = database.Model(&model.WeComAccount{}).
		Select("id, corp_id, agent_id").
		Where("status = ? AND TRIM(corp_id) <> '' AND agent_id > 0 AND (TRIM(COALESCE(agent_secret, '')) <> '' OR TRIM(COALESCE(corp_secret, '')) <> '')", 1).
		Order("id ASC").
		Find(&accounts).Error
	return accounts, err
}

func (r *leadNotifySenderOptionsRepository) ListFeishu(ctx context.Context) ([]model.FeishuAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.FeishuAccount{}) {
		return nil, nil
	}
	var accounts []model.FeishuAccount
	err = database.Model(&model.FeishuAccount{}).
		Select("id, account_name").
		Where("status = ? AND TRIM(app_id) <> '' AND TRIM(app_secret) <> ''", 1).
		Order("id ASC").
		Find(&accounts).Error
	return accounts, err
}

func (r *leadNotifySenderOptionsRepository) ListTelegram(ctx context.Context) ([]model.TelegramAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.TelegramAccount{}) {
		return nil, nil
	}
	var accounts []model.TelegramAccount
	err = database.Model(&model.TelegramAccount{}).
		Select("id, account_name").
		Where("status = ? AND TRIM(bot_token) <> ''", 1).
		Order("id ASC").
		Find(&accounts).Error
	return accounts, err
}

func (r *leadNotifySenderOptionsRepository) ListMappings(ctx context.Context, platform string) ([]model.PlatformChannelAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.PlatformChannelAccount{}) {
		return nil, nil
	}
	var mappings []model.PlatformChannelAccount
	err = database.Where("group_code = ?", platformAccountGroupCode(platform)).Find(&mappings).Error
	return mappings, err
}

func (r *leadNotifySenderOptionsRepository) tenantQuery(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil || ctx == nil {
		return nil, ErrLeadNotifySenderOptionsRepositoryUnavailable
	}
	return leadNotifyScoped(ctx, r.db.WithContext(ctx))
}
