package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// ChatChannelRepository 客服 Web Widget 渠道仓库
//
// 五层架构 §三.5：将 service 层的 s.db.* 调用收敛到 repository，
// service 层禁止直接持有/调用 *gorm.DB。
type ChatChannelRepository struct {
	db *gorm.DB
}

// ErrChatChannelBindingAmbiguous 同一租户账号关联多份展示配置，不能任选一份。
var ErrChatChannelBindingAmbiguous = errors.New("账号关联的展示配置不唯一")

// NewChatChannelRepositoryWithDB 创建指定数据库连接的渠道仓库实例（用于 service 依赖注入 / 测试）
//
// 不做 nil 兜底：隐式回落到全局句柄会把"装配点拿错了 db"变成运行期才显形的跨库读写，
// 而本仓的装配口径是显式注入（router/main 传 gormDB）。
func NewChatChannelRepositoryWithDB(db *gorm.DB) *ChatChannelRepository {
	return &ChatChannelRepository{db: db}
}

// scopedChannelQuery 渠道读取的租户第二道闸。
//
// 渠道行自带 tenant_id，业务键（channel_id / app_key）在租户复合唯一索引下只在
// 租户内唯一（每租户自动创建的 default/{platform}_card 注定跨租户重复）。隔离
// GORM callback 只在 AutoMigrate 装配的那个连接上注册，仓储若被换成别的句柄
// （测试/多库装配）就失去唯一保护——这里按 tenant.ScopeQuery 的口径把谓词写进
// SQL：off 直通、系统作用域直通（公开访客链的归属由 service 侧守卫裁决）、
// on + 已绑定追加 tenant_id = ?、on + 未绑定 fail-closed（绝不退化成跨租户并集）。
func (r *ChatChannelRepository) scopedChannelQuery(ctx context.Context) (*gorm.DB, error) {
	q := r.db.WithContext(ctx).Model(&model.ChatChannel{})
	return tenant.ScopeQuery(ctx, q)
}

func (r *ChatChannelRepository) Create(ctx context.Context, channel *model.ChatChannel) error {
	if channel == nil {
		return errors.New("展示渠道为空")
	}
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenantID == 0 || tenant.IsSystemScope(ctx) || channel.TenantID != tenantID {
		return errors.New("展示渠道必须属于当前租户")
	}
	return r.db.WithContext(ctx).Create(channel).Error
}

func (r *ChatChannelRepository) CreateWithAccount(ctx context.Context, channel *model.ChatChannel, account *model.ChannelAccount) error {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenantID == 0 || tenant.IsSystemScope(ctx) || channel.TenantID != tenantID || account.TenantID != tenantID {
		return errors.New("渠道与账号必须属于当前租户")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		catalog := NewChannelRepositoryWithDB(tx.Clauses(clause.Locking{Strength: "SHARE"}))
		preset, err := catalog.GetByCode(ctx, string(model.PlatformWebEmbed))
		if err != nil {
			return err
		}
		if preset == nil || !preset.Enabled {
			return ErrChannelAccountChannelUnavailable
		}
		account.ChannelID = preset.ID
		if err := tx.Create(account).Error; err != nil {
			return err
		}
		channel.LinkedAccountID = &account.ID
		autoAssign, threshold := channel.AutoAssign, channel.ConfidenceThreshold
		if err := tx.Create(channel).Error; err != nil {
			return err
		}
		if autoAssign == channel.AutoAssign && threshold == channel.ConfidenceThreshold {
			return nil
		}
		channel.AutoAssign, channel.ConfidenceThreshold = autoAssign, threshold
		return NewChatChannelRepositoryWithDB(tx).Updates(ctx, channel.ID, map[string]any{
			"auto_assign":          autoAssign,
			"confidence_threshold": threshold,
		})
	})
}

// Updates 按主键 ID 批量更新字段（map 形式，零值字段也会更新）
//
// 0 行命中回 ErrRecordNotFound：服务层的每条写路径都先读过那一行，
// 更新不到只可能是行在读与写之间被删（或被租户闸挡掉）——静默成功会让调用方
// 拿着一份"已更新"的答复去读回一行旧值。
func (r *ChatChannelRepository) Updates(ctx context.Context, id uint, updates map[string]any) error {
	res := r.db.WithContext(ctx).Model(&model.ChatChannel{}).
		Where("id = ?", id).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateField 按主键 ID 更新单个字段（用于 status / app_key / app_secret_hash 等单字段切换）
//
// 0 行命中的判据与 Updates 同一条。
func (r *ChatChannelRepository) UpdateField(ctx context.Context, id uint, field string, value any) error {
	res := r.db.WithContext(ctx).Model(&model.ChatChannel{}).
		Where("id = ?", id).
		Update(field, value)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// GetByID 按主键 ID 查询渠道
//
// 主键是全局唯一的，但**归属**仍要按 ctx 收敛：公开访客链在系统作用域里认数字主键
// 等于让匿名调用方按自增序号给任意租户建会话（S078/F-S078-02），服务层已拒绝该形态；
// 这里再加显式租户谓词，保证即使回调缺席也不会跨租户读出行。
func (r *ChatChannelRepository) GetByID(ctx context.Context, id uint) (*model.ChatChannel, error) {
	q, err := r.scopedChannelQuery(ctx)
	if err != nil {
		return nil, err
	}
	var channel model.ChatChannel
	if err := q.Where("id = ?", id).First(&channel).Error; err != nil {
		return nil, err
	}
	return &channel, nil
}

// GetByChannelID 按 channel_id 查询渠道
//
// channel_id 只在租户内唯一（default/{platform}_card 每租户一行），查询必须带上
// ctx 的租户谓词；系统作用域（公开链建立租户上下文之前）由服务层的歧义守卫兜底。
func (r *ChatChannelRepository) GetByChannelID(ctx context.Context, channelID string) (*model.ChatChannel, error) {
	q, err := r.scopedChannelQuery(ctx)
	if err != nil {
		return nil, err
	}
	var channel model.ChatChannel
	if err := q.Where("channel_id = ?", channelID).First(&channel).Error; err != nil {
		return nil, err
	}
	return &channel, nil
}

// GetByLinkedAccountID 仅按已证明的租户及账号查展示配置，不把渠道主键当展示主键。
func (r *ChatChannelRepository) GetByLinkedAccountID(ctx context.Context, accountID uint) (*model.ChatChannel, error) {
	tid, bound := tenant.FromContext(ctx)
	if !bound || tid == 0 || accountID == 0 || tenant.IsSystemScope(ctx) {
		return nil, gorm.ErrRecordNotFound
	}
	var channels []model.ChatChannel
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND linked_account_id = ?", tid, accountID).
		Limit(2).Find(&channels).Error; err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	if len(channels) != 1 {
		return nil, ErrChatChannelBindingAmbiguous
	}
	return &channels[0], nil
}

// GetByAppKey 按 app_key 查询渠道
//
// 与 GetByChannelID 同口径：app_key 只在租户内唯一，读取必须带租户谓词。
func (r *ChatChannelRepository) GetByAppKey(ctx context.Context, appKey string) (*model.ChatChannel, error) {
	q, err := r.scopedChannelQuery(ctx)
	if err != nil {
		return nil, err
	}
	var channel model.ChatChannel
	if err := q.Where("app_key = ?", appKey).First(&channel).Error; err != nil {
		return nil, err
	}
	return &channel, nil
}

// GetByTenantAndChannelID 按（租户, channel_id）精确查询渠道。
//
// 专供自动建渠道的并发冲突重查：业务键在复合唯一索引下只在租户内唯一，冲突后的
// 重查必须钉死在**发起创建的那个租户**上，不能沿用调用方 ctx——公开链的 ctx 可能
// 是系统作用域（跨租户并集），退回去会在别人的同名 default 上"成功"。
func (r *ChatChannelRepository) GetByTenantAndChannelID(ctx context.Context, tenantID uint, channelID string) (*model.ChatChannel, error) {
	var channel model.ChatChannel
	if err := r.db.WithContext(ctx).Model(&model.ChatChannel{}).
		Where("tenant_id = ? AND channel_id = ?", tenantID, channelID).
		First(&channel).Error; err != nil {
		return nil, err
	}
	return &channel, nil
}

// ChatChannelListQuery 渠道列表查询条件（与 service 层字段对齐）
type ChatChannelListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// ListByQuery 按条件分页查询渠道列表
//
// 行为与原 service.List 一致：
//   - keyword 同时模糊匹配 channel_name / app_key
//   - status 等值过滤
//   - 按 id DESC 排序
func (r *ChatChannelRepository) ListByQuery(ctx context.Context, q ChatChannelListQuery) ([]model.ChatChannel, int64, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 || q.PageSize > 100 {
		q.PageSize = 20
	}

	tx := r.db.WithContext(ctx).Model(&model.ChatChannel{})
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		tx = tx.Where("channel_name LIKE ? OR app_key LIKE ?", like, like)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var channels []model.ChatChannel
	if err := tx.Order("id DESC").
		Offset((q.Page - 1) * q.PageSize).
		Limit(q.PageSize).
		Find(&channels).Error; err != nil {
		return nil, 0, err
	}
	return channels, total, nil
}

// IncrementVisitorCount 增加访客计数（visitor_count + 1）
func (r *ChatChannelRepository) IncrementVisitorCount(ctx context.Context, channelID string) error {
	return r.db.WithContext(ctx).Model(&model.ChatChannel{}).
		Where("channel_id = ?", channelID).
		UpdateColumn("visitor_count", gorm.Expr("visitor_count + 1")).Error
}

// IncrementSessionCount 增加会话计数（session_count + 1）
func (r *ChatChannelRepository) IncrementSessionCount(ctx context.Context, channelID string) error {
	return r.db.WithContext(ctx).Model(&model.ChatChannel{}).
		Where("channel_id = ?", channelID).
		UpdateColumn("session_count", gorm.Expr("session_count + 1")).Error
}
