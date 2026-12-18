package model

import "time"

type SupplyChainItemProjection struct {
	ID                uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID          uint       `gorm:"not null;uniqueIndex:uq_supply_chain_item_projection,priority:1;index:idx_supply_chain_item_projection_customer,priority:1" json:"tenant_id"`
	ItemID            string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_item_projection,priority:2" json:"item_id"`
	Revision          uint       `gorm:"not null" json:"revision"`
	CustomerID        string     `gorm:"type:varchar(128);not null;index:idx_supply_chain_item_projection_customer,priority:2" json:"customer_id"`
	Role              string     `gorm:"type:varchar(8);not null" json:"role"`
	SourceAccountID   string     `gorm:"type:varchar(128);not null" json:"source_account_id"`
	Status            string     `gorm:"type:varchar(16);not null" json:"status"`
	ValidFrom         *time.Time `json:"valid_from,omitempty"`
	ValidUntil        *time.Time `json:"valid_until,omitempty"`
	ContentHash       string     `gorm:"type:varchar(128);not null;default:''" json:"content_hash"`
	ModelVersion      string     `gorm:"type:varchar(128);not null;default:''" json:"model_version"`
	KeywordText       string     `gorm:"type:text;not null;default:''" json:"keyword_text"`
	SpecificationText string     `gorm:"type:text;not null;default:''" json:"specification_text"`
	LocationText      string     `gorm:"type:text;not null;default:''" json:"location_text"`
	PriceStatus       string     `gorm:"type:varchar(32);not null;default:''" json:"price_status"`
	Currency          string     `gorm:"type:varchar(16);not null;default:''" json:"currency"`
	MinAmount         string     `gorm:"type:varchar(64);not null;default:''" json:"min_amount"`
	MaxAmount         string     `gorm:"type:varchar(64);not null;default:''" json:"max_amount"`
	Unit              string     `gorm:"type:varchar(32);not null;default:''" json:"unit"`
	EvidenceCount     uint       `gorm:"not null;default:0" json:"evidence_count"`
	UpdatedAt         time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainItemProjection) TableName() string {
	return "supply_chain_item_projections"
}

type SupplyChainCustomerProfileProjection struct {
	ID          uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID    uint      `gorm:"not null;uniqueIndex:uq_supply_chain_customer_profile_projection,priority:1" json:"tenant_id"`
	CustomerID  string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_customer_profile_projection,priority:2" json:"customer_id"`
	ItemCount   uint      `gorm:"not null;default:0" json:"item_count"`
	BuyerCount  uint      `gorm:"not null;default:0" json:"buyer_count"`
	SellerCount uint      `gorm:"not null;default:0" json:"seller_count"`
	ActiveCount uint      `gorm:"not null;default:0" json:"active_count"`
	KeywordText string    `gorm:"type:text;not null;default:''" json:"keyword_text"`
	SummaryJSON string    `gorm:"type:jsonb;not null;default:'{}'" json:"summary"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainCustomerProfileProjection) TableName() string {
	return "supply_chain_customer_profile_projections"
}
