package model

import (
	"time"
)

// ShortLink 短链模型
type ShortLink struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID          uint   `json:"id" gorm:"primaryKey"`
	ShortCode   string `json:"short_code" gorm:"uniqueIndex;size:20;not null;comment:短码"`
	OriginalURL string `json:"original_url" gorm:"size:2048;not null;comment:原始URL"`
	Title       string `json:"title" gorm:"size:255;comment:标题"`
	Description string `json:"description" gorm:"size:512;comment:描述"`
	DomainID    uint   `json:"domain_id" gorm:"comment:域名ID"`
	// Password 访问密码的 bcrypt 摘要（列名沿用 password，避免存量库结构迁移）。
	// 历史行可能是明文：cards service 双读识别，成功校验后就地改写为摘要。
	// json:"-" 保证任何直接把模型序列化的路径都不会带出摘要/明文（S011-02）。
	Password   string     `json:"-" gorm:"size:100;comment:访问密码(bcrypt)"`
	ExpireTime *time.Time `json:"expire_time" gorm:"comment:过期时间"`
	ClickCount int        `json:"click_count" gorm:"default:0;comment:点击次数"`
	Status     int        `json:"status" gorm:"default:1;comment:状态"`
	CreatedAt  time.Time  `json:"created_at" gorm:"autoCreateTime;comment:创建时间"`
	UpdatedAt  time.Time  `json:"updated_at" gorm:"autoUpdateTime;comment:更新时间"`
}

// TableName 返回表名
func (ShortLink) TableName() string {
	return "short_links"
}
