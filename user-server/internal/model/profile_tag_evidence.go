package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"
)

type JSONInts []uint

func (j JSONInts) Value() (driver.Value, error) {
	if j == nil {
		return "[]", nil
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (j *JSONInts) Scan(value any) error {
	if value == nil {
		*j = JSONInts{}
		return nil
	}
	var data []byte
	switch typed := value.(type) {
	case string:
		data = []byte(typed)
	case []byte:
		data = typed
	default:
		*j = JSONInts{}
		return nil
	}
	if len(data) == 0 {
		*j = JSONInts{}
		return nil
	}
	return json.Unmarshal(data, j)
}

type ProfileEvidencePolicy struct {
	ID                 uint       `gorm:"primaryKey"`
	TenantID           uint       `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current"`
	Platform           string     `gorm:"not null"`
	GroupCode          string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID          uint       `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current"`
	Module             string     `gorm:"not null;uniqueIndex:uq_quality_version;uniqueIndex:uq_quality_current,where:is_current"`
	AgentID            uint       `gorm:"not null"`
	Version            uint       `gorm:"not null;uniqueIndex:uq_quality_version"`
	Mode               string     `gorm:"not null"`
	IsCurrent          bool       `gorm:"not null"`
	MinScore           int        `gorm:"not null"`
	ValiditySeconds    int        `gorm:"not null"`
	BatchWindowSeconds int        `gorm:"not null"`
	AllowFallback      bool       `gorm:"not null"`
	CutoverAt          *time.Time `gorm:"column:cutover_at"`
	MaxHubID           uint       `gorm:"not null"`
	ChangedBy          uint       `gorm:"not null"`
	CreatedAt          time.Time  `gorm:"not null"`
}

func (ProfileEvidencePolicy) TableName() string { return "agent_quality_policies" }

type ProfileTagReceipt struct {
	ID               uint      `gorm:"primaryKey"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:1"`
	HubID            uint      `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:5"`
	Module           string    `gorm:"not null;uniqueIndex:uq_quality_hub;index:idx_quality_account_received,priority:3"`
	AccountID        uint      `gorm:"not null;index:idx_quality_account_received,priority:2"`
	Platform         string    `gorm:"not null"`
	GroupCode        string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	IsGroup          bool      `gorm:"not null"`
	AgentID          uint      `gorm:"not null"`
	PolicyVersion    uint      `gorm:"not null;default:0"`
	Mode             string    `gorm:"not null"`
	Eligibility      string    `gorm:"type:varchar(16);not null;default:'unknown'"`
	Reason           string    `gorm:"not null"`
	InitialPartition string    `gorm:"not null"`
	Partition        string    `gorm:"type:varchar(16);not null;default:'history'"`
	ReceivedAt       time.Time `gorm:"not null"`
	ResultCode       string    `gorm:"type:varchar(32);not null;default:''"`
	BatchID          *uint
	FirstCompletedAt *time.Time `json:"first_completed_at,omitempty"`
	EffectStatus     string     `gorm:"type:varchar(16);not null;default:'none'"`
	CreatedAt        time.Time  `gorm:"not null"`
}

func (ProfileTagReceipt) TableName() string { return "agent_quality_receipts" }

type ProfileTagEvidence struct {
	TenantID       uint      `gorm:"not null;uniqueIndex:idx_profile_tag_evidence_source,priority:1" json:"tenant_id"`
	ID             uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID     string    `gorm:"type:varchar(128);index;not null;uniqueIndex:idx_profile_tag_evidence_source,priority:2" json:"customer_id"`
	AssignmentID   string    `gorm:"type:varchar(36);index" json:"assignment_id"`
	Tag            string    `gorm:"type:varchar(100);not null;uniqueIndex:idx_profile_tag_evidence_source,priority:3" json:"tag"`
	Platform       string    `gorm:"type:varchar(30);not null" json:"platform"`
	GroupCode      string    `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID      uint      `gorm:"not null" json:"account_id"`
	AgentID        uint      `gorm:"not null" json:"agent_id"`
	ConversationID string    `gorm:"type:varchar(100);not null" json:"conversation_id"`
	TriggerHubID   uint      `gorm:"not null;index;uniqueIndex:idx_profile_tag_evidence_source,priority:4" json:"trigger_hub_id"`
	EvidenceHubID  uint      `gorm:"not null;uniqueIndex:idx_profile_tag_evidence_source,priority:5" json:"evidence_hub_id"`
	PolicyVersion  uint      `gorm:"not null" json:"policy_version"`
	EvidenceSHA256 string    `gorm:"type:char(64);not null" json:"evidence_sha256"`
	ProcessedAt    time.Time `gorm:"not null" json:"processed_at"`
}

func (ProfileTagEvidence) TableName() string { return "profile_tag_evidence" }

type ProfileTagSuggestion struct {
	TenantID            uint       `gorm:"not null;uniqueIndex:idx_profile_tag_suggestion_request,priority:1;index:idx_profile_tag_suggestion_scope,priority:1" json:"tenant_id"`
	ID                  uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	RequestID           string     `gorm:"type:varchar(100);not null;uniqueIndex:idx_profile_tag_suggestion_request" json:"request_id"`
	CustomerID          string     `gorm:"type:varchar(128);index" json:"customer_id"`
	Platform            string     `gorm:"type:varchar(30);not null;index:idx_profile_tag_suggestion_scope,priority:2" json:"platform"`
	GroupCode           string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID           uint       `gorm:"not null;index:idx_profile_tag_suggestion_scope,priority:3" json:"account_id"`
	AgentID             uint       `gorm:"not null" json:"agent_id"`
	ConversationID      string     `gorm:"type:varchar(100);not null" json:"conversation_id"`
	TriggerHubID        uint       `gorm:"not null;index" json:"trigger_hub_id"`
	Name                string     `gorm:"type:varchar(100);not null" json:"name"`
	Category            string     `gorm:"type:varchar(32);not null" json:"category"`
	Confidence          float64    `gorm:"not null" json:"confidence"`
	EvidenceHubIDs      JSONInts   `gorm:"type:jsonb;not null" json:"evidence_hub_ids"`
	EvidenceHashes      JSONMap    `gorm:"type:jsonb;not null" json:"-"`
	PolicyVersion       uint       `gorm:"not null" json:"policy_version"`
	Status              string     `gorm:"type:varchar(20);not null;default:'pending';index" json:"status"`
	Decision            string     `gorm:"type:varchar(20)" json:"decision,omitempty"`
	DecisionRequestID   string     `gorm:"type:varchar(100)" json:"decision_request_id,omitempty"`
	DecisionPayloadHash string     `gorm:"type:char(64)" json:"-"`
	CanonicalTag        string     `gorm:"type:varchar(100)" json:"canonical_tag,omitempty"`
	VocabularyVersion   uint       `gorm:"not null;default:0" json:"vocabulary_version"`
	DecidedBy           uint       `json:"decided_by,omitempty"`
	DecidedAt           *time.Time `json:"decided_at,omitempty"`
	CreatedAt           time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (ProfileTagSuggestion) TableName() string { return "profile_tag_suggestions" }

type ProfileTagVocabulary struct {
	TenantID  uint        `gorm:"not null;uniqueIndex:idx_profile_tag_vocabulary_word,priority:1" json:"tenant_id"`
	ID        uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	Platform  string      `gorm:"type:varchar(30);not null;uniqueIndex:idx_profile_tag_vocabulary_word,priority:2" json:"platform"`
	GroupCode string      `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountID uint        `gorm:"not null;uniqueIndex:idx_profile_tag_vocabulary_word,priority:3" json:"account_id"`
	Version   uint        `gorm:"not null;uniqueIndex:idx_profile_tag_vocabulary_word,priority:4" json:"version"`
	Name      string      `gorm:"type:varchar(100);not null;uniqueIndex:idx_profile_tag_vocabulary_word,priority:5" json:"name"`
	Category  string      `gorm:"type:varchar(32);not null" json:"category"`
	Synonyms  JSONStrings `gorm:"type:jsonb;not null" json:"synonyms"`
	CreatedAt time.Time   `gorm:"autoCreateTime" json:"created_at"`
}

func (ProfileTagVocabulary) TableName() string { return "profile_tag_vocabulary" }
