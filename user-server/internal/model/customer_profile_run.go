package model

import "time"

type CustomerProfileRun struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID               uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	ChannelAccountID uint       `gorm:"not null;default:0;uniqueIndex:uni_customer_profile_run_conversation" json:"channel_account_id"`
	ConversationID   string     `gorm:"type:varchar(100);not null;default:'';uniqueIndex:uni_customer_profile_run_conversation" json:"conversation_id"`
	GroupCode        string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	IsGroup          bool       `gorm:"default:false" json:"is_group"`
	CustomerID       string     `gorm:"type:varchar(128);default:''" json:"customer_id"`
	AgentID          uint       `gorm:"default:0" json:"agent_id"`
	LastMessageID    uint       `gorm:"default:0" json:"last_message_id"`
	MessageCount     int        `gorm:"default:0" json:"message_count"`
	Status           string     `gorm:"type:varchar(20);default:''" json:"status"`
	Tags             string     `gorm:"type:text" json:"tags"`
	Summary          string     `gorm:"type:text" json:"summary"`
	Error            string     `gorm:"type:text" json:"error"`
	LastRunAt        *time.Time `json:"last_run_at"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (CustomerProfileRun) TableName() string { return "customer_profile_runs" }
