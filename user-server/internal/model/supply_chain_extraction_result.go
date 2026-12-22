package model

import "time"

type SupplyChainExtractionResult struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"-"`
	TenantID            uint      `gorm:"not null;uniqueIndex:uq_supply_chain_extraction_result_task,priority:1" json:"tenant_id"`
	TaskID              string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_extraction_result_task,priority:2" json:"task_id"`
	ModelVersion        string    `gorm:"type:varchar(128);not null;default:''" json:"model_version"`
	Provider            string    `gorm:"type:varchar(128);not null;default:''" json:"provider"`
	ActualModel         string    `gorm:"column:model;type:varchar(128);not null;default:''" json:"model"`
	RequestedModel      string    `gorm:"type:varchar(128);not null;default:''" json:"requested_model"`
	ModelFallbackReason string    `gorm:"type:varchar(64);not null;default:''" json:"model_fallback_reason"`
	ResultJSON          string    `gorm:"type:jsonb;not null;default:'{}'" json:"result"`
	CreatedAt           time.Time `gorm:"autoCreateTime" json:"created_at"`
}

type SupplyChainExtractionTrace struct {
	Provider            string
	ActualModel         string
	RequestedModel      string
	ModelFallbackReason string
}

func (SupplyChainExtractionResult) TableName() string { return "supply_chain_extraction_results" }
