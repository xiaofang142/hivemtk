package model

import "time"

const (
	EmployeeNotifyEventLeadDiscovery = "lead_discovery"
)

type EmployeeNotifyPreference struct {
	TenantID         uint        `gorm:"not null;default:1;uniqueIndex:idx_employee_notify_pref_tenant_user" json:"tenant_id"`
	ID               uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID           uint        `gorm:"not null;uniqueIndex:idx_employee_notify_pref_tenant_user" json:"user_id"`
	Channels         JSONStrings `gorm:"column:channels;type:jsonb;default:'[]'" json:"channels"`
	EventTypes       JSONStrings `gorm:"column:event_types;type:jsonb;default:'[\"lead_discovery\"]'" json:"event_types"`
	WeComSenderID    uint        `gorm:"column:wecom_sender_id;not null;default:0" json:"wecom_sender_id"`
	FeishuSenderID   uint        `gorm:"column:feishu_sender_id;not null;default:0" json:"feishu_sender_id"`
	TelegramSenderID uint        `gorm:"column:telegram_sender_id;not null;default:0" json:"telegram_sender_id"`
	UpdatedBy        uint        `gorm:"column:updated_by;not null;default:0" json:"updated_by"`
	CreatedAt        time.Time   `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time   `gorm:"autoUpdateTime" json:"updated_at"`
}

func (EmployeeNotifyPreference) TableName() string {
	return "employee_notify_preferences"
}

type TenantNotifySender struct {
	TenantID          uint      `gorm:"not null;default:1;uniqueIndex:idx_tenant_notify_sender_tenant_channel" json:"tenant_id"`
	ID                uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Channel           string    `gorm:"type:varchar(16);not null;uniqueIndex:idx_tenant_notify_sender_tenant_channel" json:"channel"`
	GroupCode         string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	PlatformAccountID uint      `gorm:"not null;default:0" json:"platform_account_id"`
	UpdatedBy         uint      `gorm:"column:updated_by;not null;default:0" json:"updated_by"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (TenantNotifySender) TableName() string {
	return "tenant_notify_senders"
}
