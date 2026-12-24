package model

import "time"

const (
	LeadNoticeEventFirstQualified = "first_qualified"
	LeadNoticeEventPending        = "pending"
	LeadNoticeEventSent           = "sent"
	LeadNoticeEventBlocked        = "blocked"
)

type LeadNoticeEvent struct {
	TenantID        uint        `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uq_lead_notice_event,priority:1;uniqueIndex:uq_lead_notice_recipient,priority:1" json:"tenant_id"`
	ID              uint64      `gorm:"primaryKey;autoIncrement" json:"id"`
	EventID         string      `gorm:"type:varchar(96);not null;uniqueIndex:uq_lead_notice_event,priority:2" json:"event_id"`
	DemandID        string      `gorm:"type:varchar(96);not null;uniqueIndex:uq_lead_notice_event,priority:3;index" json:"demand_id"`
	ClueID          string      `gorm:"type:varchar(64);not null;default:'';index" json:"clue_id"`
	EventType       string      `gorm:"type:varchar(32);not null;uniqueIndex:uq_lead_notice_event,priority:4" json:"event_type"`
	Channel         string      `gorm:"type:varchar(16);not null;uniqueIndex:uq_lead_notice_event,priority:5" json:"channel"`
	GroupCode       string      `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID       uint        `gorm:"not null;default:0" json:"account_id"`
	PolicyVersion   uint        `gorm:"not null;default:0" json:"policy_version"`
	Status          string      `gorm:"type:varchar(16);not null;default:'pending';index" json:"status"`
	RecipientsJSON  JSONStrings `gorm:"type:jsonb;not null;default:'[]'" json:"recipients"`
	RecipientDigest string      `gorm:"type:varchar(128);not null;default:'';uniqueIndex:uq_lead_notice_recipient,priority:2" json:"recipient_digest"`
	CreatedAt       time.Time   `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time   `gorm:"autoUpdateTime" json:"updated_at"`
}

func (LeadNoticeEvent) TableName() string { return "lead_notice_events" }
