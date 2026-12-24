package model

import "time"

type ChannelAccount struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID               uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	ChannelID        uint   `gorm:"not null;default:0;index" json:"channel_id"`
	GroupCode        string `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	Name             string `gorm:"type:varchar(100);not null" json:"name"`
	Remark           string `gorm:"type:varchar(500)" json:"remark"`
	SelfIdentifyName string `gorm:"type:varchar(100)" json:"self_identify_name"`
	SelfAvatar       string `gorm:"type:varchar(500)" json:"self_avatar"`
	Type             string `gorm:"type:varchar(32);default:'dm';index" json:"type"`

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
	GroupProfileMessageThreshold   int   `gorm:"not null;default:100" json:"group_profile_message_threshold"`
	PrivateProfileEnabled          bool  `gorm:"not null;default:false" json:"private_profile_enabled"`
	PrivateProfileMessageThreshold int   `gorm:"not null;default:1" json:"private_profile_message_threshold"`

	OwnerUserIDs JSONStrings `gorm:"type:jsonb" json:"owner_user_ids"`
	DataScope    string      `gorm:"type:jsonb" json:"data_scope"`

	IdentifyCode   string     `gorm:"type:varchar(128);uniqueIndex:global_uniq_channel_account_identify_code" json:"identify_code"`
	PrevCode       string     `gorm:"type:varchar(128)" json:"prev_code,omitempty"`
	PrevValidUntil *time.Time `json:"prev_valid_until,omitempty"`

	Status int `gorm:"index" json:"status"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ChannelAccount) TableName() string { return "channel_accounts" }
