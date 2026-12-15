package model

import "time"

const (
	AgentWorkFailureStatusActive   = "active"
	AgentWorkFailureStatusIsolated = "isolated"
	AgentWorkFailureStatusResolved = "resolved"

	AgentWorkTypeLeadAnalysisCycle = "lead_analysis_cycle"
	AgentWorkTypeProfileTask       = "profile_task"

	AgentWorkStageAnalyse     = "analyse"
	AgentWorkStageArchive     = "archive"
	AgentWorkStageOpportunity = "opportunity"
	AgentWorkStageNotify      = "notify"

	AgentFailureClassParse            = "parse_failure"
	AgentFailureClassToolUnavailable  = "tool_unavailable"
	AgentFailureClassRateLimited      = "rate_limited"
	AgentFailureClassTimeout          = "timeout"
	AgentFailureClassLockContention   = "lock_contention"
	AgentFailureClassLeaseLost        = "lease_lost"
	AgentFailureClassIdentityConflict = "identity_conflict"
	AgentFailureClassEvidenceConflict = "evidence_conflict"
	AgentFailureClassPolicyConflict   = "policy_conflict"
	AgentFailureClassEffectFailed     = "effect_failed"
)

type AgentWorkFailure struct {
	ID                     uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID               uint       `gorm:"not null;uniqueIndex:uq_agent_work_failure,priority:1" json:"tenant_id"`
	WorkType               string     `gorm:"type:varchar(32);not null;uniqueIndex:uq_agent_work_failure,priority:2" json:"work_type"`
	WorkID                 string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_agent_work_failure,priority:3" json:"work_id"`
	MemberID               string     `gorm:"type:varchar(128);not null;default:'';uniqueIndex:uq_agent_work_failure,priority:4" json:"member_id"`
	Stage                  string     `gorm:"type:varchar(32);not null;default:'analyse';uniqueIndex:uq_agent_work_failure,priority:5" json:"stage"`
	InputDigest            string     `gorm:"type:char(64);not null;default:''" json:"input_digest"`
	StructureVersion       string     `gorm:"type:varchar(64);not null;default:''" json:"structure_version"`
	Status                 string     `gorm:"type:varchar(16);not null;default:'active';index:idx_agent_work_failure_due,priority:1" json:"status"`
	FailureClass           string     `gorm:"type:varchar(32);not null;default:''" json:"failure_class"`
	ReasonCode             string     `gorm:"type:varchar(64);not null;default:''" json:"reason_code"`
	Reason                 string     `gorm:"type:text;not null;default:''" json:"reason"`
	ParseFailures          int        `gorm:"not null;default:0" json:"parse_failures"`
	ToolFailures           int        `gorm:"not null;default:0" json:"tool_failures"`
	FailureCount           int        `gorm:"not null;default:0" json:"failure_count"`
	FirstFailureAt         *time.Time `json:"first_failure_at,omitempty"`
	LastFailureAt          *time.Time `json:"last_failure_at,omitempty"`
	NextAttemptAt          *time.Time `json:"next_attempt_at,omitempty"`
	BlockDeadline          *time.Time `gorm:"index:idx_agent_work_failure_due,priority:2" json:"block_deadline,omitempty"`
	IsolatedAt             *time.Time `json:"isolated_at,omitempty"`
	IsolatedOverdueSeconds int        `gorm:"not null;default:0" json:"isolated_overdue_seconds"`
	LastSettlementID       string     `gorm:"type:varchar(128);not null;default:''" json:"last_settlement_id"`
	ReviewID               uint       `gorm:"not null;default:0" json:"review_id"`
	CheckpointJSON         string     `gorm:"type:jsonb;not null;default:'{}'" json:"checkpoint_json"`
	CreatedAt              time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt              time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (AgentWorkFailure) TableName() string { return "agent_work_failures" }
