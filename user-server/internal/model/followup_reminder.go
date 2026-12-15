package model

import "time"

type FollowUpReminder struct {
	TenantID        uint       `gorm:"not null;default:1;index:idx_followup_tenant_owner_status,priority:1" json:"tenant_id"`
	ID              string     `gorm:"type:varchar(64);primaryKey" json:"id"`
	CustomerID      string     `gorm:"type:varchar(128);index" json:"customer_id"`
	SourceAccountID string     `gorm:"type:varchar(64);not null;default:'';index" json:"source_account_id"`
	PlanRecordID    string     `gorm:"type:varchar(32);not null;default:'';index" json:"plan_record_id"`
	ActionKey       string     `gorm:"type:varchar(128);not null;default:'';index" json:"action_key,omitempty"`
	OneID           string     `gorm:"type:varchar(64)" json:"one_id"`
	OwnerID         string     `gorm:"type:varchar(64);index:idx_followup_tenant_owner_status,priority:2" json:"owner_id"`
	Type            string     `gorm:"type:varchar(32)" json:"type"`
	Priority        int        `gorm:"default:1" json:"priority"`
	Title           string     `gorm:"type:varchar(200)" json:"title"`
	Description     string     `gorm:"type:text" json:"description"`
	DueAt           time.Time  `gorm:"index" json:"due_at"`
	CreatedAt       time.Time  `json:"created_at"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	Status          string     `gorm:"type:varchar(16);default:'pending';index:idx_followup_tenant_owner_status,priority:3" json:"status"`
	SOPName         string     `gorm:"type:varchar(100)" json:"sop_name,omitempty"`
	AutoHandle      bool       `json:"auto_handle"`
	Channel         string     `gorm:"type:varchar(32)" json:"channel,omitempty"`
}

func (*FollowUpReminder) TableName() string {
	return "follow_up_reminders"
}
