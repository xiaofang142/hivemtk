package model

import "time"

const (
	AgentQualityReviewSourceFailureIsolation = "failure_isolation"
	AgentQualityReviewStatusPending          = "pending"
)

type AgentQualityReview struct {
	ID               uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_agent_quality_review,priority:1;index:idx_agent_quality_review_status,priority:1" json:"tenant_id"`
	WorkType         string    `gorm:"type:varchar(32);not null;uniqueIndex:uq_agent_quality_review,priority:2" json:"work_type"`
	WorkID           string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_agent_quality_review,priority:3" json:"work_id"`
	MemberID         string    `gorm:"type:varchar(128);not null;default:'';uniqueIndex:uq_agent_quality_review,priority:4" json:"member_id"`
	Stage            string    `gorm:"type:varchar(32);not null;default:'analyse';uniqueIndex:uq_agent_quality_review,priority:5" json:"stage"`
	ReasonCode       string    `gorm:"type:varchar(64);not null;default:'';uniqueIndex:uq_agent_quality_review,priority:6" json:"reason_code"`
	Source           string    `gorm:"type:varchar(32);not null;default:'failure_isolation'" json:"source"`
	Status           string    `gorm:"type:varchar(16);not null;default:'pending';index:idx_agent_quality_review_status,priority:2" json:"status"`
	FailureID        uint64    `gorm:"not null;default:0;index" json:"failure_id"`
	InputDigest      string    `gorm:"type:char(64);not null;default:''" json:"input_digest"`
	StructureVersion string    `gorm:"type:varchar(64);not null;default:''" json:"structure_version"`
	Reason           string    `gorm:"type:text;not null;default:''" json:"reason"`
	CheckpointJSON   string    `gorm:"type:jsonb;not null;default:'{}'" json:"checkpoint_json"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (AgentQualityReview) TableName() string { return "agent_quality_reviews" }
