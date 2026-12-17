package model

import "time"

type CustomerOriginRepairBatch struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID                   string     `gorm:"type:varchar(64);primaryKey" json:"id"`
	RequestID            string     `gorm:"type:varchar(128);index" json:"request_id,omitempty"`
	Status               string     `gorm:"type:varchar(32);not null;default:'applied';index" json:"status"`
	Reason               string     `gorm:"type:text;not null;default:''" json:"reason,omitempty"`
	RollbackReason       string     `gorm:"type:text;not null;default:''" json:"rollback_reason,omitempty"`
	OperatorID           uint       `gorm:"not null;default:0" json:"operator_id"`
	OperatorName         string     `gorm:"type:varchar(100);not null;default:''" json:"operator_name"`
	RepairableCount      int        `gorm:"not null;default:0" json:"repairable_count"`
	ChangedCount         int        `gorm:"not null;default:0" json:"changed_count"`
	SkippedCount         int        `gorm:"not null;default:0" json:"skipped_count"`
	ConflictCount        int        `gorm:"not null;default:0" json:"conflict_count"`
	MissingCount         int        `gorm:"not null;default:0" json:"missing_count"`
	RolledBackCount      int        `gorm:"not null;default:0" json:"rolled_back_count"`
	RollbackSkippedCount int        `gorm:"not null;default:0" json:"rollback_skipped_count"`
	ReportJSON           string     `gorm:"type:jsonb;not null;default:'{}'" json:"-"`
	CreatedAt            time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	RolledBackAt         *time.Time `json:"rolled_back_at,omitempty"`
}

func (CustomerOriginRepairBatch) TableName() string {
	return "customer_origin_repair_batches"
}

type CustomerOriginRepairItem struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID               uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	BatchID          string     `gorm:"type:varchar(64);not null;index" json:"batch_id"`
	CustomerID       string     `gorm:"type:varchar(128);not null;index" json:"customer_id"`
	Status           string     `gorm:"type:varchar(32);not null;index" json:"status"`
	Reason           string     `gorm:"type:text;not null;default:''" json:"reason,omitempty"`
	OriginalSnapshot string     `gorm:"type:jsonb;not null;default:'{}'" json:"original_snapshot"`
	AppliedSnapshot  string     `gorm:"type:jsonb;not null;default:'{}'" json:"applied_snapshot"`
	EvidenceJSON     string     `gorm:"type:jsonb;not null;default:'{}'" json:"evidence"`
	RollbackReason   string     `gorm:"type:text;not null;default:''" json:"rollback_reason,omitempty"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	RolledBackAt     *time.Time `json:"rolled_back_at,omitempty"`
}

func (CustomerOriginRepairItem) TableName() string {
	return "customer_origin_repair_items"
}
