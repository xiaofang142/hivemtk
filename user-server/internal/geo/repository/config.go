package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/geo/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GeoConfigRepository GEO 配置仓储接口
//
// geo_config 带 tenant_id 列、在租户登记表内：**每个租户一行**。TENANT_MODE=on
// 下查询必须由 ctx 携带租户（或系统豁免），否则隔离 callback fail-closed。
// 因此方法一律收 ctx 首参并 db.WithContext(ctx)，不隐式 context.Background()。
type GeoConfigRepository interface {
	Get(ctx context.Context) (*model.GeoConfig, error)
	Update(ctx context.Context, config *model.GeoConfig) error
	// GetBrandProfile 探针品牌提示词两列投影（AV-04c 批次3 自
	// geo/service/search_probe.go NewEngineProbesFromDB 下沉），见 GeoBrandProfile。
	GetBrandProfile(ctx context.Context) (*GeoBrandProfile, error)
}

// GeoBrandProfile 探针装配读的 geo_config 两列投影（brand_name/brand_description）。
// Value 的列名经 Select 显式映射（与下沉前匿名 struct 同形）。
type GeoBrandProfile struct {
	BrandName        string
	BrandDescription string
}

type geoConfigRepo struct {
	db *gorm.DB
}

func NewGeoConfigRepository() GeoConfigRepository {
	return &geoConfigRepo{db: _db.GetDB()}
}

// NewGeoConfigRepositoryWithDB 创建指定数据库连接的实例（用于测试）
func NewGeoConfigRepositoryWithDB(db *gorm.DB) GeoConfigRepository {
	return &geoConfigRepo{db: db}
}

func (r *geoConfigRepo) Get(ctx context.Context) (*model.GeoConfig, error) {
	var config model.GeoConfig
	err := r.db.WithContext(ctx).First(&config).Error
	return &config, err
}

// GetBrandProfile 探针品牌提示词投影读（AV-04c 批次3 下沉，语义逐项保持）：
// Table 直查两列 + First。与 Get(ctx)（Model 形态）的差别在语义冻结说明里钉住：
// Table 直查不挂软删除过滤（geo_config 无删除路径，行为差异实际不存在，但
// 下沉纪律是谓词逐字保真）；错误（含 ErrRecordNotFound）原样上抛，调用方
// fail-open（品牌提示词置空），与改前一致。租户过滤由隔离 callback 按 ctx 生效
// （system scope = 平台级首行，请求 ctx = 本租户行，与改前同）。
func (r *geoConfigRepo) GetBrandProfile(ctx context.Context) (*GeoBrandProfile, error) {
	// nil 连接守卫：探针装配在未初始化全局 DB 的进程（部分单测路径）里会带着
	// nil 句柄走到这里；报错交给调用方 fail-open（空提示词），与改前
	// `g != nil` 短路的观察行为一致，不许 panic。
	if r == nil || r.db == nil {
		return nil, errors.New("geo config repository not initialized")
	}
	var cfg GeoBrandProfile
	err := r.db.WithContext(ctx).Table("geo_config").Select("brand_name", "brand_description").First(&cfg).Error
	return &cfg, err
}

// Update 按租户写入配置（一租户一行）。
//
// 旧实现 SELECT-then-INSERT：两个并发首存请求都会读到 ErrRecordNotFound 并各插一行，
// 之后 Get 的 First 在随机 UUID 主键上只能任意选一行 —— 保存看似成功、读到的却是另一行，
// 且品牌提示词可能读到空配置（F-S043-02）。
//
// 现在以 uniq_geo_config_tenant(tenant_id) 为冲突键做原子 upsert：首存与更新同一条 SQL，
// 并发下由 PG 唯一索引串行化，COUNT 恒为 1。tenant_id 不在 DO UPDATE 列表里——
// 隔离 callback 明确拒绝改写 tenant_id（跨租户搬行）。
func (r *geoConfigRepo) Update(ctx context.Context, config *model.GeoConfig) error {
	db := r.db.WithContext(ctx)
	updates := clause.AssignmentColumns([]string{
		"brand_name", "brand_description", "advantages", "competitors", "domain",
		"language", "default_model", "verify_models", "negative_keywords", "cron_specs",
		"product_category", "target_audience", "key_features", "generation_note", "version_label",
		"deleted_at",
	})
	// updated_at 不在 AssignmentColumns 的语义里（那会把配置结构体的零值时间写回）；
	// 与旧实现 Model.Updates 的 autoUpdateTime 一致，显式写当前时间。
	updates = append(updates, clause.Assignment{Column: clause.Column{Name: "updated_at"}, Value: time.Now()})
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: updates,
	}).Create(config).Error
}

// GeoPlatformAccountRepository GEO 平台账号仓储接口
type GeoPlatformAccountRepository interface {
	Create(ctx context.Context, account *model.GeoPlatformAccount) error
	GetByPlatformAndName(ctx context.Context, platform, accountName string) (*model.GeoPlatformAccount, error)
	GetLatestByPlatform(ctx context.Context, platform string) (*model.GeoPlatformAccount, error)
	GetList(ctx context.Context, platform string, page, limit int) ([]*model.GeoPlatformAccount, int64, error)
	Delete(ctx context.Context, id string) error
	Update(ctx context.Context, account *model.GeoPlatformAccount) error
}

type geoPlatformAccountRepo struct {
	db *gorm.DB
}

// NewGeoPlatformAccountRepositoryWithDB 创建指定数据库连接的实例（用于测试）
func NewGeoPlatformAccountRepositoryWithDB(db *gorm.DB) GeoPlatformAccountRepository {
	return &geoPlatformAccountRepo{db: db}
}

func (r *geoPlatformAccountRepo) Create(ctx context.Context, account *model.GeoPlatformAccount) error {
	return r.db.WithContext(ctx).Create(account).Error
}

func (r *geoPlatformAccountRepo) GetByPlatformAndName(ctx context.Context, platform, accountName string) (*model.GeoPlatformAccount, error) {
	var account model.GeoPlatformAccount
	err := r.db.WithContext(ctx).Where("platform = ? AND account_name = ?", platform, accountName).First(&account).Error
	return &account, err
}

func (r *geoPlatformAccountRepo) GetLatestByPlatform(ctx context.Context, platform string) (*model.GeoPlatformAccount, error) {
	var account model.GeoPlatformAccount
	err := r.db.WithContext(ctx).Where("platform = ?", platform).
		Order("updated_at DESC, created_at DESC, id DESC").
		First(&account).Error
	return &account, err
}

func (r *geoPlatformAccountRepo) GetList(ctx context.Context, platform string, page, limit int) ([]*model.GeoPlatformAccount, int64, error) {
	var accounts []*model.GeoPlatformAccount
	var total int64
	offset := (page - 1) * limit

	query := r.db.WithContext(ctx).Model(&model.GeoPlatformAccount{})

	if platform != "" {
		query = query.Where("platform = ?", platform)
	}

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Offset(offset).Limit(limit).Order("created_at DESC").Find(&accounts).Error
	return accounts, total, err
}

func (r *geoPlatformAccountRepo) Delete(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&model.GeoPlatformAccount{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *geoPlatformAccountRepo) Update(ctx context.Context, account *model.GeoPlatformAccount) error {
	// 不用 Save：已删除账号会被重新 INSERT，且命中 0 行时无法区分跨租户/不存在。
	res := r.db.WithContext(ctx).Model(&model.GeoPlatformAccount{}).
		Where("id = ?", account.ID).
		Select("platform", "account_id", "account_name", "status", "config").
		Updates(account)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// GeoPublishRecordRepository GEO 发布记录仓储接口
type GeoPublishRecordRepository interface {
	Create(ctx context.Context, record *model.GeoPublishRecord) error
	UpdateResult(ctx context.Context, record *model.GeoPublishRecord) error
	GetList(ctx context.Context, articleID, platform string, page, limit int) ([]*model.GeoPublishRecord, int64, error)
}

type geoPublishRecordRepo struct {
	db *gorm.DB
}

// NewGeoPublishRecordRepositoryWithDB 创建指定数据库连接的实例（用于测试）
func NewGeoPublishRecordRepositoryWithDB(db *gorm.DB) GeoPublishRecordRepository {
	return &geoPublishRecordRepo{db: db}
}

func (r *geoPublishRecordRepo) Create(ctx context.Context, record *model.GeoPublishRecord) error {
	return r.db.WithContext(ctx).Create(record).Error
}

func (r *geoPublishRecordRepo) UpdateResult(ctx context.Context, record *model.GeoPublishRecord) error {
	res := r.db.WithContext(ctx).Model(&model.GeoPublishRecord{}).
		Where("id = ?", record.ID).
		Select("status", "published_url", "error", "published_at").
		Updates(record)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *geoPublishRecordRepo) GetList(ctx context.Context, articleID, platform string, page, limit int) ([]*model.GeoPublishRecord, int64, error) {
	var records []*model.GeoPublishRecord
	var total int64
	offset := (page - 1) * limit

	query := r.db.WithContext(ctx).Model(&model.GeoPublishRecord{})

	if articleID != "" {
		query = query.Where("article_id = ?", articleID)
	}
	if platform != "" {
		query = query.Where("platform = ?", platform)
	}

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Offset(offset).Limit(limit).Order("created_at DESC").Find(&records).Error
	return records, total, err
}
