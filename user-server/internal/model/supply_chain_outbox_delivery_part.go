package model

import "time"

type SupplyChainOutboxDeliveryPart struct {
	ID                uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID          uint       `gorm:"not null;uniqueIndex:uq_supply_chain_outbox_part,priority:1;uniqueIndex:uq_supply_chain_outbox_part_idempotency,priority:1;index:idx_supply_chain_outbox_part_due,priority:1" json:"tenant_id"`
	DeliveryID        uint64     `gorm:"not null;uniqueIndex:uq_supply_chain_outbox_part,priority:2;index:idx_supply_chain_outbox_part_due,priority:2" json:"delivery_id"`
	PartIndex         uint       `gorm:"not null;uniqueIndex:uq_supply_chain_outbox_part,priority:3;index:idx_supply_chain_outbox_part_due,priority:3" json:"part_index"`
	PartCount         uint       `gorm:"not null;default:1" json:"part_count"`
	IdempotencyKey    string     `gorm:"type:varchar(160);not null;uniqueIndex:uq_supply_chain_outbox_part_idempotency,priority:2" json:"idempotency_key"`
	Status            string     `gorm:"type:varchar(16);not null;default:'pending';index:idx_supply_chain_outbox_part_due,priority:4" json:"status"`
	AttemptCount      uint       `gorm:"not null;default:0" json:"attempt_count"`
	LastAttemptKey    string     `gorm:"type:varchar(160);not null;default:''" json:"last_attempt_key"`
	FailureCode       string     `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	NextAttemptAt     *time.Time `json:"next_attempt_at,omitempty"`
	LastAttemptAt     *time.Time `json:"last_attempt_at,omitempty"`
	ClaimToken        string     `gorm:"type:varchar(64);not null;default:''" json:"-"`
	LeaseUntil        *time.Time `gorm:"type:timestamptz" json:"-"`
	ContentHash       string     `gorm:"type:char(64);not null;default:''" json:"content_hash"`
	ContentRuneLength uint       `gorm:"not null;default:0" json:"content_rune_length"`
	ContentByteLength uint       `gorm:"not null;default:0" json:"content_byte_length"`
	TemplateVersion   uint       `gorm:"not null;default:0" json:"template_version"`
	RenderMode        string     `gorm:"type:varchar(16);not null;default:'multipart'" json:"render_mode"`
	CreatedAt         time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainOutboxDeliveryPart) TableName() string {
	return "supply_chain_outbox_delivery_parts"
}
