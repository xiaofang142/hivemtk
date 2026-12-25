package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var ErrChannelGroupStoreUnavailable = errors.New("channel groups: 未装配数据库句柄")
var ErrChannelStoreUnavailable = errors.New("channels: 未装配数据库句柄")

type ChannelGroupRepository interface {
	Available() bool
	GetByCode(ctx context.Context, code string) (*model.ChannelGroup, error)
	GetByID(ctx context.Context, id uint) (*model.ChannelGroup, error)
	List(ctx context.Context, opts ChannelGroupListOptions) ([]model.ChannelGroup, error)
	Create(ctx context.Context, group *model.ChannelGroup) error
	Update(ctx context.Context, code string, updates map[string]any) (*model.ChannelGroup, error)
	Delete(ctx context.Context, code string) error
	CountChannelAccounts(ctx context.Context, code string) (int64, error)
}

type ChannelGroupListOptions struct {
	Enabled *bool
	Keyword string
	Limit   int
	Offset  int
}

type channelGroupRepo struct {
	db *gorm.DB
}

func NewChannelGroupRepository() ChannelGroupRepository {
	return &channelGroupRepo{db: _db.GetDB()}
}

func NewChannelGroupRepositoryWithDB(gormDB *gorm.DB) ChannelGroupRepository {
	return &channelGroupRepo{db: gormDB}
}

func (r *channelGroupRepo) Available() bool { return r != nil && r.db != nil }

func (r *channelGroupRepo) GetByCode(ctx context.Context, code string) (*model.ChannelGroup, error) {
	if !r.Available() {
		return nil, ErrChannelGroupStoreUnavailable
	}
	if code == "" {
		return nil, nil
	}
	if !r.db.Migrator().HasTable(&model.ChannelGroup{}) {
		return nil, nil
	}
	var group model.ChannelGroup
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).Where("code = ?", code).Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &group, nil
}

func (r *channelGroupRepo) GetByID(ctx context.Context, id uint) (*model.ChannelGroup, error) {
	if !r.Available() {
		return nil, ErrChannelGroupStoreUnavailable
	}
	var group model.ChannelGroup
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).Where("id = ?", id).Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &group, nil
}

func (r *channelGroupRepo) List(ctx context.Context, opts ChannelGroupListOptions) ([]model.ChannelGroup, error) {
	if !r.Available() {
		return nil, ErrChannelGroupStoreUnavailable
	}
	if !r.db.Migrator().HasTable(&model.ChannelGroup{}) {
		return []model.ChannelGroup{}, nil
	}
	q := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.ChannelGroup{})
	if opts.Enabled != nil {
		q = q.Where("enabled = ?", *opts.Enabled)
	}
	if opts.Keyword != "" {
		q = q.Where("name ILIKE ? OR code ILIKE ?", "%"+opts.Keyword+"%", "%"+opts.Keyword+"%")
	}
	if opts.Limit > 0 {
		q = q.Limit(opts.Limit)
	}
	if opts.Offset > 0 {
		q = q.Offset(opts.Offset)
	}
	var rows []model.ChannelGroup
	if err := q.Order("sort_order ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *channelGroupRepo) Create(ctx context.Context, group *model.ChannelGroup) error {
	if !r.Available() {
		return ErrChannelGroupStoreUnavailable
	}
	if group == nil {
		return ErrChannelGroupStoreUnavailable
	}
	group.TenantID = 0
	if err := r.db.WithContext(tenant.WithSystemScope(ctx)).Create(group).Error; err != nil {
		return err
	}
	channelgroup.BumpGroupRegistryVersion()
	return nil
}

func (r *channelGroupRepo) Update(ctx context.Context, code string, updates map[string]any) (*model.ChannelGroup, error) {
	if !r.Available() {
		return nil, ErrChannelGroupStoreUnavailable
	}
	if code == "" {
		return nil, nil
	}
	if err := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.ChannelGroup{}).
		Where("code = ?", code).Updates(updates).Error; err != nil {
		return nil, err
	}
	channelgroup.BumpGroupRegistryVersion()
	return r.GetByCode(ctx, code)
}

func (r *channelGroupRepo) Delete(ctx context.Context, code string) error {
	if !r.Available() {
		return ErrChannelGroupStoreUnavailable
	}
	if code == "" {
		return nil
	}
	if err := r.db.WithContext(tenant.WithSystemScope(ctx)).Where("code = ?", code).Delete(&model.ChannelGroup{}).Error; err != nil {
		return err
	}
	channelgroup.BumpGroupRegistryVersion()
	return nil
}

func (r *channelGroupRepo) CountChannelAccounts(ctx context.Context, code string) (int64, error) {
	if !r.Available() {
		return 0, ErrChannelGroupStoreUnavailable
	}
	if code == "" {
		return 0, nil
	}
	scoped := r.db.WithContext(tenant.WithSystemScope(ctx))
	if !scoped.Migrator().HasTable(&model.ChannelAccount{}) {
		return 0, nil
	}
	var count int64
	if err := scoped.Model(&model.ChannelAccount{}).Where("group_code = ?", code).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
