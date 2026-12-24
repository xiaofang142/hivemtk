package model

import "time"

const (
	CustomerProfileTaskPending    = "pending"
	CustomerProfileTaskRetry      = "retry"
	CustomerProfileTaskProcessing = "processing"
	CustomerProfileTaskCompleted  = "completed"
	CustomerProfileTaskReview     = "review"
)

type CustomerProfileTask struct {
	TenantID uint   `gorm:"not null;default:1;uniqueIndex:uq_customer_profile_task_hub,priority:1;index:idx_customer_profile_task_due,priority:1;index:idx_customer_profile_task_session,priority:1" json:"tenant_id"`
	ID       uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	HubID    uint   `gorm:"not null;uniqueIndex:uq_customer_profile_task_hub,priority:2;index:idx_customer_profile_task_session,priority:3" json:"hub_id"`
	BatchID  *uint  `gorm:"index:idx_customer_profile_task_batch" json:"batch_id,omitempty"`

	SessionKey     string     `gorm:"type:varchar(64);not null;index:idx_customer_profile_task_session,priority:2" json:"session_key"`
	SubjectKey     string     `gorm:"type:varchar(64);not null;default:'';index:idx_customer_profile_task_subject" json:"subject_key"`
	Platform       string     `gorm:"type:varchar(30);not null;default:''" json:"platform"`
	GroupCode      string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountRef     string     `gorm:"type:varchar(100);not null;default:''" json:"account_ref"`
	IsGroup        bool       `gorm:"not null;default:false" json:"is_group"`
	GroupID        string     `gorm:"type:varchar(100);not null;default:''" json:"group_id"`
	ConversationID string     `gorm:"type:varchar(100);not null;default:''" json:"conversation_id"`
	SenderID       string     `gorm:"type:varchar(100);not null;default:''" json:"sender_id"`
	Partition      string     `gorm:"type:varchar(16);not null;default:'fresh'" json:"partition"`
	PolicyVersion  uint       `gorm:"not null;default:0" json:"policy_version"`
	ReceivedAt     *time.Time `json:"received_at,omitempty"`
	Disposition    string     `gorm:"type:varchar(32);not null;default:''" json:"disposition"`
	Status         string     `gorm:"type:varchar(16);not null;default:'pending';index:idx_customer_profile_task_due,priority:2" json:"status"`
	Attempts       int        `gorm:"not null;default:0" json:"attempts"`
	LastError      string     `gorm:"type:text;not null;default:''" json:"last_error"`

	RequestedModel      string `gorm:"type:varchar(128);not null;default:''" json:"requested_model"`
	Model               string `gorm:"type:varchar(128);not null;default:''" json:"model"`
	ModelFallbackReason string `gorm:"type:varchar(64);not null;default:''" json:"model_fallback_reason"`

	ClaimToken     string     `gorm:"type:varchar(64);not null;default:''" json:"claim_token"`
	LeaseUntil     *time.Time `json:"lease_until,omitempty"`
	NextAttemptAt  time.Time  `gorm:"not null;index:idx_customer_profile_task_due,priority:3" json:"next_attempt_at"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	Generation     int        `gorm:"not null;default:1" json:"generation"`
	FirstFailureAt *time.Time `json:"first_failure_at,omitempty"`
	BlockDeadline  *time.Time `json:"block_deadline,omitempty"`
	FailureReason  string     `gorm:"type:varchar(64);not null;default:''" json:"failure_reason"`
	IsolatedAt     *time.Time `json:"isolated_at,omitempty"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (CustomerProfileTask) TableName() string { return "customer_profile_tasks" }
