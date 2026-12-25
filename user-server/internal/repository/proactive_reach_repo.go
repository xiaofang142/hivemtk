// proactive_reach_repo.go 主动触达仓储（客户读取/偏好渠道/账号查找）
package repository

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type ProactiveReachRepository struct {
	db *gorm.DB
}

func NewProactiveReachRepository(db *gorm.DB) *ProactiveReachRepository {
	return &ProactiveReachRepository{db: db}
}

func (r *ProactiveReachRepository) GetCustomerByID(ctx context.Context, id string) (*model.Customer, error) {
	if r.db == nil {
		return nil, nil
	}
	var c model.Customer
	if err := r.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return nil, nil
	}
	return &c, nil
}

func (r *ProactiveReachRepository) GetCustomerByUnifiedID(ctx context.Context, oneID string) (*model.Customer, error) {
	if r.db == nil {
		return nil, nil
	}
	var c model.Customer
	if err := r.db.WithContext(ctx).First(&c, "unified_id = ?", oneID).Error; err != nil {
		return nil, nil
	}
	return &c, nil
}

// ListCustomerChannelsByOneID 读客户偏好渠道（主渠道优先、偏好序、最近活跃序）
func (r *ProactiveReachRepository) ListCustomerChannelsByOneID(ctx context.Context, oneID string) ([]model.CustomerChannel, error) {
	if r.db == nil {
		return nil, nil
	}
	var rows []model.CustomerChannel
	err := r.db.WithContext(ctx).
		Where("one_id = ?", oneID).
		Order("is_primary DESC, preferred_rank ASC, last_seen_at DESC").
		Find(&rows).Error
	return rows, err
}

// FindActiveAccountID 按渠道查找第一个可用账号，返回账号业务 ID；
// 各渠道账号表结构不同，此处按渠道分派查询，无可用账号返回错误。
// 桥接渠道的可达性按"最后同步时间落在 grace 窗口内"判（与渠道总览同口径），
// 不能按 status='online' 选号——扩展崩溃/断网会把该列粘在 online，选中的是永远不来取消息的账号。
func (r *ProactiveReachRepository) FindActiveAccountID(ctx context.Context, channel string, bridgeGraceSeconds int) (string, error) {
	if r.db == nil {
		return "", errors.New("db not available")
	}
	switch channel {
	case "telegram":
		var acc struct {
			ID uint
		}
		if err := r.db.WithContext(ctx).Table(model.AdapterAccount{}.TableName()).Where("group_code = ? AND status = ?", "telegram", 1).Order("id ASC").First(&acc).Error; err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", acc.ID), nil
	case "whatsapp":
		var acc struct {
			ID uint
		}
		if err := r.db.WithContext(ctx).Table(model.AdapterAccount{}.TableName()).Where("group_code = ? AND status = ?", "whatsapp", 1).Order("id ASC").First(&acc).Error; err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", acc.ID), nil
	case "feishu":
		var acc struct {
			ID uint
		}
		if err := r.db.WithContext(ctx).Table(model.AdapterAccount{}.TableName()).Where("group_code = ? AND status = ?", "feishu", 1).Order("id ASC").First(&acc).Error; err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", acc.ID), nil
	case "wecom":
		var acc struct {
			ID uint
		}
		if err := r.db.WithContext(ctx).Table(model.AdapterAccount{}.TableName()).Where("group_code = ? AND login_state = ?", "wecom", "online").Order("id ASC").First(&acc).Error; err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", acc.ID), nil
	case "douyin", "tiktok", "kuaishou", "xiaohongshu", "xianyu",
		"jd", "bilibili", "weibo", "personal_wx", "pdd":
		// 在线判定与渠道总览共用 bridgeOnlineSQLPredicate，保证面板报可达与消息真发得出去不分叉。
		var acc struct {
			AccountID string
		}
		if err := r.db.WithContext(ctx).Table("bridge_accounts").Scopes(groupCodeScope(channel)).Where(bridgeOnlineSQLPredicate, bridgeStatusOffline, bridgeGraceSeconds).
			Order("last_sync_at DESC").First(&acc).Error; err != nil {
			return "", err
		}
		return acc.AccountID, nil
	case "wechat":

		var acc struct {
			ID uint
		}
		if err := r.db.WithContext(ctx).Table(model.AdapterAccount{}.TableName()).
			Where("group_code = ? AND status = ?", "wechat_official", 1).
			Where("COALESCE(config ->> 'app_id', '') <> '' AND COALESCE(config ->> 'app_secret', '') <> ''").
			Order("id ASC").First(&acc).Error; err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", acc.ID), nil
	}
	return "", fmt.Errorf("account lookup not supported for channel: %s", channel)
}
