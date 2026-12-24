package model

import "time"

type AgentQualityPolicy struct {
	ID                 uint       `gorm:"primaryKey" json:"-"`
	TenantID           uint       `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current" json:"-"`
	Platform           string     `gorm:"not null" json:"platform"`
	GroupCode          string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID          uint       `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current" json:"account_id"`
	Module             string     `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current;check:quality_module,module IN ('reply','lead','profile')" json:"module"`
	AgentID            uint       `gorm:"not null" json:"agent_id"`
	Version            uint       `gorm:"not null;uniqueIndex:uq_quality_version" json:"version"`
	Mode               string     `gorm:"not null;check:quality_mode,mode IN ('observe','paused','enforce')" json:"mode"`
	IsCurrent          bool       `gorm:"not null" json:"-"`
	MinScore           int        `gorm:"not null" json:"min_score"`
	ValiditySeconds    int        `gorm:"not null" json:"validity_seconds"`
	BatchWindowSeconds int        `gorm:"not null" json:"batch_window_seconds"`
	AllowFallback      bool       `gorm:"not null" json:"allow_fallback"`
	CutoverAt          *time.Time `json:"cutover_at"`
	MaxHubID           uint       `gorm:"not null" json:"max_hub_id"`
	ChangedBy          uint       `gorm:"not null" json:"changed_by"`
	CreatedAt          time.Time  `gorm:"not null" json:"created_at"`
}

func (AgentQualityPolicy) TableName() string { return "agent_quality_policies" }
