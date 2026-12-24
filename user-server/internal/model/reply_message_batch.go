package model

import "time"

type ReplyMessageScope struct {
	ScopeID            string    `gorm:"primaryKey;type:varchar(64)" json:"scope_id"`
	TenantID           uint      `gorm:"not null;index:idx_reply_scope_tenant,priority:1" json:"tenant_id"`
	CanonicalAccountID uint      `gorm:"not null;index:idx_reply_scope_tenant,priority:2" json:"canonical_account_id"`
	Platform           string    `gorm:"type:varchar(32);not null" json:"platform"`
	GroupCode          string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	Namespace          string    `gorm:"type:varchar(16);not null" json:"namespace"`
	AccountID          string    `gorm:"type:varchar(100);not null" json:"account_id"`
	IsGroup            bool      `gorm:"not null" json:"is_group"`
	ConversationID     string    `gorm:"type:varchar(512);not null" json:"conversation_id"`
	ActiveBatchID      string    `gorm:"type:varchar(32);not null;default:''" json:"active_batch_id"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ReplyMessageScope) TableName() string { return "reply_message_scopes" }

type ReplyMessageReceipt struct {
	TenantID  uint      `gorm:"primaryKey;autoIncrement:false;index:idx_reply_receipt_scope_state,priority:1" json:"tenant_id"`
	HubID     int64     `gorm:"primaryKey;autoIncrement:false" json:"hub_id"`
	ScopeID   string    `gorm:"type:varchar(64);not null;index:idx_reply_receipt_scope_state,priority:2" json:"scope_id"`
	State     string    `gorm:"type:varchar(16);not null;index:idx_reply_receipt_scope_state,priority:3" json:"state"`
	BatchID   string    `gorm:"type:varchar(32);not null;default:'';index:idx_reply_receipt_batch" json:"batch_id"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (ReplyMessageReceipt) TableName() string { return "reply_message_receipts" }

type ReplyMessageBatch struct {
	BatchID    string      `gorm:"primaryKey;type:varchar(32)" json:"batch_id"`
	TenantID   uint        `gorm:"not null;index:idx_reply_batch_scope_status,priority:1" json:"tenant_id"`
	ScopeID    string      `gorm:"type:varchar(64);not null;index:idx_reply_batch_scope_status,priority:2" json:"scope_id"`
	Status     string      `gorm:"type:varchar(32);not null;index:idx_reply_batch_scope_status,priority:3" json:"status"`
	LeaseToken string      `gorm:"type:varchar(32);not null" json:"lease_token"`
	LeaseUntil time.Time   `gorm:"not null" json:"lease_until"`
	MessageIDs JSONStrings `gorm:"type:jsonb;not null;default:'[]'" json:"message_ids"`
	ConsumedAt int64       `gorm:"not null;default:0" json:"consumed_at"`
	CreatedAt  time.Time   `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt  time.Time   `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ReplyMessageBatch) TableName() string { return "reply_message_batches" }
