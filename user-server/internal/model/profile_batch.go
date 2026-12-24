package model

import "time"

const (
	ProfileBatchStatusProcessing = "processing"
	ProfileBatchStatusRetry      = "retry"
	ProfileBatchStatusCompleted  = "completed"

	ProfileBatchMemberPending   = "pending"
	ProfileBatchMemberValidated = "validated"
	ProfileBatchMemberReview    = "review"
	ProfileBatchMemberCommitted = "committed"
)

type ProfileBatch struct {
	TenantID       uint       `gorm:"not null;index:idx_profile_batch_due,priority:1;index:idx_profile_batch_group,priority:1"`
	ID             uint       `gorm:"primaryKey;autoIncrement"`
	Status         string     `gorm:"type:varchar(16);not null;default:'processing';index:idx_profile_batch_due,priority:2"`
	ClaimToken     string     `gorm:"type:varchar(64);not null;default:''"`
	Generation     uint       `gorm:"not null;default:0"`
	LeaseUntil     *time.Time `gorm:"index:idx_profile_batch_due,priority:4"`
	NextAttemptAt  time.Time  `gorm:"not null;index:idx_profile_batch_due,priority:3"`
	SubjectKey     string     `gorm:"type:varchar(64);not null;default:'';index:idx_profile_batch_active_subject,priority:2"`
	Platform       string     `gorm:"type:varchar(30);not null;default:'';index:idx_profile_batch_group,priority:2"`
	GroupCode      string     `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	AccountRef     string     `gorm:"type:varchar(100);not null;default:'';index:idx_profile_batch_group,priority:3"`
	IsGroup        bool       `gorm:"not null;default:false;index:idx_profile_batch_group,priority:4"`
	GroupID        string     `gorm:"type:varchar(100);not null;default:'';index:idx_profile_batch_group,priority:5"`
	ConversationID string     `gorm:"type:varchar(100);not null;default:'';index:idx_profile_batch_group,priority:6"`
	SenderID       string     `gorm:"type:varchar(100);not null;default:''"`
	Partition      string     `gorm:"type:varchar(16);not null;default:'fresh'"`
	PolicyVersion  uint       `gorm:"not null;default:0"`
	FirstHubID     uint       `gorm:"not null;default:0"`
	WindowStart    time.Time  `gorm:"not null"`
	WindowEnd      time.Time  `gorm:"not null"`
	MemberCount    int        `gorm:"not null;default:0"`
	CreatedAt      time.Time  `gorm:"autoCreateTime"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime"`
	CompletedAt    *time.Time
}

func (ProfileBatch) TableName() string { return "profile_batches" }

type ProfileBatchMember struct {
	TenantID      uint   `gorm:"not null;uniqueIndex:uq_profile_batch_member,priority:1;index:idx_profile_batch_member_hub,priority:1"`
	ID            uint   `gorm:"primaryKey;autoIncrement"`
	BatchID       uint   `gorm:"not null;uniqueIndex:uq_profile_batch_member,priority:2;index:idx_profile_batch_member_hub,priority:2"`
	TaskID        uint64 `gorm:"not null"`
	HubID         uint   `gorm:"not null;uniqueIndex:uq_profile_batch_member,priority:3;index:idx_profile_batch_member_hub,priority:3"`
	Position      int    `gorm:"not null;default:0"`
	State         string `gorm:"type:varchar(16);not null;default:'pending'"`
	ResultCode    string `gorm:"type:varchar(32);not null;default:''"`
	EffectStatus  string `gorm:"type:varchar(16);not null;default:''"`
	ResultJSON    string `gorm:"type:text;not null;default:''"`
	InputDigest   string `gorm:"type:varchar(64);not null;default:''"`
	Attempts      int    `gorm:"not null;default:0"`
	NextAttemptAt *time.Time
	LastError     string `gorm:"type:text;not null;default:''"`
	ProcessedAt   *time.Time
	CreatedAt     time.Time `gorm:"autoCreateTime"`
	UpdatedAt     time.Time `gorm:"autoUpdateTime"`
}

func (ProfileBatchMember) TableName() string { return "profile_batch_members" }

type ProfileBatchClaim struct {
	Batch   *ProfileBatch
	Members []ProfileBatchMember
	Tasks   []CustomerProfileTask
}

type ProfileBatchLimits struct {
	Total    int
	PerGroup int
}

type ProfileBatchTagItem struct {
	Name           string  `json:"name"`
	Category       string  `json:"category"`
	Confidence     float64 `json:"confidence"`
	EvidenceHubIDs []uint  `json:"evidence_hub_ids"`
}

type ProfileBatchMemberResult struct {
	Outcome             string                `json:"outcome"`
	ResultCode          string                `json:"result_code"`
	EffectStatus        string                `json:"effect_status"`
	Items               []ProfileBatchTagItem `json:"items"`
	EvidenceHashes      map[string]string     `json:"evidence_hashes"`
	VocabularyVersion   uint                  `json:"vocabulary_version"`
	InputDigest         string                `json:"input_digest"`
	RequestedModel      string                `json:"requested_model"`
	Model               string                `json:"model"`
	ModelFallbackReason string                `json:"model_fallback_reason"`
}
