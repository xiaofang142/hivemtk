package model

import "time"

const (
	VisitorIngressOutboxPending   = "pending"
	VisitorIngressOutboxRetry     = "retry"
	VisitorIngressOutboxSending   = "sending"
	VisitorIngressOutboxDelivered = "delivered"
	VisitorIngressOutboxExhausted = "exhausted"

	VisitorIngressOutboxDefaultMaxAttempts = 12
)

type VisitorIngressOutbox struct {
	TenantID uint   `gorm:"not null;default:1;index:idx_visitor_ingress_outbox_due,priority:1;uniqueIndex:uq_visitor_ingress_outbox_event,priority:1" json:"tenant_id"`
	ID       uint64 `gorm:"primaryKey;autoIncrement" json:"id"`

	EventID   string `gorm:"type:varchar(128);not null;uniqueIndex:uq_visitor_ingress_outbox_event,priority:2" json:"event_id"`
	SessionID string `gorm:"type:varchar(120);not null;default:'';index" json:"session_id"`

	Status      string `gorm:"type:varchar(16);not null;default:'pending';index:idx_visitor_ingress_outbox_due,priority:2" json:"status"`
	Attempts    int    `gorm:"not null;default:0" json:"attempts"`
	MaxAttempts int    `gorm:"not null;default:12" json:"max_attempts"`
	LastError   string `gorm:"type:text;not null;default:''" json:"last_error"`

	EventJSON string `gorm:"type:text;not null" json:"event_json"`

	ClaimToken    string     `gorm:"type:varchar(64);not null;default:''" json:"claim_token"`
	LeaseUntil    *time.Time `json:"lease_until,omitempty"`
	NextAttemptAt time.Time  `gorm:"index:idx_visitor_ingress_outbox_due,priority:3;not null" json:"next_attempt_at"`
	DeliveredAt   *time.Time `json:"delivered_at,omitempty"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (VisitorIngressOutbox) TableName() string { return "visitor_ingress_outbox" }
