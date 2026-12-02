package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"
)

type JSONPayload map[string]any

func (j JSONPayload) Value() (driver.Value, error) {
	if j == nil {
		return "{}", nil
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (j *JSONPayload) Scan(v any) error {
	if v == nil {
		*j = JSONPayload{}
		return nil
	}
	var data []byte
	switch t := v.(type) {
	case string:
		data = []byte(t)
	case []byte:
		data = t
	default:
		*j = JSONPayload{}
		return nil
	}
	if len(data) == 0 {
		*j = JSONPayload{}
		return nil
	}
	return json.Unmarshal(data, j)
}

var _ driver.Valuer = (JSONPayload)(nil)

type LeadMiningHit struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID                 int64       `gorm:"primaryKey;autoIncrement" json:"id"`
	JudgementID        string      `gorm:"column:judgement_id;type:varchar(32);not null;index" json:"judgement_id"`
	Type               string      `gorm:"column:type;type:varchar(16);not null;index" json:"type"`
	Payload            JSONPayload `gorm:"column:payload;type:jsonb;default:'{}'" json:"payload"`
	EvidenceMessageIDs JSONStrings `gorm:"column:evidence_message_ids;type:jsonb;default:'[]'" json:"evidence_message_ids"`
	Complete           bool        `gorm:"column:complete;not null;default:false" json:"complete"`
	Degraded           bool        `gorm:"column:degraded;not null;default:false" json:"degraded"`
	Reason             string      `gorm:"column:reason;type:text;default:''" json:"reason"`
	CreatedAt          time.Time   `gorm:"autoCreateTime" json:"created_at"`
}

func (LeadMiningHit) TableName() string { return "lead_mining_hits" }
