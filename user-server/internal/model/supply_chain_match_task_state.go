package model

import "time"

const (
	SupplyChainMatchTaskStateCompleted = "completed"
	SupplyChainMatchTaskStateRetryable = "retryable"
	SupplyChainMatchTaskStateExhausted = "exhausted"
)

const SupplyChainMatchTaskStateMaxAttempts = 5

type SupplyChainMatchTaskState struct {
	ID          uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID    uint       `gorm:"not null;uniqueIndex:uq_supply_chain_match_task_state,priority:1;index:idx_supply_chain_match_task_state_due,priority:1" json:"tenant_id"`
	TaskID      string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_match_task_state,priority:2;index:idx_supply_chain_match_task_state_due,priority:2" json:"task_id"`
	Status      string     `gorm:"type:varchar(32);not null;index:idx_supply_chain_match_task_state_due,priority:3" json:"status"`
	FailureCode string     `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	Attempts    uint       `gorm:"not null;default:0" json:"attempts"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	NextRetryAt *time.Time `gorm:"index:idx_supply_chain_match_task_state_due,priority:4" json:"next_retry_at"`
}

func (SupplyChainMatchTaskState) TableName() string { return "supply_chain_match_task_states" }
