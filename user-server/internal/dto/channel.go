package dto

import "time"

// ChannelOption 渠道下拉项（所有内部渠道选择统一走本结构）。
type ChannelOption struct {
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
	Remark  string `json:"remark"`
}

// ChannelGroupOption 分组下拉项。
type ChannelGroupOption struct {
	ID           uint           `json:"id"`
	GroupCode    string         `json:"group_code"`
	Name         string         `json:"name"`
	Direction    string         `json:"direction"`
	OutboundPath string         `json:"outbound_path"`
	MineMode     string         `json:"mine_mode"`
	Transports   []string       `json:"transports"`
	Capabilities map[string]any `json:"capabilities"`
	Experimental bool           `json:"experimental"`
	Enabled      bool           `json:"enabled"`
	SortOrder    int            `json:"sort_order"`
	Remark       string         `json:"remark,omitempty"`
}

// ChannelGroupSave 分组新增/编辑入参。
type ChannelGroupSave struct {
	GroupCode    string         `json:"group_code" binding:"required"`
	Name         string         `json:"name" binding:"required"`
	Direction    string         `json:"direction"`
	OutboundPath string         `json:"outbound_path"`
	MineMode     string         `json:"mine_mode"`
	Transports   []string       `json:"transports"`
	Capabilities map[string]any `json:"capabilities"`
	Experimental *bool          `json:"experimental"`
	Enabled      *bool          `json:"enabled"`
	SortOrder    *int           `json:"sort_order"`
	Remark       string         `json:"remark"`
}

// ChannelAccountOption 渠道账号下拉项（FR-029 唯一出参形态）。
type ChannelAccountOption struct {
	ID               uint     `json:"id"`
	ChannelID        uint     `json:"channel_id"`
	GroupCode        string   `json:"group_code"`
	Name             string   `json:"name"`
	IdentifyCode     string   `json:"identify_code"`
	Type             string   `json:"type"`
	Status           int      `json:"status"`
	SelfIdentifyName string   `json:"self_identify_name"`
	OwnerUserIDs     []string `json:"owner_user_ids"`
	// 两类智能体绑定（FR-024/025）：绑定关系收口在渠道账号，智能体管理里不再绑账号。
	AutoReplyAgentID               *uint `json:"auto_reply_agent_id"`
	LeadMiningAgentID              *uint `json:"lead_mining_agent_id"`
	CustomerProfileAgentID         *uint `json:"customer_profile_agent_id"`
	GroupReplyEnabled              bool  `json:"group_reply_enabled"`
	GroupReplyMessageThreshold     int   `json:"group_reply_message_threshold"`
	GroupLeadEnabled               bool  `json:"group_lead_enabled"`
	GroupLeadMessageThreshold      int   `json:"group_lead_message_threshold"`
	PrivateReplyEnabled            bool  `json:"private_reply_enabled"`
	PrivateReplyMessageThreshold   int   `json:"private_reply_message_threshold"`
	PrivateLeadEnabled             bool  `json:"private_lead_enabled"`
	PrivateLeadMessageThreshold    int   `json:"private_lead_message_threshold"`
	GroupProfileEnabled            bool  `json:"group_profile_enabled"`
	GroupProfileMessageThreshold   int   `json:"group_profile_message_threshold"`
	PrivateProfileEnabled          bool  `json:"private_profile_enabled"`
	PrivateProfileMessageThreshold int   `json:"private_profile_message_threshold"`
}

// ChannelAccountDetail 渠道账号完整出参（管理面编辑回填用，FR-024/027）。
// 比 ChannelAccountOption 多带 remark / owner_user_ids / data_scope / 时间戳。
type ChannelAccountDetail struct {
	ID                             uint     `json:"id"`
	ChannelID                      uint     `json:"channel_id"`
	GroupCode                      string   `json:"group_code"`
	Name                           string   `json:"name"`
	Remark                         string   `json:"remark"`
	SelfIdentifyName               string   `json:"self_identify_name"`
	Type                           string   `json:"type"`
	AutoReplyAgentID               *uint    `json:"auto_reply_agent_id"`
	LeadMiningAgentID              *uint    `json:"lead_mining_agent_id"`
	CustomerProfileAgentID         *uint    `json:"customer_profile_agent_id"`
	GroupReplyEnabled              bool     `json:"group_reply_enabled"`
	GroupReplyMessageThreshold     int      `json:"group_reply_message_threshold"`
	GroupLeadEnabled               bool     `json:"group_lead_enabled"`
	GroupLeadMessageThreshold      int      `json:"group_lead_message_threshold"`
	PrivateReplyEnabled            bool     `json:"private_reply_enabled"`
	PrivateReplyMessageThreshold   int      `json:"private_reply_message_threshold"`
	PrivateLeadEnabled             bool     `json:"private_lead_enabled"`
	PrivateLeadMessageThreshold    int      `json:"private_lead_message_threshold"`
	GroupProfileEnabled            bool     `json:"group_profile_enabled"`
	GroupProfileMessageThreshold   int      `json:"group_profile_message_threshold"`
	PrivateProfileEnabled          bool     `json:"private_profile_enabled"`
	PrivateProfileMessageThreshold int      `json:"private_profile_message_threshold"`
	OwnerUserIDs                   []string `json:"owner_user_ids"`
	DataScope                      string   `json:"data_scope"`
	IdentifyCode                   string   `json:"identify_code"`
	Status                         int      `json:"status"`
	CreatedAt                      string   `json:"created_at,omitempty"`
	UpdatedAt                      string   `json:"updated_at,omitempty"`
}

// ChannelIdentifyCodeView 识别码出参（明文仅管理面返回，解析侧只按 code 查）。
//
// 账号级语义：AccountID/AccountName 标识这枚码归属的渠道账号；存量渠道级码
// 没有账号归属（AccountID=0），仅作历史兼容展示，管理面不可再重置。
type ChannelIdentifyCodeView struct {
	ID          uint       `json:"id"`
	ChannelID   uint       `json:"channel_id"`
	GroupCode   string     `json:"group_code"`
	AccountID   uint       `json:"account_id"`
	AccountName string     `json:"account_name,omitempty"`
	Code        string     `json:"code"`
	Version     int        `json:"version"`
	ResetAt     *time.Time `json:"reset_at,omitempty"`
}

// ChannelSave 渠道新增/编辑入参。
type ChannelSave struct {
	Name    string `json:"name" binding:"required"`
	Code    string `json:"code" binding:"required"`
	Type    string `json:"type"`
	Enabled *bool  `json:"enabled"`
	Remark  string `json:"remark"`
}

// ChannelAccountSave 渠道账号新增/编辑入参（两类智能体绑定收口在此）。
type ChannelAccountSave struct {
	ChannelID                      uint     `json:"channel_id"`
	GroupCode                      string   `json:"group_code"`
	Name                           string   `json:"name" binding:"required"`
	Remark                         string   `json:"remark"`
	SelfIdentifyName               string   `json:"self_identify_name"`
	Type                           string   `json:"type"`
	AutoReplyAgentID               *uint    `json:"auto_reply_agent_id"`
	LeadMiningAgentID              *uint    `json:"lead_mining_agent_id"`
	CustomerProfileAgentID         *uint    `json:"customer_profile_agent_id"`
	OwnerUserIDs                   []string `json:"owner_user_ids"`
	DataScope                      string   `json:"data_scope"`
	Status                         *int     `json:"status"`
	GroupReplyEnabled              *bool    `json:"group_reply_enabled"`
	GroupReplyMessageThreshold     *int     `json:"group_reply_message_threshold"`
	GroupLeadEnabled               *bool    `json:"group_lead_enabled"`
	GroupLeadMessageThreshold      *int     `json:"group_lead_message_threshold"`
	PrivateReplyEnabled            *bool    `json:"private_reply_enabled"`
	PrivateReplyMessageThreshold   *int     `json:"private_reply_message_threshold"`
	PrivateLeadEnabled             *bool    `json:"private_lead_enabled"`
	PrivateLeadMessageThreshold    *int     `json:"private_lead_message_threshold"`
	GroupProfileEnabled            *bool    `json:"group_profile_enabled"`
	GroupProfileMessageThreshold   *int     `json:"group_profile_message_threshold"`
	PrivateProfileEnabled          *bool    `json:"private_profile_enabled"`
	PrivateProfileMessageThreshold *int     `json:"private_profile_message_threshold"`
}

// ChannelListQuery 渠道列表查询条件（Controller 入参，Service 负责映射为仓储选项）。
type ChannelListQuery struct {
	Keyword string
	Enabled *bool
	Limit   int
	Offset  int
}

// ChannelAccountListQuery 渠道账号列表/下拉查询条件。
type ChannelAccountListQuery struct {
	ChannelID uint
	GroupCode string
	Status    *int
	Keyword   string
	IDs       []uint
	Limit     int
	Offset    int
}

type ChannelEditionView struct {
	VersionType string `json:"version_type"`
	Source      string `json:"source"`
}

// ChannelEditionStatus 版本类型三态回显：生效值、本地设置、平台心跳下发值。
// 运营需要同时看到「本地是否设过」与「平台下发的是什么」，才能判断该保存还是该重置。
type ChannelEditionStatus struct {
	Effective          string   `json:"effective"`
	Source             string   `json:"source"`
	Local              string   `json:"local"`
	HasLocal           bool     `json:"has_local"`
	Heartbeat          string   `json:"heartbeat"`
	HeartbeatConfirmed bool     `json:"heartbeat_confirmed"`
	Options            []string `json:"options"`
}

type ChannelEditionSave struct {
	VersionType string `json:"version_type" binding:"required"`
}
