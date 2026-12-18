package model

import "time"

type SupplyChainKnowledgeFact struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID     uint      `gorm:"not null;uniqueIndex:uq_supply_chain_knowledge_fact,priority:1;index:idx_supply_chain_knowledge_fact_customer,priority:1" json:"tenant_id"`
	CustomerID   string    `gorm:"type:varchar(128);not null;index:idx_supply_chain_knowledge_fact_customer,priority:2" json:"customer_id"`
	ItemID       string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_knowledge_fact,priority:2" json:"item_id"`
	ItemRevision uint      `gorm:"not null;uniqueIndex:uq_supply_chain_knowledge_fact,priority:3" json:"item_revision"`
	EvidenceID   string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_knowledge_fact,priority:4" json:"evidence_id"`
	Field        string    `gorm:"type:varchar(128);not null" json:"field"`
	Value        string    `gorm:"type:text;not null" json:"value"`
	SourceType   string    `gorm:"type:varchar(24);not null" json:"source_type"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainKnowledgeFact) TableName() string {
	return "supply_chain_knowledge_facts"
}

type SupplyChainProjectionEvent struct {
	ID                uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID          uint      `gorm:"not null;uniqueIndex:uq_supply_chain_projection_event,priority:1;index:idx_supply_chain_projection_event_status,priority:1" json:"tenant_id"`
	EventKey          string    `gorm:"type:varchar(160);not null;uniqueIndex:uq_supply_chain_projection_event,priority:2" json:"event_key"`
	Kind              string    `gorm:"type:varchar(32);not null" json:"kind"`
	AggregateType     string    `gorm:"type:varchar(32);not null" json:"aggregate_type"`
	AggregateID       string    `gorm:"type:varchar(128);not null" json:"aggregate_id"`
	AggregateRevision uint      `gorm:"not null" json:"aggregate_revision"`
	Status            string    `gorm:"type:varchar(16);not null;default:'pending';index:idx_supply_chain_projection_event_status,priority:2" json:"status"`
	Attempts          uint      `gorm:"not null;default:0" json:"attempts"`
	LastError         string    `gorm:"type:varchar(500);not null;default:''" json:"last_error"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainProjectionEvent) TableName() string {
	return "supply_chain_projection_events"
}
