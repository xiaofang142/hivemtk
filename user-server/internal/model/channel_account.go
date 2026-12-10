package model

import "time"

// ChannelAccount 渠道账号主数据（单渠道多账号）。
//
// 对应顶层迁移 migrations/089_channel_accounts.sql。两类智能体绑定收口在本表
// （auto_reply_agent_id / lead_mining_agent_id），不再走「智能体管理里绑账号」。
// identify_code 是**每个渠道账号一枚**的唯一识别码（全局唯一，按码反查租户/账号），
// 是本语义下唯一的权威列，故用 global_uniq_ 前缀防被租户索引规范化。
// prev_code / prev_valid_until 承载重置后的短暂在途窗口：窗口内的旧码仍被
// 凭证闸门与解析器接受，窗口过后立即失效（非长期兼容期）。
type ChannelAccount struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID               uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	ChannelID        uint   `gorm:"not null;index" json:"channel_id"`
	Name             string `gorm:"type:varchar(100);not null" json:"name"`
	Remark           string `gorm:"type:varchar(500)" json:"remark"`
	SelfIdentifyName string `gorm:"type:varchar(100)" json:"self_identify_name"`
	// SelfAvatar 本账号在平台上的头像 URL，是服务端判定自他的最强基准：
	// 与消息气泡头像比对即可确定该条消息是不是自己发出的。
	// 名称只能证明「同名」，头像能证明「同一账号」；昵称会改、会重名，头像不会。
	SelfAvatar string `gorm:"type:varchar(500)" json:"self_avatar"`
	Type       string `gorm:"type:varchar(32);default:'dm';index" json:"type"`

	AutoReplyAgentID               *uint `gorm:"index" json:"auto_reply_agent_id,omitempty"`
	LeadMiningAgentID              *uint `gorm:"index" json:"lead_mining_agent_id,omitempty"`
	CustomerProfileAgentID         *uint `gorm:"index" json:"customer_profile_agent_id,omitempty"`
	GroupReplyEnabled              bool  `gorm:"not null;default:false" json:"group_reply_enabled"`
	GroupReplyMessageThreshold     int   `gorm:"not null;default:20" json:"group_reply_message_threshold"`
	GroupLeadEnabled               bool  `gorm:"not null;default:false" json:"group_lead_enabled"`
	GroupLeadMessageThreshold      int   `gorm:"not null;default:20" json:"group_lead_message_threshold"`
	PrivateReplyEnabled            bool  `gorm:"not null;default:false" json:"private_reply_enabled"`
	PrivateReplyMessageThreshold   int   `gorm:"not null;default:2" json:"private_reply_message_threshold"`
	PrivateLeadEnabled             bool  `gorm:"not null;default:false" json:"private_lead_enabled"`
	PrivateLeadMessageThreshold    int   `gorm:"not null;default:2" json:"private_lead_message_threshold"`
	GroupProfileEnabled            bool  `gorm:"not null;default:false" json:"group_profile_enabled"`
	GroupProfileMessageThreshold   int   `gorm:"not null;default:500" json:"group_profile_message_threshold"`
	PrivateProfileEnabled          bool  `gorm:"not null;default:false" json:"private_profile_enabled"`
	PrivateProfileMessageThreshold int   `gorm:"not null;default:50" json:"private_profile_message_threshold"`

	// OwnerUserIDs 负责人/多通知人（JSON 数组字符串，元素为用户 ID 字符串）。
	OwnerUserIDs JSONStrings `gorm:"type:jsonb" json:"owner_user_ids"`
	// DataScope 可见账号/行业范围 JSON 对象（数据授权维度，原 RBAC 表不改）。
	DataScope string `gorm:"type:jsonb" json:"data_scope"`

	IdentifyCode string `gorm:"type:varchar(128);uniqueIndex:global_uniq_channel_account_identify_code" json:"identify_code"`
	// 重置在途窗口：旧码在 PrevValidUntil 之前仍被接受，之后立即失效。
	PrevCode       string     `gorm:"type:varchar(128)" json:"prev_code,omitempty"`
	PrevValidUntil *time.Time `json:"prev_valid_until,omitempty"`

	Status int `gorm:"default:1;index" json:"status"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 渠道账号主数据表。
func (ChannelAccount) TableName() string { return "channel_accounts" }
