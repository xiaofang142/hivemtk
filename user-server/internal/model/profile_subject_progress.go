package model

import "time"

type ProfileSubjectProgress struct {
	TenantID         uint       `gorm:"not null;uniqueIndex:uq_profile_subject_progress,priority:1" json:"tenant_id"`
	ID               uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	StreamKey        string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_profile_subject_progress,priority:2" json:"stream_key"`
	GroupCode        string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountRef       string     `gorm:"type:varchar(100);not null;default:''" json:"account_ref"`
	IsGroup          bool       `gorm:"not null;default:false" json:"is_group"`
	GroupID          string     `gorm:"type:varchar(100);not null;default:''" json:"group_id"`
	ConversationID   string     `gorm:"type:varchar(100);not null;default:''" json:"conversation_id"`
	SenderID         string     `gorm:"type:varchar(100);not null;default:''" json:"sender_id"`
	LastSettledHubID uint       `gorm:"not null;default:0" json:"last_settled_hub_id"`
	LastSettledAt    *time.Time `json:"last_settled_at,omitempty"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ProfileSubjectProgress) TableName() string { return "profile_subject_progress" }
