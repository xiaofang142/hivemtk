package model

import "time"

type SupplyChainAccountNotificationGroup struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  uint      `gorm:"not null;uniqueIndex:uq_supply_chain_notification_group_id,priority:1" json:"tenant_id"`
	GroupID   string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_notification_group_id,priority:2" json:"group_id"`
	Version   uint      `gorm:"not null;default:1" json:"version"`
	CreatedBy uint      `gorm:"not null" json:"created_by"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

type SupplyChainAccountGroupAssignment struct {
	ID               uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_supply_chain_group_assignment_account,priority:1;index:idx_supply_chain_group_assignment_group,priority:1" json:"tenant_id"`
	ChannelAccountID string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_group_assignment_account,priority:2" json:"channel_account_id"`
	GroupID          string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_group_assignment_group,priority:2" json:"group_id"`
	GroupVersion     uint      `gorm:"not null;default:1" json:"group_version"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainAccountGroupAssignment) TableName() string {
	return "supply_chain_account_group_assignments"
}

func (SupplyChainAccountNotificationGroup) TableName() string {
	return "supply_chain_account_notification_groups"
}

type SupplyChainAccountGroupSnapshot struct {
	ID               uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_supply_chain_group_snapshot,priority:1;index:idx_supply_chain_group_snapshot_current,priority:1" json:"tenant_id"`
	ChannelAccountID string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_group_snapshot,priority:2;index:idx_supply_chain_group_snapshot_current,priority:2" json:"channel_account_id"`
	GroupID          string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_group_snapshot,priority:3" json:"group_id"`
	GroupVersion     uint      `gorm:"not null;uniqueIndex:uq_supply_chain_group_snapshot,priority:4;index:idx_supply_chain_group_snapshot_current,priority:3" json:"group_version"`
	EmployeeUserID   uint      `gorm:"not null;uniqueIndex:uq_supply_chain_group_snapshot,priority:5" json:"employee_user_id"`
	ChannelIdentity  string    `gorm:"type:varchar(256);not null;default:''" json:"channel_identity"`
	IdentitySource   string    `gorm:"type:varchar(32);not null;default:'';uniqueIndex:uq_supply_chain_group_snapshot,priority:6;index:idx_supply_chain_group_snapshot_current,priority:4" json:"identity_source"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainAccountGroupSnapshot) TableName() string {
	return "supply_chain_account_group_snapshots"
}

type SupplyChainAccountGroupAudit struct {
	ID               uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID         uint      `gorm:"not null;index:idx_supply_chain_group_audit,priority:1" json:"tenant_id"`
	GroupID          string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_group_audit,priority:2" json:"group_id"`
	ActorUserID      uint      `gorm:"not null" json:"actor_user_id"`
	Action           string    `gorm:"type:varchar(24);not null" json:"action"`
	Reason           string    `gorm:"type:text;not null" json:"reason"`
	AccountIDsJSON   string    `gorm:"type:jsonb;not null" json:"account_ids"`
	OldMemberIDsJSON string    `gorm:"type:jsonb;not null" json:"old_member_ids"`
	NewMemberIDsJSON string    `gorm:"type:jsonb;not null" json:"new_member_ids"`
	OldGroupVersion  uint      `gorm:"not null" json:"old_group_version"`
	NewGroupVersion  uint      `gorm:"not null" json:"new_group_version"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainAccountGroupAudit) TableName() string {
	return "supply_chain_account_group_audits"
}
