package model

import "time"

type SupplyChainNotificationTemplateRevision struct {
	ID                 string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID           uint      `gorm:"not null;uniqueIndex:uq_supply_chain_template_revision_version,priority:1" json:"tenant_id"`
	TemplateKey        string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_template_revision_version,priority:2" json:"template_key"`
	Version            uint      `gorm:"not null;uniqueIndex:uq_supply_chain_template_revision_version,priority:3" json:"version"`
	Title              string    `gorm:"type:text;not null" json:"title"`
	Body               string    `gorm:"type:text;not null" json:"body"`
	VariableSchemaJSON string    `gorm:"type:jsonb;not null;default:'{}'" json:"variable_schema"`
	SensitivityPolicy  string    `gorm:"type:varchar(32);not null;default:'safe_task'" json:"sensitivity_policy"`
	RenderMode         string    `gorm:"type:varchar(16);not null;default:'single'" json:"render_mode"`
	Status             string    `gorm:"type:varchar(16);not null;default:'draft'" json:"status"`
	CreatedBy          uint      `gorm:"not null" json:"created_by"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainNotificationTemplateRevision) TableName() string {
	return "supply_chain_notification_template_revisions"
}

type SupplyChainNotificationTemplateState struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID      uint      `gorm:"not null;uniqueIndex:uq_supply_chain_template_state_key,priority:1" json:"tenant_id"`
	TemplateKey   string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_template_state_key,priority:2" json:"template_key"`
	ActiveVersion uint      `gorm:"not null;default:0" json:"active_version"`
	Disabled      bool      `gorm:"not null;default:false" json:"disabled"`
	Version       uint      `gorm:"not null;default:1" json:"version"`
	UpdatedBy     uint      `gorm:"not null;default:0" json:"updated_by"`
	UpdatedAt     time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainNotificationTemplateState) TableName() string {
	return "supply_chain_notification_template_states"
}

type SupplyChainNotificationTemplateRelease struct {
	ID          string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID    uint      `gorm:"not null;index:idx_supply_chain_template_release_key,priority:1" json:"tenant_id"`
	TemplateKey string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_template_release_key,priority:2" json:"template_key"`
	Action      string    `gorm:"type:varchar(16);not null" json:"action"`
	FromVersion uint      `gorm:"not null;default:0" json:"from_version"`
	ToVersion   uint      `gorm:"not null;default:0" json:"to_version"`
	ActorUserID uint      `gorm:"not null" json:"actor_user_id"`
	Reason      string    `gorm:"type:text;not null;default:''" json:"reason"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainNotificationTemplateRelease) TableName() string {
	return "supply_chain_notification_template_releases"
}
