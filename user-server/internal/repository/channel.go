package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// ErrChannelStoreUnavailable 渠道域仓储未装配 DB 句柄时的哨兵错（口径同
// ErrConfigParamStoreUnavailable / ErrKVStoreUnavailable）。
var ErrChannelStoreUnavailable = errors.New("channels: 未装配数据库句柄")

// ChannelRepository 渠道主数据仓储。
//
// 所有导出方法首参均为 context.Context；租户由调用方显式传入（缺租户由上层
// fail-closed），唯一例外 GetByCode 是跨租户预设码查找，显式走系统作用域。
type ChannelRepository interface {
	Available() bool
	Create(ctx context.Context, ch *model.Channel) error
	GetByID(ctx context.Context, tenantID, id uint) (*model.Channel, error)
	// GetByCode 跨租户预设码查找，显式走系统作用域；会按版本类型过滤国内渠道
	// （开源版把 wecom/qq/feishu 等视为不存在），返回 nil。
	GetByCode(ctx context.Context, code string) (*model.Channel, error)
	// FindByCodeAnyEdition 按 code 直查，**不过版本门**。
	//
	// 只给「补建前确认行是否已存在」用：channels.code 是全局唯一
	// （global_uniq_channel_code），被版本门隐藏的渠道行仍占着那个 code，
	// 不做这一步就会在补建时撞唯一键。业务读取一律走 GetByCode。
	FindByCodeAnyEdition(ctx context.Context, code string) (*model.Channel, error)
	// GetByTenantAndCode 按租户+渠道 code 精确查找（渠道分发选号用；与跨租户的 GetByCode 区分）。
	GetByTenantAndCode(ctx context.Context, tenantID uint, code string) (*model.Channel, error)
	List(ctx context.Context, opts ChannelListOptions) ([]model.Channel, error)
	Update(ctx context.Context, tenantID, id uint, updates map[string]any) error
	Delete(ctx context.Context, tenantID, id uint) error
}

// ChannelListOptions 渠道列表查询条件（Repository 层只做数据过滤，不含业务判断）。
type ChannelListOptions struct {
	TenantID uint
	// IncludeGlobal 同时返回跨租户预设模板（tenant_id=0）。管理面渠道目录
	// 需要看到并启停预设渠道；下拉/自定义渠道列表保持只读本租户行。
	IncludeGlobal bool
	Keyword       string
	Enabled       *bool
	Limit         int
	Offset        int
}

type channelRepo struct {
	db *gorm.DB
}

// NewChannelRepository 创建渠道仓储（全局 DB 装配）。
func NewChannelRepository() ChannelRepository {
	return &channelRepo{db: db.GetDB()}
}

// NewChannelRepositoryWithDB 用显式句柄构造（装配点/测试用）。
func NewChannelRepositoryWithDB(gormDB *gorm.DB) ChannelRepository {
	return &channelRepo{db: gormDB}
}

func (r *channelRepo) Available() bool { return r != nil && r.db != nil }

func (r *channelRepo) Create(ctx context.Context, ch *model.Channel) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	if ch == nil {
		return errors.New("渠道为空")
	}
	if ch.TenantID == ChannelGlobalTenantID {
		now := time.Now()
		return r.db.WithContext(tenant.WithSystemScope(ctx)).Raw(
			`INSERT INTO channels (tenant_id, name, code, type, enabled, remark, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			uint(0), ch.Name, ch.Code, ch.Type, ch.Enabled, ch.Remark, now, now,
		).Scan(&ch.ID).Error
	}
	return r.db.WithContext(ctx).Create(ch).Error
}

func (r *channelRepo) GetByID(ctx context.Context, tenantID, id uint) (*model.Channel, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	var ch model.Channel
	// Find + Limit(1) 与 First 语义相同，但未命中不会触发 GORM record-not-found
	// 日志。channels 是全局目录，租户查不到后回落 tenant_id=0 是常态，用 First
	// 会让每次回落都打一条 error 级“record not found”，把真实错误淹没。
	res := r.db.WithContext(ctx).Limit(1).Find(&ch, "tenant_id = ? AND id = ?", tenantID, id)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	if edition.IsDomesticChannel(ch.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, nil
	}
	return &ch, nil
}

// GetGlobalByID 读取跨租户预设模板行（tenant_id=0）。管理面对预设渠道做
// 启停/详情时必须走系统作用域，否则租户 callback 会注入 tenant_id 把模板行过滤掉。
func (r *channelRepo) GetGlobalByID(ctx context.Context, id uint) (*model.Channel, error) {
	if !r.Available() || id == 0 {
		return nil, nil
	}
	var ch model.Channel
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).
		First(&ch, "tenant_id = ? AND id = ?", ChannelGlobalTenantID, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if edition.IsDomesticChannel(ch.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, nil
	}
	return &ch, nil
}

func (r *channelRepo) GetByCode(ctx context.Context, code string) (*model.Channel, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	// 预设码是跨租户全局唯一的模板键（global_uniq_channel_code）。必须显式切系统
	// 作用域：否则租户 callback 会注入 tenant_id=?，把 tenant_id=0 的全局模板行过滤
	// 掉，EnsurePresets 误判为「未播种」再 INSERT，撞唯一键 -> /api/channels/catalog
	// 恒 409（2026-11-26 线上实证）。与上方接口注释「显式走系统作用域」一致。
	var ch model.Channel
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).First(&ch, "code = ?", code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 版本类型控制：开源版下国内渠道视为不存在（fail-closed），避免旁路。
	if edition.IsDomesticChannel(ch.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, nil
	}
	return &ch, nil
}

func (r *channelRepo) GetByTenantAndCode(ctx context.Context, tenantID uint, code string) (*model.Channel, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	var ch model.Channel
	err := r.db.WithContext(ctx).First(&ch, "tenant_id = ? AND code = ?", tenantID, code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if edition.IsDomesticChannel(ch.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, nil
	}
	return &ch, nil
}

func (r *channelRepo) List(ctx context.Context, opts ChannelListOptions) ([]model.Channel, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	q := r.db.WithContext(ctx).Model(&model.Channel{})
	if opts.IncludeGlobal {
		boundID, bound := tenant.FromContext(ctx)
		if opts.TenantID == 0 || (bound && boundID != opts.TenantID) || (!bound && tenant.IsMultiTenant() && !tenant.IsSystemScope(ctx)) {
			return nil, errors.New("渠道列表租户上下文缺失或不匹配")
		}
		q = q.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id IN ?", []uint{opts.TenantID, ChannelGlobalTenantID})
	} else {
		q = q.Where("tenant_id = ?", opts.TenantID)
	}
	if opts.Keyword != "" {
		q = q.Where("name ILIKE ? OR code ILIKE ?", "%"+opts.Keyword+"%", "%"+opts.Keyword+"%")
	}
	if opts.Enabled != nil {
		q = q.Where("enabled = ?", *opts.Enabled)
	}
	if opts.Limit > 0 {
		q = q.Limit(opts.Limit)
	}
	if opts.Offset > 0 {
		q = q.Offset(opts.Offset)
	}
	var rows []model.Channel
	if err := q.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	// 版本类型控制：开源版下国内渠道不出现在任何列表（defense-in-depth）。
	if !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		filtered := make([]model.Channel, 0, len(rows))
		for i := range rows {
			if edition.IsDomesticChannel(rows[i].Code) {
				continue
			}
			filtered = append(filtered, rows[i])
		}
		rows = filtered
	}
	return rows, nil
}

func (r *channelRepo) Update(ctx context.Context, tenantID, id uint, updates map[string]any) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	if len(updates) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Channel{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(updates).Error
}

func (r *channelRepo) Delete(ctx context.Context, tenantID, id uint) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&model.Channel{}).Error
}

// FindByCodeAnyEdition 按 code 直查，不过版本门。
//
// channels.code 是全局唯一（global_uniq_channel_code）：国内渠道在开源版被
// GetByCode 过滤成 nil，但行还在、code 仍被占。补建渠道行前必须先看这一眼，
// 否则会撞唯一键，把「该渠道被当前版本隐藏」误报成「建渠道失败」。
//
// 不复制 GetByCode 的租户回落：预设模板行（tenant_id=0）与租户自有行都可能命中，
// 这里只回答「这个 code 有没有行」，取第一条即可。
func (r *channelRepo) FindByCodeAnyEdition(ctx context.Context, code string) (*model.Channel, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	code = strings.TrimSpace(strings.ToLower(code))
	if code == "" {
		return nil, nil
	}
	var rows []model.Channel
	if err := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.Channel{}).
		Where("code = ?", code).Order("tenant_id ASC, id ASC").Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}
