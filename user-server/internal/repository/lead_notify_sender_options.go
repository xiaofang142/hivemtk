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
	ListWeCom(ctx context.Context) ([]model.AdapterAccount, error)
	ListFeishu(ctx context.Context) ([]model.AdapterAccount, error)
	ListTelegram(ctx context.Context) ([]model.AdapterAccount, error)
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

func (r *leadNotifySenderOptionsRepository) ListWeCom(ctx context.Context) ([]model.AdapterAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.AdapterAccount{}) {
		return nil, nil
	}
	var accounts []model.AdapterAccount
	err = database.Model(&model.AdapterAccount{}).
		Select("id, tenant_id, group_code, account_name, status, config").
		Where("group_code = ? AND status = ? AND TRIM(COALESCE(config ->> 'corp_id', '')) <> '' AND COALESCE((config ->> 'agent_id')::int, 0) > 0 AND (TRIM(COALESCE(config ->> 'agent_secret', '')) <> '' OR TRIM(COALESCE(config ->> 'corp_secret', '')) <> '')", "wecom", 1).
		Order("id ASC").
		Find(&accounts).Error
	for i := range accounts {
		accounts[i].CorpSecret = ""
		accounts[i].AgentSecret = ""
		accounts[i].AccessToken = ""
		accounts[i].CallbackToken = ""
		accounts[i].EncodingAESKey = ""
		accounts[i].Config = nil
	}
	return accounts, err
}

func (r *leadNotifySenderOptionsRepository) ListFeishu(ctx context.Context) ([]model.AdapterAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.AdapterAccount{}) {
		return nil, nil
	}
	var accounts []model.AdapterAccount
	err = database.Model(&model.AdapterAccount{}).
		Select("id, tenant_id, group_code, account_name, status, config").
		Where("group_code = ? AND status = ? AND TRIM(COALESCE(config ->> 'app_id', '')) <> '' AND TRIM(COALESCE(config ->> 'app_secret', '')) <> ''", "feishu", 1).
		Order("id ASC").
		Find(&accounts).Error
	for i := range accounts {
		accounts[i].AppID = ""
		accounts[i].AppSecret = ""
		accounts[i].AccessToken = ""
		accounts[i].Config = nil
	}
	return accounts, err
}

func (r *leadNotifySenderOptionsRepository) ListTelegram(ctx context.Context) ([]model.AdapterAccount, error) {
	database, err := r.tenantQuery(ctx)
	if err != nil {
		return nil, err
	}
	if !database.Migrator().HasTable(&model.AdapterAccount{}) {
		return nil, nil
	}
	var accounts []model.AdapterAccount
	err = database.Model(&model.AdapterAccount{}).
		Select("id, tenant_id, group_code, account_name, status, config").
		Where("group_code = ? AND status = ? AND TRIM(COALESCE(config ->> 'bot_token', '')) <> ''", "telegram", 1).
		Order("id ASC").
		Find(&accounts).Error
	for i := range accounts {
		accounts[i].BotToken = ""
		accounts[i].WebhookSecret = ""
		accounts[i].WebhookURL = ""
		accounts[i].Config = nil
	}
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
