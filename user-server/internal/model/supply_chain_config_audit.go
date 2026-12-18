package model

import "time"

type SupplyChainConfigAudit struct {
	ID          uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID    uint      `gorm:"not null;index:idx_supply_chain_config_audit,priority:1" json:"tenant_id"`
	EntityType  string    `gorm:"type:varchar(24);not null;index:idx_supply_chain_config_audit,priority:2" json:"entity_type"`
	EntityID    string    `gorm:"type:varchar(128);not null;index:idx_supply_chain_config_audit,priority:3" json:"entity_id"`
	ActorUserID uint      `gorm:"not null" json:"actor_user_id"`
	Action      string    `gorm:"type:varchar(24);not null" json:"action"`
	Reason      string    `gorm:"type:text;not null;default:''" json:"reason"`
	OldVersion  uint      `gorm:"not null;default:0" json:"old_version"`
	NewVersion  uint      `gorm:"not null;default:0" json:"new_version"`
	DetailJSON  string    `gorm:"type:jsonb;not null;default:'{}'" json:"detail"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainConfigAudit) TableName() string {
	return "supply_chain_config_audits"
}
