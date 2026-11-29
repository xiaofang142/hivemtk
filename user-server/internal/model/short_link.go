package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/utils/bcrypt"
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
	// 历史行可能是明文：VerifyAccessPassword 双读识别，成功校验后就地改写为摘要。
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

// bcryptHashPrefixes bcrypt 摘要的合法前缀。
func isBcryptHash(s string) bool {
	return strings.HasPrefix(s, "$2a$") || strings.HasPrefix(s, "$2b$") || strings.HasPrefix(s, "$2y$")
}

// HashAccessPassword 把访问密码写成 bcrypt 摘要；空串表示"无密码"。
func (s *ShortLink) HashAccessPassword(raw string) error {
	if raw == "" {
		s.Password = ""
		return nil
	}
	h, err := bcrypt.HashPassword(raw)
	if err != nil {
		return err
	}
	s.Password = h
	return nil
}

// HasAccessPassword 是否设置了访问密码（不暴露摘要）。
func (s *ShortLink) HasAccessPassword() bool {
	return s != nil && s.Password != ""
}

// VerifyAccessPassword 校验访问密码，兼容历史明文行。
// legacy=true 表示库里存的还是明文，调用方应在成功校验后立即 HashAccessPassword
// 并回写（双读 + 成功即重哈希）。
func (s *ShortLink) VerifyAccessPassword(raw string) (ok bool, legacy bool) {
	if s == nil || s.Password == "" {
		return true, false
	}
	if isBcryptHash(s.Password) {
		return bcrypt.CheckPassword(s.Password, raw) == nil, false
	}
	// 存量明文：先各自 SHA-256 定长，再做常量时间比较。
	// 直接 ConstantTimeCompare 会在长度不同时立即返回 0（长度侧信道），
	// 定长摘要把比较固定为 32 字节，只泄露"是否相等"。
	stored := sha256.Sum256([]byte(s.Password))
	given := sha256.Sum256([]byte(raw))
	return subtle.ConstantTimeCompare(stored[:], given[:]) == 1, true
}
