package model

import (
	"time"

	"gorm.io/gorm"
)

// CustomerChannel 客户-渠道身份绑定副表
//
// 业务场景：同一个 OneID（手机号/邮箱）客户可能在多个渠道都有账号。
// 主表 Customer 记录最常用的身份字段（首渠道），其余渠道身份存此表。
// 自动同步：所有渠道 webhook 入站时自动 Upsert（按 OneID + channel）。
type CustomerChannel struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID uint `gorm:"primaryKey" json:"id"`
	// OneID 宽度必须与 customers.unified_id 对齐（varchar(128)）。
	// 手机号型 OneID = "phone:" + sha256 hex(64) = 70 字符，
	// 若此处收窄为 varchar(64)，合并客户时 ReassignOneID 写回 one_id 会报
	// `value too long for type character varying(64)`，整个合并事务回滚。
	// 两条唯一键（specs/024 T501/T502，迁移 065）：
	//   业务键 idx_oneid_channel   (tenant_id, one_id, channel, account_id)  WHERE deleted_at IS NULL
	//   身份锚 idx_channel_identity (tenant_id, channel, account_id, channel_user_id)
	//                                                   WHERE deleted_at IS NULL AND channel_user_id <> ''
	// tenant_id 由 tenancyidx.Normalize 启动时复合化补到列首（tag 里不写，避免两处定义漂移）。
	// 谓词写在 tag 里：软删行不再占键，否则「删了再插同一身份」永远撞唯一键。
	// tag 口径必须与迁移 065 逐列一致（2026-11-18 对抗复核：tag 曾漏 idx_channel_identity
	// 的 channel 列、业务键名未带 v2 —— AutoMigrate 新装库的身份锚形状错，065 的
	// IF NOT EXISTS 会静默跳过修复）。tenant_id 由 tenancyidx.Normalize 复合化补到列首。
	OneID         string         `gorm:"type:varchar(128);index;uniqueIndex:idx_oneid_channel_v2,priority:2,where:deleted_at IS NULL" json:"one_id"`
	Channel       string         `gorm:"type:varchar(32);uniqueIndex:idx_oneid_channel_v2,priority:3,where:deleted_at IS NULL;uniqueIndex:idx_channel_identity,priority:2,where:deleted_at IS NULL AND channel_user_id <> ''" json:"channel"`
	GroupCode     string         `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	ChannelUserID string         `gorm:"type:varchar(128);index;not null;default:'';uniqueIndex:idx_channel_identity,priority:4,where:deleted_at IS NULL AND channel_user_id <> ''" json:"channel_user_id"`
	ChannelName   string         `gorm:"type:varchar(128)" json:"channel_name"`
	AccountID     string         `gorm:"type:varchar(64);index;not null;default:'';uniqueIndex:idx_oneid_channel_v2,priority:4,where:deleted_at IS NULL;uniqueIndex:idx_channel_identity,priority:3,where:deleted_at IS NULL AND channel_user_id <> ''" json:"account_id"`
	GroupID       string         `gorm:"type:varchar(64)" json:"group_id,omitempty"`
	IsGroup       bool           `gorm:"default:false" json:"is_group"`
	IsPrimary     bool           `gorm:"default:false" json:"is_primary"`
	PreferredRank int            `gorm:"default:0" json:"preferred_rank"`
	LastSeenAt    time.Time      `gorm:"autoUpdateTime" json:"last_seen_at"`
	FirstSeenAt   time.Time      `gorm:"autoCreateTime" json:"first_seen_at"`
	CreatedAt     time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time      `gorm:"autoUpdateTime" json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// TableName 表名
func (CustomerChannel) TableName() string {
	return "customer_channels"
}
