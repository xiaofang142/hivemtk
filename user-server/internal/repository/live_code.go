package repository

import (
	"context"
	"fmt"
	"hivemtk-user/internal/model"
	"time"

	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LiveCodeRepository interface {
	Create(ctx context.Context, liveCode *model.LiveCode) error
	Update(ctx context.Context, liveCode *model.LiveCode) error
	Delete(ctx context.Context, id string) error
	GetAvailableLiveCodes(ctx context.Context) ([]*model.LiveCode, error)
	GetByID(ctx context.Context, id string) (*model.LiveCode, error)
	GetByShortLink(ctx context.Context, shortLink string) (*model.LiveCode, error)
	GetList(ctx context.Context, page, pageSize int, name, status string) ([]*model.LiveCode, int64, error)
	IncrementClicks(ctx context.Context, id string) error
}

type liveCodeRepository struct {
	db *gorm.DB
}

// liveCodeWriteTenantID 是活码域全部仓储方法的租户入口：只认 ctx 绑定，不采信
// 调用方带来的 TenantID。live_codes / live_code_qrs 不在 tenancyidx 显式登记表里，
// 隔离 callback 不会替它们注入谓词，因此 on 模式无绑定必须 fail-closed，且每条 SQL
// 都要自己带上 tenant_id。off 模式无绑定返回默认租户 1，与存量数据口径一致。
func liveCodeWriteTenantID(ctx context.Context) (uint, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return 0, fmt.Errorf("live_codes: 缺少租户上下文，拒绝跨租户读写")
	}
	return tid, nil
}

// NewLiveCodeRepositoryDefault 默认构造（全局句柄）。
func NewLiveCodeRepositoryDefault() LiveCodeRepository {
	return NewLiveCodeRepository(GetDB())
}

func NewLiveCodeRepository(db *gorm.DB) LiveCodeRepository {
	return &liveCodeRepository{db: db}
}

func (r *liveCodeRepository) Create(ctx context.Context, liveCode *model.LiveCode) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	liveCode.TenantID = tid
	return r.db.WithContext(ctx).Create(liveCode).Error
}

func (r *liveCodeRepository) Update(ctx context.Context, liveCode *model.LiveCode) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	// 请求体自带别人的 tenant_id 时不能被整行回写搬走，先钉成 ctx 的租户。
	liveCode.TenantID = tid
	// Where 与 Select("*") 一起交给 SaveWholeRow：显式谓词把写限制在本租户行上，
	// 命中 0 行（不存在/别租户）翻成 ErrRecordNotFound，且不回退成 INSERT。
	return _db.SaveWholeRow(r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.ID), liveCode)
}

func (r *liveCodeRepository) Delete(ctx context.Context, id string) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	// ShortLink 带唯一索引，软删行会占用短链导致同名重建撞键，保持物理删除；
	// 命中 0 行即活码不存在（已删/别租户），不能回"删除成功"。
	return _db.EnsureAffected(r.db.WithContext(ctx).Unscoped().Where("tenant_id = ? AND id = ?", tid, id).Delete(&model.LiveCode{}))
}

func (r *liveCodeRepository) GetAvailableLiveCodes(ctx context.Context) ([]*model.LiveCode, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var liveCodes []*model.LiveCode
	now := time.Now()

	err = r.db.WithContext(ctx).Where("tenant_id = ? AND status = ? AND created_at > ?", tid, 1, now.AddDate(0, 0, -7)).
		Find(&liveCodes).Error
	return liveCodes, err
}

func (r *liveCodeRepository) IncrementClicks(ctx context.Context, id string) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(&model.LiveCode{}).
		Where("tenant_id = ? AND id = ?", tid, id).
		UpdateColumns(map[string]interface{}{
			"total_clicks": gorm.Expr("total_clicks + 1"),
			"daily_clicks": gorm.Expr("daily_clicks + 1"),
		}).Error
}

func (r *liveCodeRepository) GetByID(ctx context.Context, id string) (*model.LiveCode, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var liveCode model.LiveCode
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, id).First(&liveCode).Error
	if err != nil {
		return nil, err
	}

	if liveCode.ShortDomainID > 0 {
		var shortDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.ShortDomainID).First(&shortDomain).Error; err == nil {
			liveCode.ShortDomain = &shortDomain
		}
	}

	if liveCode.EntryDomainID > 0 {
		var entryDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.EntryDomainID).First(&entryDomain).Error; err == nil {
			liveCode.EntryDomain = &entryDomain
		}
	}

	if liveCode.LandingDomainID > 0 {
		var landingDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.LandingDomainID).First(&landingDomain).Error; err == nil {
			liveCode.LandingDomain = &landingDomain
		}
	}

	return &liveCode, nil
}

func (r *liveCodeRepository) GetByShortLink(ctx context.Context, shortLink string) (*model.LiveCode, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var liveCode model.LiveCode
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND short_link = ?", tid, shortLink).First(&liveCode).Error
	if err != nil {
		return nil, err
	}

	if liveCode.ShortDomainID > 0 {
		var shortDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.ShortDomainID).First(&shortDomain).Error; err == nil {
			liveCode.ShortDomain = &shortDomain
		}
	}

	if liveCode.EntryDomainID > 0 {
		var entryDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.EntryDomainID).First(&entryDomain).Error; err == nil {
			liveCode.EntryDomain = &entryDomain
		}
	}

	if liveCode.LandingDomainID > 0 {
		var landingDomain model.DomainPool
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.LandingDomainID).First(&landingDomain).Error; err == nil {
			liveCode.LandingDomain = &landingDomain
		}
	}

	return &liveCode, nil
}

func (r *liveCodeRepository) GetList(ctx context.Context, page, pageSize int, name, status string) ([]*model.LiveCode, int64, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, 0, err
	}
	// page/pageSize 在此夹取：page<=0 时 (page-1)*pageSize 是负 offset（PG 报错），
	// pageSize 无上界时一条 page_size=100000 就把整表读进内存。
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var liveCodes []*model.LiveCode
	var total int64

	query := r.db.WithContext(ctx).Model(&model.LiveCode{}).Where("tenant_id = ?", tid)

	if name != "" {
		query = query.Where("name LIKE ?", "%"+name+"%")
	}

	if status != "" {
		if status == "1" {
			query = query.Where("status = ?", 1)
		} else if status == "0" {
			query = query.Where("status = ?", 0)
		}
	}

	err = query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	err = query.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&liveCodes).Error
	if err != nil {
		return nil, 0, err
	}

	for _, liveCode := range liveCodes {
		if liveCode.ShortDomainID > 0 {
			var shortDomain model.DomainPool
			if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.ShortDomainID).First(&shortDomain).Error; err == nil {
				liveCode.ShortDomain = &shortDomain
			}
		}

		if liveCode.EntryDomainID > 0 {
			var entryDomain model.DomainPool
			if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.EntryDomainID).First(&entryDomain).Error; err == nil {
				liveCode.EntryDomain = &entryDomain
			}
		}

		if liveCode.LandingDomainID > 0 {
			var landingDomain model.DomainPool
			if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, liveCode.LandingDomainID).First(&landingDomain).Error; err == nil {
				liveCode.LandingDomain = &landingDomain
			}
		}
	}

	return liveCodes, total, nil
}
