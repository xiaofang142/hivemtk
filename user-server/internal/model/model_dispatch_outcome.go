package model

import "time"

type ModelDispatchOutcome struct {
	ID                  uint64    `gorm:"primaryKey"`
	TenantID            uint      `gorm:"not null;uniqueIndex:uq_model_dispatch_request,priority:1;index:idx_model_dispatch_target,priority:1;index:idx_model_dispatch_binding,priority:1"`
	RequestID           string    `gorm:"size:128;not null;uniqueIndex:uq_model_dispatch_request,priority:2"`
	AccountID           uint      `gorm:"not null;index:idx_model_dispatch_binding,priority:2"`
	AgentID             uint      `gorm:"not null;index:idx_model_dispatch_binding,priority:3"`
	Module              string    `gorm:"size:16;not null;index:idx_model_dispatch_target,priority:2;index:idx_model_dispatch_binding,priority:4"`
	TaskID              string    `gorm:"not null"`
	Stage               string    `gorm:"not null"`
	PolicyVersion       uint64    `gorm:"not null"`
	RequestedModel      string    `gorm:"not null;index:idx_model_dispatch_target,priority:3"`
	StartedAt           time.Time `gorm:"not null;index:idx_model_dispatch_target,priority:4;index:idx_model_dispatch_binding,priority:5"`
	FinishedAt          *time.Time
	DurationMS          int64
	ActualModel         string
	SelectionReason     string
	ModelFallbackReason string
	Failure             string
	IsFallback          bool
	Overridden          bool
	NoResponse          bool
	StructureValid      bool
	RequestedSuccess    bool
	Effective           bool
	AttemptCount        int
	Cost                float64
	EvidenceJSON        string `gorm:"type:text;not null;default:''"`
}

type ModelDispatchAttempt struct {
	ID         uint64    `gorm:"primaryKey"`
	TenantID   uint      `gorm:"not null;uniqueIndex:uq_model_dispatch_attempt,priority:1"`
	RequestID  string    `gorm:"size:128;not null;uniqueIndex:uq_model_dispatch_attempt,priority:2"`
	Sequence   int       `gorm:"not null;uniqueIndex:uq_model_dispatch_attempt,priority:3"`
	StartedAt  time.Time `gorm:"not null"`
	DurationMS int64
	Provider   string
	Model      string
	Failure    string
	IsFallback bool
	Overridden bool
	Cost       float64
}
