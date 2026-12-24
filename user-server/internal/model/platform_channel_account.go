package model

import "time"

type PlatformChannelAccount struct {
	TenantID          uint      `gorm:"primaryKey;autoIncrement:false" json:"tenant_id"`
	Platform          string    `gorm:"primaryKey;type:varchar(32)" json:"platform"`
	GroupCode         string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	PlatformAccountID uint      `gorm:"primaryKey;autoIncrement:false" json:"platform_account_id"`
	ChannelAccountID  uint      `gorm:"not null;uniqueIndex:global_uniq_platform_channel_account" json:"channel_account_id"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (PlatformChannelAccount) TableName() string { return "platform_channel_accounts" }
