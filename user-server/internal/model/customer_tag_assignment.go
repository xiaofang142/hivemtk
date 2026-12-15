package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type CRMTagSource struct {
	Category   string  `json:"category"`
	Confidence float64 `json:"confidence"`
}

type CustomerTagAssignment struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID         string                  `gorm:"type:varchar(36);primaryKey" json:"id"`
	CustomerID string                  `gorm:"type:varchar(128);index:idx_customer_tag_assignment,unique;not null" json:"customer_id"`
	Tag        string                  `gorm:"type:varchar(100);index:idx_customer_tag_assignment,unique;not null" json:"tag"`
	Category   string                  `gorm:"type:varchar(32);index" json:"category"`
	Source     string                  `gorm:"type:varchar(32)" json:"source"`
	Sources    map[string]CRMTagSource `gorm:"type:jsonb;serializer:json;not null;default:'{}'" json:"sources"`
	Confidence float64                 `json:"confidence"`
	CreatedAt  time.Time               `gorm:"autoCreateTime" json:"created_at"`
}

func (CustomerTagAssignment) TableName() string {
	return "customer_tag_assignments"
}

func (a *CustomerTagAssignment) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.New().String()
	}
	return nil
}
