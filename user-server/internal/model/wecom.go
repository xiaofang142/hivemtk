package model

import (
	"time"
)

// WeComAccount 企业微信账号
type WeComAccount struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID             uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	CorpID         string     `gorm:"type:varchar(100);not null" json:"corp_id"`
	CorpSecret     string     `gorm:"type:varchar(200);not null" json:"corp_secret"`
	AgentID        int        `json:"agent_id"`
	AgentSecret    string     `gorm:"type:varchar(200)" json:"agent_secret"`
	AccessToken    string     `gorm:"type:text" json:"access_token"`
	TokenExpires   time.Time  `json:"token_expires"`
	Status         int        `gorm:"default:1" json:"status"`
	LoginState     string     `gorm:"type:varchar(20);default:'offline'" json:"login_state"`
	FriendCount    int        `gorm:"default:0" json:"friend_count"`
	GroupCount     int        `gorm:"default:0" json:"group_count"`
	DailyMsgQuota  int        `gorm:"default:500" json:"daily_msg_quota"`
	DailyMsgUsed   int        `gorm:"default:0" json:"daily_msg_used"`
	QuotaResetAt   *time.Time `json:"quota_reset_at"`
	RiskLevel      string     `gorm:"type:varchar(20);default:'normal'" json:"risk_level"`
	RiskMessage    string     `gorm:"type:text" json:"risk_message"`
	Weight         int        `gorm:"default:100" json:"weight"`
	LastSyncAt     *time.Time `json:"last_sync_at"`
	LastActiveAt   *time.Time `json:"last_active_at"`
	LastErrorAt    *time.Time `json:"last_error_at"`
	LastErrorMsg   string     `gorm:"type:text" json:"last_error_msg"`
	TotalSent      int64      `gorm:"default:0" json:"total_sent"`
	TotalReceived  int64      `gorm:"default:0" json:"total_received"`
	ErrorCount     int        `gorm:"default:0" json:"error_count"`
	CallbackToken  string     `gorm:"type:varchar(100)" json:"callback_token"`
	EncodingAESKey string     `gorm:"type:varchar(200)" json:"encoding_aes_key"`
	WebhookEnabled bool       `gorm:"default:false" json:"webhook_enabled"`
	WebhookPath    string     `gorm:"type:varchar(512)" json:"webhook_path"`
	AIAgentEnabled bool       `gorm:"default:false" json:"ai_agent_enabled"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 指定表名
func (WeComAccount) TableName() string {
	return "wecom_accounts"
}
