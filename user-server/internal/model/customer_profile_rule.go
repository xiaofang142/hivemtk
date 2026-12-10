package model

import "time"

type CustomerProfileRule struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID                int64       `gorm:"primaryKey;autoIncrement" json:"id"`
	Scope             string      `gorm:"column:scope;type:varchar(16);not null;default:'global'" json:"scope"`
	ScopeID           uint        `gorm:"column:scope_id;not null;default:0" json:"scope_id"`
	TagPool           JSONStrings `gorm:"column:tag_pool;type:jsonb;default:'[]'" json:"tag_pool"`
	Keywords          JSONStrings `gorm:"column:keywords;type:jsonb;default:'[]'" json:"keywords"`
	SemanticKeywords  JSONStrings `gorm:"column:semantic_keywords;type:jsonb;default:'[]'" json:"semantic_keywords"`
	SystemDescription string      `gorm:"column:system_description;type:text;default:''" json:"system_description"`
	Enabled           bool        `gorm:"column:enabled;not null;default:true" json:"enabled"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (CustomerProfileRule) TableName() string { return "customer_profile_rules" }
