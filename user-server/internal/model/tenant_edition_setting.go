package model

import "time"

type TenantEditionSetting struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID    uint      `gorm:"column:tenant_id;not null;uniqueIndex" json:"tenant_id"`
	VersionType string    `gorm:"type:varchar(16);not null;default:''" json:"version_type"`
	UpdatedBy   uint      `json:"updated_by"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (TenantEditionSetting) TableName() string { return "tenant_edition_settings" }
