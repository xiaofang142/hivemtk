package model

import "time"

type LeadAnalysisScope struct {
	ScopeID            string    `gorm:"primaryKey;type:varchar(64)" json:"scope_id"`
	TenantID           uint      `gorm:"not null;index:idx_lead_scope_tenant" json:"tenant_id"`
	CanonicalAccountID uint      `gorm:"not null" json:"canonical_account_id"`
	Platform           string    `gorm:"type:varchar(32);not null" json:"platform"`
	Module             string    `gorm:"type:varchar(16);not null" json:"module"`
	IsGroup            bool      `gorm:"not null" json:"is_group"`
	ConversationID     string    `gorm:"type:varchar(512);not null" json:"conversation_id"`
	ActiveCycleID      string    `gorm:"type:varchar(32);not null;default:''" json:"active_cycle_id"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (LeadAnalysisScope) TableName() string { return "lead_analysis_scopes" }

type LeadAnalysisReceipt struct {
	TenantID  uint      `gorm:"primaryKey;autoIncrement:false" json:"tenant_id"`
	HubID     int64     `gorm:"primaryKey;autoIncrement:false" json:"hub_id"`
	Module    string    `gorm:"primaryKey;type:varchar(16)" json:"module"`
	ScopeID   string    `gorm:"type:varchar(64);not null;index:idx_lead_receipt_scope_state,priority:1" json:"scope_id"`
	State     string    `gorm:"type:varchar(16);not null;index:idx_lead_receipt_scope_state,priority:2" json:"state"`
	CycleID   string    `gorm:"type:varchar(32);not null;default:'';index" json:"cycle_id"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (LeadAnalysisReceipt) TableName() string { return "lead_analysis_receipts" }

type LeadAnalysisCycle struct {
	CycleID        string      `gorm:"primaryKey;type:varchar(32)" json:"cycle_id"`
	TenantID       uint        `gorm:"not null;index:idx_lead_cycle_due,priority:1" json:"tenant_id"`
	ScopeID        string      `gorm:"type:varchar(64);not null;index" json:"scope_id"`
	Status         string      `gorm:"type:varchar(32);not null;index:idx_lead_cycle_due,priority:2" json:"status"`
	LeaseToken     string      `gorm:"type:varchar(32);not null" json:"lease_token"`
	LeaseUntil     time.Time   `gorm:"not null" json:"lease_until"`
	DueAt          time.Time   `gorm:"not null;index:idx_lead_cycle_due,priority:3" json:"due_at"`
	MessageIDs     JSONStrings `gorm:"type:jsonb;not null;default:'[]'" json:"message_ids"`
	PolicyJSON     string      `gorm:"type:jsonb;not null;default:'{}'" json:"policy_json"`
	SnapshotJSON   string      `gorm:"type:jsonb;not null;default:'{}'" json:"snapshot_json"`
	ResultJSON     string      `gorm:"type:jsonb;not null;default:'{}'" json:"result_json"`
	Generation     int         `gorm:"not null;default:1" json:"generation"`
	FirstFailureAt *time.Time  `json:"first_failure_at,omitempty"`
	BlockDeadline  *time.Time  `json:"block_deadline,omitempty"`
	FailureReason  string      `gorm:"type:varchar(64);not null;default:''" json:"failure_reason"`
	IsolatedAt     *time.Time  `json:"isolated_at,omitempty"`
	CreatedAt      time.Time   `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time   `gorm:"autoUpdateTime" json:"updated_at"`
}

func (LeadAnalysisCycle) TableName() string { return "lead_analysis_cycles" }

type LeadAnalysisSnapshot struct {
	Messages                []MessageHub `json:"messages"`
	CycleMessageIDs         JSONStrings  `json:"cycle_message_ids"`
	FrozenAt                time.Time    `json:"frozen_at"`
	SupersededFailedCycleID string       `json:"superseded_failed_cycle_id,omitempty"`
}

type LeadAnalysisEffect struct {
	TenantID    uint      `gorm:"primaryKey;autoIncrement:false" json:"tenant_id"`
	CycleID     string    `gorm:"primaryKey;type:varchar(32)" json:"cycle_id"`
	Name        string    `gorm:"primaryKey;type:varchar(32)" json:"name"`
	CompletedAt time.Time `gorm:"not null" json:"completed_at"`
}

func (LeadAnalysisEffect) TableName() string { return "lead_analysis_effects" }
