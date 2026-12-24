package model

import "time"

const (
	AgentQualityModuleReply   = "reply"
	AgentQualityModuleLead    = "lead"
	AgentQualityModuleProfile = "profile"

	AgentQualityPopulationImmutable = "immutable"
	AgentQualityPopulationMutable   = "mutable"

	AgentQualityVerdictPass          = "pass"
	AgentQualityVerdictFail          = "fail"
	AgentQualityVerdictInsufficient  = "insufficient"
	AgentQualityVerdictNotApplicable = "not_applicable"

	AgentQualityMetricStatusPass         = "pass"
	AgentQualityMetricStatusFail         = "fail"
	AgentQualityMetricStatusInsufficient = "insufficient"
	AgentQualityMetricStatusBaseline     = "baseline"
)

type AgentQualitySample struct {
	ID                   uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID             uint        `gorm:"not null;uniqueIndex:uq_quality_sample_object,priority:1;index:idx_quality_sample_list,priority:1" json:"-"`
	WindowKey            string      `gorm:"type:varchar(32);not null;uniqueIndex:uq_quality_sample_object,priority:2;index:idx_quality_sample_list,priority:2" json:"window_key"`
	WindowStart          time.Time   `gorm:"not null" json:"window_start"`
	WindowEnd            time.Time   `gorm:"not null" json:"window_end"`
	Module               string      `gorm:"type:varchar(16);not null;uniqueIndex:uq_quality_sample_object,priority:3;index:idx_quality_sample_list,priority:3;check:quality_sample_module,module IN ('reply','lead','profile')" json:"module"`
	Layer                string      `gorm:"type:varchar(32);not null;uniqueIndex:uq_quality_sample_object,priority:4;index:idx_quality_sample_list,priority:4" json:"layer"`
	ObjectType           string      `gorm:"type:varchar(32);not null;uniqueIndex:uq_quality_sample_object,priority:5" json:"object_type"`
	ObjectID             string      `gorm:"type:varchar(128);not null;uniqueIndex:uq_quality_sample_object,priority:6" json:"object_id"`
	AccountID            uint        `gorm:"not null;index:idx_quality_sample_list,priority:5" json:"account_id"`
	GroupCode            string      `gorm:"type:varchar(64);not null;default:'';index" json:"group_code"`
	IsGroup              bool        `gorm:"not null;default:false" json:"is_group"`
	Scene                string      `gorm:"type:varchar(64);not null;default:''" json:"scene"`
	PolicyVersion        uint        `gorm:"not null;default:0" json:"policy_version"`
	PopulationMode       string      `gorm:"type:varchar(16);not null;default:'immutable';check:quality_sample_population_mode,population_mode IN ('immutable','mutable')" json:"population_mode"`
	PopulationSize       int64       `gorm:"not null;default:0" json:"population_size"`
	SampleSize           int64       `gorm:"not null;default:0" json:"sample_size"`
	InclusionProbability float64     `gorm:"not null;default:0" json:"inclusion_probability"`
	Seed                 string      `gorm:"type:varchar(128);not null;default:''" json:"seed"`
	SampleKey            string      `gorm:"type:varchar(64);not null;default:''" json:"sample_key"`
	Selected             bool        `gorm:"not null;default:false;index:idx_quality_sample_selected,priority:3" json:"selected"`
	Purpose              string      `gorm:"type:varchar(32);not null;default:'weekly'" json:"purpose"`
	Blind                bool        `gorm:"not null;default:false" json:"blind"`
	BlindSeed            string      `gorm:"type:varchar(128);not null;default:''" json:"-"`
	BlindProbability     float64     `gorm:"not null;default:0" json:"blind_probability"`
	AuditAt              time.Time   `gorm:"not null;index:idx_quality_sample_selected,priority:1" json:"audit_at"`
	SampledAt            time.Time   `gorm:"not null" json:"sampled_at"`
	Version              uint        `gorm:"not null;default:1" json:"version"`
	SourceUserID         uint        `gorm:"not null;default:0" json:"source_user_id"`
	EvidenceHubIDs       JSONInts    `gorm:"type:jsonb;not null;default:'[]'" json:"evidence_hub_ids"`
	EvidenceRefs         JSONStrings `gorm:"type:jsonb;not null;default:'[]'" json:"evidence_refs"`
	CreatedAt            time.Time   `gorm:"autoCreateTime;index:idx_quality_sample_selected,priority:2" json:"created_at"`
}

func (AgentQualitySample) TableName() string { return "agent_quality_samples" }

type AgentReviewDimension struct {
	Verdict    string   `json:"verdict"`
	ReasonCode string   `json:"reason_code,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
}

type AgentReviewLeadDemand struct {
	DemandKey          string `json:"demand_key"`
	Valid              bool   `json:"valid"`
	Recognized         bool   `json:"recognized"`
	Formal             bool   `json:"formal"`
	Notified           bool   `json:"notified"`
	EvidenceHubID      uint   `json:"evidence_hub_id,omitempty"`
	FirstEvidenceBatch string `json:"first_evidence_batch,omitempty"`
	FirstEvidenceLayer string `json:"first_evidence_layer,omitempty"`
}

type AgentReviewVerdict struct {
	ID            uint                            `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID      uint                            `gorm:"not null;uniqueIndex:uq_quality_verdict_request,priority:1;uniqueIndex:uq_quality_verdict_revision,priority:1;index:idx_quality_verdict_review,priority:1" json:"-"`
	ReviewID      uint                            `gorm:"not null;uniqueIndex:uq_quality_verdict_revision,priority:2;index:idx_quality_verdict_review,priority:2" json:"review_id"`
	Round         int                             `gorm:"not null;uniqueIndex:uq_quality_verdict_revision,priority:3" json:"round"`
	ReviewerID    uint                            `gorm:"not null;uniqueIndex:uq_quality_verdict_revision,priority:4" json:"reviewer_id"`
	Revision      int                             `gorm:"not null;uniqueIndex:uq_quality_verdict_revision,priority:5" json:"revision"`
	RequestID     string                          `gorm:"type:varchar(128);not null;uniqueIndex:uq_quality_verdict_request,priority:2" json:"request_id"`
	PayloadHash   string                          `gorm:"type:char(64);not null" json:"-"`
	Verdict       string                          `gorm:"type:varchar(24);not null" json:"verdict"`
	ReasonCode    string                          `gorm:"type:varchar(64);not null;default:''" json:"reason_code"`
	Dimensions    map[string]AgentReviewDimension `gorm:"type:jsonb;serializer:json;not null;default:'{}'" json:"dimensions"`
	EvidenceRefs  JSONStrings                     `gorm:"type:jsonb;not null;default:'[]'" json:"evidence_refs"`
	LeadDemands   []AgentReviewLeadDemand         `gorm:"type:jsonb;serializer:json;not null;default:'[]'" json:"lead_items"`
	SampleVersion uint                            `gorm:"not null" json:"sample_version"`
	CreatedAt     time.Time                       `gorm:"autoCreateTime" json:"created_at"`
}

func (AgentReviewVerdict) TableName() string { return "agent_review_verdicts" }

type AgentQualitySampleCandidate struct {
	ObjectType     string
	ObjectID       string
	Module         string
	Layer          string
	AccountID      uint
	GroupCode      string
	IsGroup        bool
	Scene          string
	PolicyVersion  uint
	SourceUserID   uint
	EvidenceHubIDs []uint
	EvidenceRefs   []string
	SampleKey      string
}

type AgentQualityReviewedSample struct {
	AgentQualitySample
	Verdicts []AgentReviewVerdict `json:"verdicts"`
}

type AgentQualityTimeliness struct {
	Due     int64 `json:"due"`
	OnTime  int64 `json:"on_time"`
	Late    int64 `json:"late"`
	Pending int64 `json:"pending"`
	Unknown int64 `json:"unknown"`
	NotDue  int64 `json:"not_due"`
}

type AgentQualityMetricsSnapshot struct {
	AsOf                 time.Time                         `json:"as_of"`
	ReplyDecisions       int64                             `json:"reply_decisions"`
	ReplyAnswered        int64                             `json:"reply_answered"`
	ReplySilent          int64                             `json:"reply_silent"`
	ReplyDispatchTotal   int64                             `json:"reply_dispatch_total"`
	ReplyConfirmed       int64                             `json:"reply_confirmed"`
	ReplyDispatchPending int64                             `json:"reply_dispatch_pending"`
	ReplyDispatchUnknown int64                             `json:"reply_dispatch_unknown"`
	Timeliness           map[string]AgentQualityTimeliness `json:"timeliness"`
	ReviewedSamples      []AgentQualityReviewedSample      `json:"reviewed_samples"`
}

type AgentQualityMetric struct {
	Numerator      float64                     `json:"numerator"`
	Denominator    float64                     `json:"denominator"`
	RatePct        *float64                    `json:"rate_pct"`
	Pending        int64                       `json:"pending"`
	NotDue         int64                       `json:"not_due"`
	Unknown        int64                       `json:"unknown"`
	Status         string                      `json:"status"`
	AsOf           time.Time                   `json:"as_of"`
	TargetPct      *float64                    `json:"target_pct,omitempty"`
	SampleSize     int64                       `json:"sample_size,omitempty"`
	Population     *float64                    `json:"population,omitempty"`
	RawSampleCount *int64                      `json:"raw_sample_count,omitempty"`
	Weight         *float64                    `json:"weight,omitempty"`
	Interval       *AgentQualityMetricInterval `json:"interval,omitempty"`
	Strata         []AgentQualityMetricStratum `json:"strata,omitempty"`
	Reason         string                      `json:"reason,omitempty"`
}

type AgentQualityMetricInterval struct {
	LowerPct float64 `json:"lower_pct"`
	UpperPct float64 `json:"upper_pct"`
}

type AgentQualityMetricStratum struct {
	Layer            string  `json:"layer"`
	PopulationSize   int64   `json:"population_size"`
	SampleSize       int64   `json:"sample_size"`
	Weight           float64 `json:"weight"`
	FullCheck        bool    `json:"full_check"`
	Reviewed         int64   `json:"reviewed"`
	RawDemands       int64   `json:"raw_demands"`
	EstimatedDemands float64 `json:"estimated_demands"`
}
