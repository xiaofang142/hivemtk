package model

import "time"

type Company struct {
	TenantID    uint       `gorm:"not null;default:1;index" json:"tenant_id"`
	ID          int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name        string     `gorm:"type:varchar(200);not null;index" json:"name"`
	Domain      string     `gorm:"type:varchar(200)" json:"domain"`
	Industry    string     `gorm:"type:varchar(50)" json:"industry"`
	Tags        string     `gorm:"type:text;not null;default:'[]'" json:"tags"`
	Region      string     `gorm:"type:varchar(64);index" json:"region,omitempty"`
	Size        string     `gorm:"type:varchar(20)" json:"size"`
	Metadata    string     `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	OwnerUserID *uint      `gorm:"index" json:"owner_user_id,omitempty"`
	Source      string     `gorm:"type:varchar(64);not null;default:''" json:"source"`
	SourceRef   string     `gorm:"type:varchar(255);not null;default:''" json:"source_ref"`
	CreatedBy   *uint      `json:"created_by,omitempty"`
	UpdatedBy   *uint      `json:"updated_by,omitempty"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	DeletedAt   *time.Time `gorm:"index" json:"deleted_at,omitempty"`
}

func (Company) TableName() string { return "companies" }

type CustomerCompanyRelation struct {
	TenantID        uint       `gorm:"not null;default:1;index" json:"tenant_id"`
	ID              int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID      string     `gorm:"type:varchar(128);not null;index" json:"customer_id"`
	CompanyID       int64      `gorm:"not null;index" json:"company_id"`
	RelationType    string     `gorm:"type:varchar(32);not null;default:'primary'" json:"relation_type"`
	IsPrimary       bool       `gorm:"not null;default:false" json:"is_primary"`
	Source          string     `gorm:"type:varchar(64);not null;default:''" json:"source"`
	SourceRef       string     `gorm:"type:varchar(255);not null;default:''" json:"source_ref"`
	SourceAccountID string     `gorm:"type:varchar(64);not null;default:'';index" json:"source_account_id"`
	CustomerName    string     `gorm:"->;-:migration" json:"customer_name,omitempty"`
	CompanyName     string     `gorm:"->;-:migration" json:"company_name,omitempty"`
	CreatedBy       *uint      `json:"created_by,omitempty"`
	UpdatedBy       *uint      `json:"updated_by,omitempty"`
	CreatedAt       time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	DeletedAt       *time.Time `gorm:"index" json:"deleted_at,omitempty"`
}

func (CustomerCompanyRelation) TableName() string { return "customer_company_relations" }
