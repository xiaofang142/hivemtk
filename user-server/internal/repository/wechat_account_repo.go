// wechat_account_repo.go 微信公众号账号与消息仓储
package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

// ErrWechatAccountNotFound 更新/删除命中的是被隔离条件挡掉的 0 行：
// 多租户模式下这既可能是行本就不存在，也可能是不属于当前租户——对外都回 404，
// 不能让"改了 0 行"被当成更新成功（否则跨租户 PUT 会收到"更新成功"而对方数据没动）。
var ErrWechatAccountNotFound = errors.New("wechat: 公众号账号不存在")

// WechatAccountRepository 公众号账号 CRUD 与消息落库收口
type WechatAccountRepository struct {
	db *gorm.DB
}

// NewWechatAccountRepository 用全局连接构造（无参服务构造器走这一扇门）。
// 全局未初始化时 db 为 nil，各方法按既有语义回 gorm.ErrInvalidDB。
func NewWechatAccountRepository() *WechatAccountRepository {
	return &WechatAccountRepository{db: _db.GetDB()}
}

// NewWechatAccountRepositoryWithDB 构造指定连接（测试/装配点显式注入）
func NewWechatAccountRepositoryWithDB(db *gorm.DB) *WechatAccountRepository {
	return &WechatAccountRepository{db: db}
}

// List 列出全部公众号账号（id 升序）
func (r *WechatAccountRepository) List(ctx context.Context) ([]model.WechatAccount, error) {
	if r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var accounts []model.WechatAccount
	err := r.db.WithContext(ctx).Order("id ASC").Find(&accounts).Error
	return accounts, err
}

// GetByID 按 PK 取账号
func (r *WechatAccountRepository) GetByID(ctx context.Context, id uint) (*model.WechatAccount, error) {
	if r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var acc model.WechatAccount
	if err := r.db.WithContext(ctx).First(&acc, id).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

// GetFirstActive 取第一个 active 且凭证完整的账号（智能选渠道兜底）
func (r *WechatAccountRepository) GetFirstActive(ctx context.Context) (*model.WechatAccount, error) {
	if r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var acc model.WechatAccount
	err := r.db.WithContext(ctx).
		Where("status = ?", "active").
		Where("app_id <> ? AND app_secret <> ?", "", "").
		Order("id ASC").
		First(&acc).Error
	if err != nil {
		return nil, err
	}
	return &acc, nil
}

// Create 创建账号
func (r *WechatAccountRepository) Create(ctx context.Context, acc *model.WechatAccount) error {
	if r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Create(acc).Error
}

// UpdateCredentials 更新账号凭证字段
func (r *WechatAccountRepository) UpdateCredentials(ctx context.Context, acc *model.WechatAccount) error {
	// 主键守卫必须前置于 db == nil 检查：on 模式下租户回调会在
	// Before("gorm:update") 注入 WHERE tenant_id=?，让 GORM 的 ErrMissingWhereClause
	// 守卫误以为「有 WHERE」而放行；ID=0 的 acc 会让 Model(acc) 退化为无主键条件，
	// 于是把当前租户的全部账号批量覆盖成同一组凭证（RowsAffected>0，还不报 404）。
	if acc == nil || acc.ID == 0 {
		return ErrWechatAccountNotFound
	}
	if r.db == nil {
		return gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Model(acc).Updates(map[string]any{
		"app_id":           acc.AppID,
		"app_secret":       acc.AppSecret,
		"original_id":      acc.OriginalID,
		"token":            acc.Token,
		"encoding_aes_key": acc.EncodingAESKey,
		"agent_id":         acc.AgentID,
		"status":           acc.Status,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrWechatAccountNotFound
	}
	return nil
}

// Delete 删除账号
func (r *WechatAccountRepository) Delete(ctx context.Context, id uint) error {
	if r.db == nil {
		return gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Delete(&model.WechatAccount{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrWechatAccountNotFound
	}
	return nil
}

// CreateMessage 落库公众号消息（收/发共用）
func (r *WechatAccountRepository) CreateMessage(ctx context.Context, msg *model.WechatMessage) error {
	if r.db == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Create(msg).Error
}
