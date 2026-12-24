package model

import "time"

type ReplyGroupGrant struct {
	TenantID        uint        `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uq_reply_grant_version" json:"-"`
	ID              uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	AccountID       uint        `gorm:"not null;uniqueIndex:uq_reply_grant_version" json:"account_id"`
	Platform        string      `gorm:"type:varchar(32);not null;uniqueIndex:uq_reply_grant_version" json:"platform"`
	GroupCode       string      `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	GroupID         string      `gorm:"type:varchar(256);not null;uniqueIndex:uq_reply_grant_version" json:"group_id"`
	GroupName       string      `gorm:"type:varchar(256);not null;default:''" json:"group_name"`
	AgentID         uint        `gorm:"not null;uniqueIndex:uq_reply_grant_version" json:"agent_id"`
	Version         uint        `gorm:"not null;uniqueIndex:uq_reply_grant_version" json:"version"`
	Topics          JSONStrings `gorm:"type:jsonb;not null" json:"topics"`
	HelpExpressions JSONStrings `gorm:"type:jsonb;not null" json:"help_expressions"`
	Exclusions      JSONStrings `gorm:"type:jsonb;not null" json:"exclusions"`
	CreatedAt       time.Time   `gorm:"autoCreateTime" json:"created_at"`
	RevokedAt       *time.Time  `json:"revoked_at,omitempty"`
}

func (ReplyGroupGrant) TableName() string { return "reply_group_grants" }

type ReplyDispatchDecision struct {
	TenantID         uint       `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uni_reply_dispatch_outbound,priority:1;uniqueIndex:uq_reply_clarification,priority:1" json:"-"`
	ID               uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	OutboundHubID    uint       `gorm:"not null;uniqueIndex:uni_reply_dispatch_outbound,priority:2" json:"outbound_hub_id"`
	SourceHubID      uint       `gorm:"not null;index" json:"source_hub_id"`
	AccountID        uint       `gorm:"not null;index" json:"account_id"`
	Platform         string     `gorm:"type:varchar(32);not null" json:"platform"`
	GroupID          string     `gorm:"type:varchar(256);not null" json:"group_id"`
	GrantID          uint       `gorm:"not null" json:"grant_id"`
	GrantVersion     uint       `gorm:"not null" json:"grant_version"`
	PolicyVersion    uint       `gorm:"not null" json:"policy_version"`
	AgentID          uint       `gorm:"not null" json:"agent_id"`
	ClarificationKey *string    `gorm:"size:64;uniqueIndex:uq_reply_clarification,priority:2" json:"-"`
	Decision         string     `gorm:"type:varchar(32);not null" json:"decision"`
	Reason           string     `gorm:"type:varchar(64);not null" json:"reason"`
	HandoffAt        *time.Time `json:"handoff_at,omitempty"`
	ConfirmedAt      *time.Time `json:"confirmed_at,omitempty"`
	DeliveryStatus   string     `gorm:"type:varchar(32);not null;default:'pending'" json:"delivery_status"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ReplyDispatchDecision) TableName() string { return "reply_dispatch_decisions" }
