package model

import "time"

const (
	SupplyChainMatchItemTriggerStatusPending   = "pending"
	SupplyChainMatchItemTriggerStatusRetryable = "retryable"
	SupplyChainMatchItemTriggerStatusCompleted = "completed"
	SupplyChainMatchItemTriggerStatusExhausted = "exhausted"
)

const SupplyChainMatchItemTriggerMaxAttempts = 5

type SupplyChainMatchItemTrigger struct {
	ID           uint64     `gorm:"primaryKey;autoIncrement;index:idx_supply_chain_match_item_trigger_due,priority:4" json:"id"`
	TenantID     uint       `gorm:"not null;uniqueIndex:uq_supply_chain_match_item_trigger,priority:1;index:idx_supply_chain_match_item_trigger_due,priority:1" json:"tenant_id"`
	ItemID       string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_match_item_trigger,priority:2" json:"item_id"`
	ItemRevision uint       `gorm:"not null;default:0" json:"item_revision"`
	Status       string     `gorm:"type:varchar(16);not null;default:'pending';index:idx_supply_chain_match_item_trigger_due,priority:2" json:"status"`
	Attempts     uint       `gorm:"not null;default:0" json:"attempts"`
	FailureCode  string     `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	NextRetryAt  *time.Time `gorm:"type:timestamptz;index:idx_supply_chain_match_item_trigger_due,priority:3" json:"next_retry_at"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainMatchItemTrigger) TableName() string { return "supply_chain_match_item_triggers" }
