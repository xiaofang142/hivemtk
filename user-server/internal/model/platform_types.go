package model

import (
	"time"
)

// Platform 平台类型
type Platform string

const (
	PlatformDouyin      = "douyin"
	PlatformKuaishou    = "kuaishou"
	PlatformXiaohongshu = "xiaohongshu"
	PlatformXianyu      = "xianyu"
	PlatformTiktok      = "tiktok"
	PlatformWeChat      = "wechat"
	PlatformWeb         = "web"
	PlatformWebEmbed    = "web_embed"
)

// MessageType 消息类型
type MessageType string

const (
	MessageTypeText  MessageType = "text"
	MessageTypeImage MessageType = "image"
	MessageTypeVideo MessageType = "video"
	MessageTypeAudio MessageType = "audio"
	MessageTypeFile  MessageType = "file"
	MessageTypeCard  MessageType = "card"
)

// PlatformAccount 平台账号配置
type PlatformAccount struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID            uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	GroupCode     string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID     string     `gorm:"type:varchar(50)" json:"account_id"`
	AccountName   string     `gorm:"type:varchar(100)" json:"account_name"`
	AccountAvatar string     `gorm:"type:varchar(500)" json:"account_avatar"`
	Config        string     `gorm:"type:text" json:"config"`
	Cookie        string     `gorm:"type:text" json:"-"`
	Token         string     `gorm:"type:text" json:"-"`
	Status        int        `gorm:"default:1" json:"status"`
	LastSyncAt    *time.Time `json:"last_sync_at"`
	ExpiresAt     *time.Time `json:"expires_at"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 指定表名
func (PlatformAccount) TableName() string {
	return "platform_accounts"
}

// KnowledgeHit 知识库命中结果
type KnowledgeHit struct {
	ID         uint    `json:"id"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
	Source     string  `json:"source"`
	CategoryID uint    `json:"category_id"`
}
