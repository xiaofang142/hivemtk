package model

import "time"

type TenantEditionSetting struct {
	TenantID    uint      `gorm:"column:tenant_id;primaryKey;not null" json:"tenant_id"`
	VersionType string    `gorm:"column:version_type;type:varchar(16);not null;default:'opensource'" json:"version_type"`
	UpdatedBy   uint      `gorm:"column:updated_by;not null;default:0" json:"updated_by"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (TenantEditionSetting) TableName() string { return "tenant_edition_settings" }
