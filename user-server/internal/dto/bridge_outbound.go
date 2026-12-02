package dto

import "time"

const BridgeOutboundProtocol = 4

type BridgeOutboundClaim struct {
	TenantID       uint      `json:"tenant_id"`
	Platform       string    `json:"platform"`
	AccountID      string    `json:"account_id"`
	MsgID          string    `json:"msg_id"`
	ConversationID string    `json:"conversation_id"`
	ClaimedAt      time.Time `json:"claimed_at"`
	PushAttempts   int       `json:"push_attempts"`
}

type BridgeOutboundCommitRequest struct {
	V int `json:"v"`
	BridgeOutboundClaim
}

type BridgeOutboundCommitResponse struct {
	Granted bool `json:"granted"`
}

type BridgeOutboundAckItem struct {
	BridgeOutboundClaim
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}
