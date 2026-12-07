package model

import "time"

// LeadMiningRule 线索发掘规则（agent/channel/account 三粒度）。
//
// 表由迁移 091（每租户回填一条 global 规则）建立，094 再次以幂等方式确保列齐全。
// 优先级：agent > channel > account > global；账号绑定哪个线索发现智能体，就取
// 该智能体自己的规则。scope_id 在 channel/agent 时存主键 id（不是识别码字符串）。
// 租户隔离：tenant_id 必填，仓储层缺租户一律 fail-closed。
type LeadMiningRule struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID       int64       `gorm:"primaryKey;autoIncrement" json:"id"`
	Scope    string      `gorm:"column:scope;type:varchar(16);not null;default:'global'" json:"scope"`
	ScopeID  uint        `gorm:"column:scope_id;not null;default:0" json:"scope_id"`
	Keywords JSONStrings `gorm:"column:keywords;type:jsonb;default:'[]'" json:"keywords"`

	// SemanticKeywords 语义关键词：由 T036 的语义检测器做同义/相关词扩展匹配，
	// 与 Keywords 的字面匹配互为补充，二者并行执行、各自留证。
	SemanticKeywords  JSONStrings `gorm:"column:semantic_keywords;type:jsonb;default:'[]'" json:"semantic_keywords"`
	SystemDescription string      `gorm:"column:system_description;type:text;default:''" json:"system_description"`
	Enabled           bool        `gorm:"column:enabled;not null;default:true" json:"enabled"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 线索发掘规则表。
func (LeadMiningRule) TableName() string { return "lead_mining_rules" }
