package model

import "time"

type AgentQualityReceipt struct {
	ID               uint      `gorm:"primaryKey"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:1"`
	HubID            uint      `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:5"`
	Module           string    `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:3"`
	AccountID        uint      `gorm:"not null;index:idx_quality_account_received,priority:2"`
	Platform         string    `gorm:"not null"`
	GroupCode        string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	IsGroup          bool      `gorm:"not null"`
	AgentID          uint      `gorm:"not null"`
	PolicyVersion    uint      `gorm:"not null"`
	Mode             string    `gorm:"not null"`
	Eligibility      string    `gorm:"not null"`
	Reason           string    `gorm:"not null"`
	InitialPartition string    `gorm:"not null"`
	Partition        string    `gorm:"not null"`
	ReceivedAt       time.Time `gorm:"not null;index:idx_quality_account_received,priority:4"`
	ResultCode       string    `gorm:"not null"`
	BatchID          *uint
	FirstCompletedAt *time.Time
	EffectStatus     string    `gorm:"not null"`
	CreatedAt        time.Time `gorm:"not null"`
}

func (AgentQualityReceipt) TableName() string { return "agent_quality_receipts" }
