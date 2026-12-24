package model

import "time"

const (
	AIReplyRecoveryPending   = "pending"
	AIReplyRecoveryRetry     = "retry"
	AIReplyRecoveryRunning   = "running"
	AIReplyRecoveryDelivered = "delivered"
	AIReplyRecoveryExhausted = "exhausted"

	AIReplyRecoveryDefaultMaxAttempts = 8
)

type AIReplyRecovery struct {
	TenantID uint   `gorm:"not null;default:1;index:idx_ai_reply_recovery_due,priority:1;uniqueIndex:uq_ai_reply_recovery_conversation,priority:1" json:"tenant_id"`
	ID       uint64 `gorm:"primaryKey;autoIncrement" json:"id"`

	Platform       string `gorm:"type:varchar(64);not null;default:'';uniqueIndex:uq_ai_reply_recovery_conversation,priority:2" json:"platform"`
	GroupCode      string `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID      string `gorm:"type:varchar(64);not null;default:'';uniqueIndex:uq_ai_reply_recovery_conversation,priority:3" json:"account_id"`
	ConversationID string `gorm:"type:varchar(191);not null;uniqueIndex:uq_ai_reply_recovery_conversation,priority:4" json:"conversation_id"`

	OriginKey string `gorm:"type:varchar(191);not null;default:''" json:"origin_key"`
	Reason    string `gorm:"type:varchar(32);not null;default:''" json:"reason"`
	Revision  int64  `gorm:"not null;default:1" json:"revision"`

	Status      string `gorm:"type:varchar(16);not null;default:'pending';index:idx_ai_reply_recovery_due,priority:2" json:"status"`
	Attempts    int    `gorm:"not null;default:0" json:"attempts"`
	MaxAttempts int    `gorm:"not null;default:8" json:"max_attempts"`
	LastError   string `gorm:"type:text;not null;default:''" json:"last_error"`

	ClaimToken    string     `gorm:"type:varchar(64);not null;default:''" json:"claim_token"`
	LeaseUntil    *time.Time `json:"lease_until,omitempty"`
	NextAttemptAt time.Time  `gorm:"index:idx_ai_reply_recovery_due,priority:3;not null" json:"next_attempt_at"`
	DeliveredAt   *time.Time `json:"delivered_at,omitempty"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (AIReplyRecovery) TableName() string { return "ai_reply_recovery" }
