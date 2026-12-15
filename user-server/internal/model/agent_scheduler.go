package model

import "time"

type AgentSchedulerSlot struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	Module          string    `gorm:"type:varchar(16);not null;uniqueIndex:uq_agent_scheduler_slot,priority:1" json:"module"`
	ResourceScope   string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_agent_scheduler_slot,priority:2" json:"resource_scope"`
	SlotNo          int       `gorm:"not null;uniqueIndex:uq_agent_scheduler_slot,priority:3" json:"slot_no"`
	LeaseToken      string    `gorm:"type:varchar(64);not null;default:''" json:"lease_token"`
	LeaseUntil      time.Time `gorm:"not null;default:now()" json:"lease_until"`
	Generation      uint64    `gorm:"not null;default:0" json:"generation"`
	Owner           string    `gorm:"type:varchar(128);not null;default:''" json:"owner"`
	ClaimSequence   uint64    `gorm:"not null;default:0" json:"claim_sequence"`
	FreshClaims     uint64    `gorm:"not null;default:0" json:"fresh_claims"`
	HistoryClaims   uint64    `gorm:"not null;default:0" json:"history_claims"`
	BorrowedFresh   uint64    `gorm:"not null;default:0" json:"borrowed_fresh"`
	BorrowedHistory uint64    `gorm:"not null;default:0" json:"borrowed_history"`
	FreshTenantID   uint      `gorm:"not null;default:0" json:"fresh_tenant_id"`
	HistoryTenantID uint      `gorm:"not null;default:0" json:"history_tenant_id"`
	CreatedAt       time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (AgentSchedulerSlot) TableName() string { return "agent_scheduler_slots" }

type LeadSubjectMemberOutcome struct {
	HubID          uint   `json:"hub_id"`
	Outcome        string `json:"outcome"`
	EvidenceHubIDs []uint `json:"evidence_hub_ids,omitempty"`
}
