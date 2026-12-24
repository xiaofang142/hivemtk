package model

import "time"

type LeadDemandEvidence struct {
	TenantID       uint      `gorm:"primaryKey;autoIncrement:false" json:"tenant_id"`
	DemandID       string    `gorm:"primaryKey;type:varchar(96)" json:"demand_id"`
	HubID          uint      `gorm:"primaryKey;autoIncrement:false" json:"hub_id"`
	JudgementID    string    `gorm:"type:varchar(32);not null;index" json:"judgement_id"`
	GroupCode      string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID      string    `gorm:"type:varchar(128);not null" json:"account_id"`
	ConversationID string    `gorm:"type:varchar(128);not null" json:"conversation_id"`
	SenderID       string    `gorm:"type:varchar(128);not null" json:"sender_id"`
	SupportKind    string    `gorm:"type:varchar(24);not null;default:'direct'" json:"support_kind"`
	EvidenceAt     time.Time `gorm:"not null;index" json:"evidence_at"`
	ExpiresAt      time.Time `gorm:"not null" json:"expires_at"`
	CreatedAt      time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (LeadDemandEvidence) TableName() string { return "lead_demand_evidence" }
