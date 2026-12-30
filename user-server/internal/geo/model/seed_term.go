package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 种子词条类目：技术/概念属性词 / 业务线核心词 / 品牌组合词
const (
	SeedTermCategoryTechAttr   = "tech_attr"
	SeedTermCategoryCoreTerm   = "core_term"
	SeedTermCategoryBrandCombo = "brand_combo"
)

// GeoSeedTerm GEO 关键词种子词条（数据库驱动，替代硬编码 TechStackAttrs）。
//
// DB 是唯一真实来源，可经 /geo/seed-terms 接口查看与维护；空表不再自动
// 播种，缺省包（TechStackAttrs + BusinessLines + 品牌组合）只由显式重播写入。
type GeoSeedTerm struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	Term         string `gorm:"type:varchar(200);uniqueIndex;not null" json:"term"`
	Category     string `gorm:"type:varchar(32);index" json:"category"`
	BusinessLine string `gorm:"type:varchar(64);index;default:''" json:"business_line"`
	Source       string `gorm:"type:varchar(200);default:''" json:"source"`
	// 不能声明 gorm default：零值 false 会被 GORM 省略而落成列默认 true，
	// 于是「显式停用」的写入静默变成启用。
	Active bool `gorm:"index" json:"active"`
	Sort   int  `gorm:"default:0;index" json:"sort"`

	CreatedAt time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

func (m *GeoSeedTerm) TableName() string {
	return "geo_seed_terms"
}

func (m *GeoSeedTerm) BeforeCreate(tx *gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	return nil
}
