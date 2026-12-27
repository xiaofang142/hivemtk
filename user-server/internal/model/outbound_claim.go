package model

import "time"

const OutboundStatusCommitting = "committing"

type OutboundClaim struct {
	TenantID       uint      `json:"tenant_id"`
	GroupCode      string    `json:"group_code"`
	AccountID      string    `json:"account_id"`
	MsgID          string    `json:"msg_id"`
	ConversationID string    `json:"conversation_id"`
	ClaimedAt      time.Time `json:"claimed_at"`
	PushAttempts   int       `json:"push_attempts"`
}
