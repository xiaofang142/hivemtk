package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const channelGroupEnabledKeyPrefix = "channel_group_enabled:"

func ChannelGroupEnabledKey(groupCode string) string {
	return channelGroupEnabledKeyPrefix + strings.ToLower(strings.TrimSpace(groupCode))
}

type ChannelGroupStateRepository interface {
	Available() bool
	Get(ctx context.Context, tenantID uint, groupCode string) (value string, err error)
	Set(ctx context.Context, tenantID uint, groupCode string, value string) error
	Clear(ctx context.Context, groupCode string) error
}

type channelGroupStateRepo struct {
	db *gorm.DB
}

func NewChannelGroupStateRepository() ChannelGroupStateRepository {
	return &channelGroupStateRepo{db: _db.GetDB()}
}

func NewChannelGroupStateRepositoryWithDB(gormDB *gorm.DB) ChannelGroupStateRepository {
	return &channelGroupStateRepo{db: gormDB}
}

func (r *channelGroupStateRepo) Available() bool { return r != nil && r.db != nil }

func (r *channelGroupStateRepo) Get(ctx context.Context, tenantID uint, groupCode string) (string, error) {
	if !r.Available() || tenantID == 0 {
		return "", ErrChannelStoreUnavailable
	}
	key := ChannelGroupEnabledKey(groupCode)
	if key == channelGroupEnabledKeyPrefix {
		return "", errors.New("渠道分组编码为空")
	}
	if !r.db.WithContext(ctx).Migrator().HasTable(&model.SystemConfigKV{}) {
		return "", nil
	}
	var row model.SystemConfigKV
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND key = ?", tenantID, key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.Value, nil
}

func (r *channelGroupStateRepo) Set(ctx context.Context, tenantID uint, groupCode, value string) error {
	if !r.Available() || tenantID == 0 {
		return ErrChannelStoreUnavailable
	}
	key := ChannelGroupEnabledKey(groupCode)
	if key == channelGroupEnabledKeyPrefix {
		return errors.New("渠道分组编码为空")
	}
	row := model.SystemConfigKV{TenantID: tenantID, Key: key, Value: value}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error
}

func (r *channelGroupStateRepo) Clear(ctx context.Context, groupCode string) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	key := ChannelGroupEnabledKey(groupCode)
	if key == channelGroupEnabledKeyPrefix {
		return errors.New("渠道分组编码为空")
	}
	scoped := r.db.WithContext(tenant.WithSystemScope(ctx))
	if !scoped.Migrator().HasTable(&model.SystemConfigKV{}) {
		return nil
	}
	return scoped.Where("key = ?", key).Delete(&model.SystemConfigKV{}).Error
}
