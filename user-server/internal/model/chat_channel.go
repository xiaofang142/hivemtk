package model

import "time"

// ChatChannelStatus 渠道状态
type ChatChannelStatus string

const (
	ChatChannelStatusActive   ChatChannelStatus = "active"
	ChatChannelStatusDisabled ChatChannelStatus = "disabled"
)

// ChatChannel 客服 Web Widget 渠道（多通道设计）
//
// 设计理念：
//   - 单部署实例可服务多个外部网站（多 channel）
//   - 每个 channel 对应一个 app_key + 一组白名单 origin
//   - channel 可绑定默认 RAG 产品（智能体）
//   - 私域部署：所有 channel 归属本实例，无 merchant_id
//
// 唯一性契约（S078 / F-S078-01）：channel_id 与 app_key 都只在**租户内**唯一，
// 即 (tenant_id, channel_id) / (tenant_id, app_key)。`default`、`{platform}_card`
// 是每租户自动创建的固定键，全局唯一会让第二个租户永远建不出自己的渠道，且公开
// 访客链在系统作用域按业务键反查时只能命中「先建的那一个租户」——跨租户串号。
// 索引名与历史单列唯一索引保持一致（tenancyidx.Normalize 也是原位重建，不改名），
// 存量库由 v3.121.0 迁移收口。
type ChatChannel struct {
	TenantID uint `gorm:"not null;default:1;index;uniqueIndex:idx_chat_channels_channel_id,priority:1;uniqueIndex:idx_chat_channels_app_key,priority:1" json:"tenant_id"`

	ID          uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	ChannelID   string `gorm:"type:varchar(50);uniqueIndex:idx_chat_channels_channel_id,priority:2;not null" json:"channel_id"`
	ChannelName string `gorm:"type:varchar(100);not null" json:"channel_name"`
	AppKey      string `gorm:"type:varchar(64);uniqueIndex:idx_chat_channels_app_key,priority:2;not null" json:"app_key"`
	// LinkedAccountID 指向 channel_accounts.id —— web_embed 的**身份**在那边。
	//
	// 职责分离（R2 迁移后）：
	//   channel_accounts  = 身份与运营归属（识别码、负责人、AI 绑定、数据范围）
	//   chat_channels     = widget 展示配置（外观、欢迎语、域名白名单、阈值）
	//
	// 为什么不合并两张表：一张行同时装「身份」和「展示配置」会让渠道账号管理页
	// 与客服工作台的渠道设置页互相耦合，改欢迎语要动身份表、轮换识别码要动配置表。
	LinkedAccountID     *uint             `gorm:"index" json:"linked_account_id,omitempty"`
	AppSecretHash       string            `gorm:"type:varchar(128);not null" json:"-"`
	AllowedOrigins      string            `gorm:"type:text" json:"allowed_origins"`
	DefaultRAGProductID uint              `gorm:"index" json:"default_rag_product_id"`
	WelcomeMessage      string            `gorm:"type:text" json:"welcome_message"`
	WidgetColor         string            `gorm:"type:varchar(20);default:'#1989fa'" json:"widget_color"`
	WidgetPosition      string            `gorm:"type:varchar(20);default:'bottom-right'" json:"widget_position"`
	WidgetTitle         string            `gorm:"type:varchar(100);default:'在线客服'" json:"widget_title"`
	Status              ChatChannelStatus `gorm:"type:varchar(20);default:'active'" json:"status"`
	VisitorCount        int64             `gorm:"default:0" json:"visitor_count"`
	SessionCount        int64             `gorm:"default:0" json:"session_count"`
	AutoAssign          bool              `gorm:"default:true" json:"auto_assign"`
	ConfidenceThreshold float64           `gorm:"type:decimal(4,2);default:0.70" json:"confidence_threshold"`
	TargetLanguage      string            `gorm:"type:varchar(8);default:''" json:"target_language"`
	CreatedBy           uint              `json:"created_by"`
	CreatedAt           time.Time         `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time         `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 表名
func (ChatChannel) TableName() string {
	return "chat_channels"
}
