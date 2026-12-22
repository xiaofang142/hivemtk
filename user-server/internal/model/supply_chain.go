package model

import "time"

const (
	SupplyChainStatusDisabled  = "disabled"
	SupplyChainStatusActive    = "active"
	SupplyChainStatusRevoked   = "revoked"
	SupplyChainStatusPending   = "pending"
	SupplyChainStatusRunning   = "running"
	SupplyChainStatusFailed    = "failed"
	SupplyChainStatusComplete  = "completed"
	SupplyChainRoleBuyer       = "buyer"
	SupplyChainRoleSeller      = "seller"
	SupplyChainDeliveryUnknown = "unknown"
)

type SupplyChainAgent struct {
	ID                      uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID                uint      `gorm:"not null;uniqueIndex:uq_supply_chain_agent_name,priority:1" json:"tenant_id"`
	Name                    string    `gorm:"type:varchar(120);not null;uniqueIndex:uq_supply_chain_agent_name,priority:2" json:"name"`
	Status                  string    `gorm:"type:varchar(16);not null;default:'disabled'" json:"status"`
	Version                 uint      `gorm:"not null;default:1" json:"version"`
	SystemPrompt            string    `gorm:"type:text;not null;default:''" json:"system_prompt"`
	MatchingPrompt          string    `gorm:"type:text;not null;default:''" json:"matching_prompt"`
	Description             string    `gorm:"-" json:"description"`
	ExtractionModel         string    `gorm:"-" json:"extraction_model"`
	MatchingModel           string    `gorm:"-" json:"matching_model"`
	PreserveSystemPrompt    bool      `gorm:"-" json:"-"`
	PreserveMatchingPrompt  bool      `gorm:"-" json:"-"`
	PreserveDescription     bool      `gorm:"-" json:"-"`
	PreserveExtractionModel bool      `gorm:"-" json:"-"`
	PreserveMatchingModel   bool      `gorm:"-" json:"-"`
	CreatedBy               uint      `gorm:"not null;default:0" json:"created_by"`
	CreatedAt               time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt               time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainAgent) TableName() string { return "supply_chain_agents" }

type SupplyChainAccountBinding struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID            uint      `gorm:"not null;uniqueIndex:uq_supply_chain_binding_account,priority:1;index:idx_supply_chain_binding_agent,priority:1" json:"tenant_id"`
	ChannelAccountID    string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_binding_account,priority:2" json:"channel_account_id"`
	AgentID             uint64    `gorm:"not null;index:idx_supply_chain_binding_agent,priority:2" json:"agent_id"`
	AccountGroupID      string    `gorm:"type:varchar(128);not null;default:''" json:"account_group_id"`
	AccountGroupVersion uint      `gorm:"not null;default:0" json:"account_group_version"`
	Enabled             bool      `gorm:"not null;default:false" json:"enabled"`
	Version             uint      `gorm:"not null;default:1" json:"version"`
	AccountName         string    `gorm:"-" json:"account_name"`
	AccountStatus       int       `gorm:"-" json:"account_status"`
	ChannelCode         string    `gorm:"-" json:"channel_code"`
	CreatedAt           time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainAccountBinding) TableName() string { return "supply_chain_account_bindings" }

type SupplyChainMatchScopeAuthorization struct {
	ID                     string     `gorm:"type:varchar(64);primaryKey;uniqueIndex:uq_supply_chain_scope_tenant_version,priority:2" json:"id"`
	TenantID               uint       `gorm:"not null;uniqueIndex:uq_supply_chain_scope_tenant_version,priority:1;index:idx_supply_chain_scope_tenant_status,priority:1;index:idx_supply_chain_scope_tenant_agent,priority:1" json:"tenant_id"`
	AgentID                uint64     `gorm:"not null;default:0;index:idx_supply_chain_scope_tenant_agent,priority:2" json:"agent_id"`
	AgentName              string     `gorm:"-" json:"agent_name,omitempty"`
	GrantedByUserID        uint       `gorm:"not null" json:"granted_by_user_id"`
	GrantedToGroupID       string     `gorm:"type:varchar(128);not null" json:"granted_to_group_id"`
	GroupVersion           uint       `gorm:"not null;default:0" json:"group_version"`
	ExplicitAccountIDsJSON string     `gorm:"type:jsonb;not null;default:'[]'" json:"explicit_account_ids"`
	AccountIDsJSON         string     `gorm:"type:jsonb;not null;default:'[]'" json:"account_ids"`
	Version                uint       `gorm:"not null;default:1;uniqueIndex:uq_supply_chain_scope_tenant_version,priority:3" json:"version"`
	Status                 string     `gorm:"type:varchar(16);not null;default:'disabled';index:idx_supply_chain_scope_tenant_status,priority:2" json:"status"`
	EffectiveAt            *time.Time `json:"effective_at,omitempty"`
	ExpiresAt              *time.Time `json:"expires_at,omitempty"`
	AuditCorrelationID     string     `gorm:"type:varchar(128);not null;default:''" json:"audit_correlation_id"`
	CreatedAt              time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainMatchScopeAuthorization) TableName() string {
	return "supply_chain_match_scope_authorizations"
}

type SupplyChainMatchScopeAuditEvent struct {
	ID                     string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID               uint      `gorm:"not null;index:idx_supply_chain_scope_audit,priority:1" json:"tenant_id"`
	AuthorizationID        string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_scope_audit,priority:2" json:"authorization_id"`
	AgentID                uint64    `gorm:"not null;default:0" json:"agent_id"`
	GroupID                string    `gorm:"type:varchar(128);not null;default:''" json:"group_id"`
	AccountIDsJSON         string    `gorm:"type:jsonb;not null;default:'[]'" json:"account_ids"`
	ExplicitAccountIDsJSON string    `gorm:"type:jsonb;not null;default:'[]'" json:"explicit_account_ids"`
	ActorUserID            uint      `gorm:"not null" json:"actor_user_id"`
	Action                 string    `gorm:"type:varchar(24);not null" json:"action"`
	Reason                 string    `gorm:"type:text;not null;default:''" json:"reason"`
	ScopeVersion           uint      `gorm:"not null;default:1" json:"scope_version"`
	GroupVersion           uint      `gorm:"not null;default:0" json:"group_version"`
	OccurredAt             time.Time `gorm:"not null;autoCreateTime" json:"occurred_at"`
	AuditCorrelationID     string    `gorm:"type:varchar(128);not null;default:''" json:"audit_correlation_id"`
}

func (SupplyChainMatchScopeAuditEvent) TableName() string {
	return "supply_chain_match_scope_audit_events"
}

type SupplyChainItem struct {
	ID                  string     `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID            uint       `gorm:"not null;index:idx_supply_chain_item_scope,priority:1" json:"tenant_id"`
	CustomerID          string     `gorm:"type:varchar(128);not null;index:idx_supply_chain_item_scope,priority:2" json:"customer_id"`
	Role                string     `gorm:"type:varchar(8);not null;check:supply_chain_item_role,role IN ('buyer','seller');index:idx_supply_chain_item_scope,priority:3" json:"role"`
	SourceAccountID     string     `gorm:"type:varchar(128);not null;default:'';index:idx_supply_chain_item_scope,priority:4" json:"source_account_id"`
	PrincipalType       string     `gorm:"type:varchar(24);not null;default:'unknown'" json:"principal_type"`
	Status              string     `gorm:"type:varchar(24);not null;default:'review_required';index:idx_supply_chain_item_scope,priority:5" json:"status"`
	CurrentRevision     uint       `gorm:"not null;default:0" json:"current_revision"`
	SubstantiveRevision uint       `gorm:"not null;default:0" json:"substantive_revision"`
	ValidFrom           *time.Time `json:"valid_from,omitempty"`
	ValidUntil          *time.Time `json:"valid_until,omitempty"`
	CreatedAt           time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainItem) TableName() string { return "supply_chain_items" }

func (item SupplyChainItem) GetSupplyChainItemRevisionPointers() (uint, uint) {
	return item.CurrentRevision, item.SubstantiveRevision
}

type SupplyChainItemRevision struct {
	ID                   uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID             uint      `gorm:"not null;uniqueIndex:uq_supply_chain_item_revision,priority:1;index:idx_supply_chain_revision_item,priority:1" json:"tenant_id"`
	ItemID               string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_item_revision,priority:2;index:idx_supply_chain_revision_item,priority:2" json:"item_id"`
	Revision             uint      `gorm:"not null;uniqueIndex:uq_supply_chain_item_revision,priority:3" json:"revision"`
	Title                string    `gorm:"type:varchar(240);not null;default:''" json:"title"`
	ProductServiceType   string    `gorm:"type:varchar(128);not null;default:''" json:"product_service_type"`
	Description          string    `gorm:"type:text;not null;default:''" json:"description"`
	SpecificationsJSON   string    `gorm:"type:jsonb;not null;default:'{}'" json:"specifications"`
	QuantityDeliveryJSON string    `gorm:"type:jsonb;not null;default:'{}'" json:"quantity_delivery"`
	LocationRemoteJSON   string    `gorm:"type:jsonb;not null;default:'{}'" json:"location_remote"`
	PriceJSON            string    `gorm:"type:jsonb;not null;default:'{}'" json:"price"`
	TimeWindowJSON       string    `gorm:"type:jsonb;not null;default:'{}'" json:"time_window"`
	ConstraintsJSON      string    `gorm:"type:jsonb;not null;default:'{}'" json:"constraints"`
	StatusReason         string    `gorm:"type:varchar(160);not null;default:''" json:"status_reason"`
	ExtractionTaskID     string    `gorm:"type:varchar(64);not null;default:'';index:idx_supply_chain_revision_task,priority:1" json:"extraction_task_id"`
	ModelVersion         string    `gorm:"type:varchar(128);not null;default:''" json:"model_version"`
	ManualSource         string    `gorm:"type:varchar(64);not null;default:''" json:"manual_source"`
	SubstantiveHash      string    `gorm:"type:char(64);not null;default:''" json:"substantive_hash"`
	ContentHash          string    `gorm:"type:char(64);not null;default:''" json:"content_hash"`
	CreatedAt            time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainItemRevision) TableName() string { return "supply_chain_item_revisions" }

type SupplyChainItemEvidence struct {
	ID               string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID         uint      `gorm:"not null;index:idx_supply_chain_evidence_item,priority:1" json:"tenant_id"`
	ItemID           string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_evidence_item,priority:2" json:"item_id"`
	ItemRevision     uint      `gorm:"not null" json:"item_revision"`
	SourceType       string    `gorm:"type:varchar(16);not null" json:"source_type"`
	ChannelAccountID string    `gorm:"type:varchar(128);not null;default:''" json:"channel_account_id"`
	ConversationID   string    `gorm:"type:varchar(128);not null;default:''" json:"conversation_id"`
	SystemMessageID  uint64    `gorm:"not null;default:0" json:"system_message_id"`
	ExternalEventID  string    `gorm:"type:varchar(128);not null;default:''" json:"external_event_id"`
	AuthorID         string    `gorm:"type:varchar(128);not null;default:''" json:"author_id"`
	SupportedField   string    `gorm:"type:varchar(128);not null" json:"supported_field"`
	QuoteReference   string    `gorm:"type:text;not null;default:''" json:"quote_reference"`
	ContentHash      string    `gorm:"type:char(64);not null;default:''" json:"content_hash"`
	OccurredAt       time.Time `gorm:"not null" json:"occurred_at"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainItemEvidence) TableName() string { return "supply_chain_item_evidence" }

type SupplyChainTask struct {
	ID                   string     `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID             uint       `gorm:"not null;uniqueIndex:uq_supply_chain_task_source,priority:1;index:idx_supply_chain_task_due,priority:1" json:"tenant_id"`
	EventID              string     `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_task_source,priority:2" json:"event_id"`
	SystemMessageID      uint64     `gorm:"not null;uniqueIndex:uq_supply_chain_task_source,priority:3" json:"system_message_id"`
	ChannelAccountID     string     `gorm:"type:varchar(128);not null;index:idx_supply_chain_task_due,priority:2" json:"channel_account_id"`
	AgentID              uint64     `gorm:"not null;default:0" json:"agent_id"`
	AgentVersion         uint       `gorm:"not null;default:0" json:"agent_version"`
	ConfigurationVersion uint       `gorm:"not null;default:0" json:"configuration_version"`
	AuthorizationID      string     `gorm:"type:varchar(64);not null;default:''" json:"authorization_id"`
	AuthorizationVersion uint       `gorm:"not null;default:0" json:"authorization_version"`
	AccountGroupID       string     `gorm:"type:varchar(64);not null;default:''" json:"account_group_id"`
	AccountGroupVersion  uint       `gorm:"not null;default:0" json:"account_group_version"`
	Status               string     `gorm:"type:varchar(24);not null;default:'pending';index:idx_supply_chain_task_due,priority:3" json:"status"`
	Attempts             uint       `gorm:"not null;default:0" json:"attempts"`
	LeaseToken           string     `gorm:"type:varchar(64);not null;default:''" json:"lease_token"`
	LeaseUntil           *time.Time `json:"lease_until,omitempty"`
	FailureCode          string     `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	ContextSnapshotJSON  string     `gorm:"type:jsonb;not null;default:'{}'" json:"-"`
	ContextSnapshotHash  string     `gorm:"type:char(64);not null;default:''" json:"-"`
	ContextMessageCount  uint       `gorm:"not null;default:0" json:"-"`
	ContextCoverage      string     `gorm:"type:varchar(16);not null;default:''" json:"-"`
	ContextTruncated     bool       `gorm:"not null;default:false" json:"-"`
	ContextUnprocessed   string     `gorm:"type:text;not null;default:''" json:"-"`
	ContextStartAt       *time.Time `json:"-"`
	ContextEndAt         *time.Time `json:"-"`
	CreatedAt            time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainTask) TableName() string { return "supply_chain_tasks" }

type SupplyChainContextMessage struct {
	ID             uint64    `json:"id"`
	Ref            string    `json:"ref"`
	ContentHash    string    `json:"content_hash"`
	Platform       string    `json:"platform"`
	AccountID      string    `json:"account_id"`
	ConversationID string    `json:"conversation_id"`
	SenderID       string    `json:"sender_id"`
	Direction      string    `json:"direction"`
	OccurredAt     time.Time `json:"occurred_at"`
}

type SupplyChainContextSnapshot struct {
	Messages    []SupplyChainContextMessage `json:"messages"`
	Coverage    string                      `json:"coverage"`
	Truncated   bool                        `json:"truncated"`
	Unprocessed string                      `json:"unprocessed"`
	StartAt     time.Time                   `json:"start_at"`
	EndAt       time.Time                   `json:"end_at"`
}

type SupplyChainTaskItem struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  uint      `gorm:"not null;uniqueIndex:uq_supply_chain_task_item,priority:1;index:idx_supply_chain_task_item_item,priority:1" json:"tenant_id"`
	TaskID    string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_task_item,priority:2" json:"task_id"`
	Ordinal   uint      `gorm:"not null;uniqueIndex:uq_supply_chain_task_item,priority:3" json:"ordinal"`
	ItemID    string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_task_item_item,priority:2" json:"item_id"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainTaskItem) TableName() string { return "supply_chain_task_items" }

type SupplyChainMatchPair struct {
	ID                string     `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID          uint       `gorm:"not null;uniqueIndex:uq_supply_chain_pair,priority:1;index:idx_supply_chain_pair_trigger,priority:1" json:"tenant_id"`
	BuyerItemID       string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_pair,priority:2" json:"buyer_item_id"`
	BuyerRevision     uint       `gorm:"not null;uniqueIndex:uq_supply_chain_pair,priority:3" json:"buyer_revision"`
	SellerItemID      string     `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_pair,priority:4" json:"seller_item_id"`
	SellerRevision    uint       `gorm:"not null;uniqueIndex:uq_supply_chain_pair,priority:5" json:"seller_revision"`
	MatchScopeID      *string    `gorm:"type:varchar(64)" json:"match_scope_id,omitempty"`
	MatchScopeVersion *uint      `json:"match_scope_version,omitempty"`
	FitClass          string     `gorm:"type:varchar(16);not null;default:'pending'" json:"fit_class"`
	QualificationJSON string     `gorm:"type:jsonb;not null;default:'{}'" json:"qualification"`
	PriceReason       string     `gorm:"type:text;not null;default:''" json:"price_reason"`
	Status            string     `gorm:"type:varchar(16);not null;default:'pending'" json:"status"`
	InvalidatedAt     *time.Time `json:"invalidated_at,omitempty"`
	CreatedAt         time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainMatchPair) TableName() string { return "supply_chain_match_pairs" }

type SupplyChainRecommendationContribution struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID   uint      `gorm:"not null;uniqueIndex:uq_supply_chain_contribution,priority:1" json:"tenant_id"`
	PairID     string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_contribution,priority:2" json:"pair_id"`
	CustomerID string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_contribution,priority:3" json:"customer_id"`
	Role       string    `gorm:"type:varchar(8);not null;uniqueIndex:uq_supply_chain_contribution,priority:4;check:supply_chain_contribution_role,role IN ('buyer','seller')" json:"role"`
	CreatedAt  time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainRecommendationContribution) TableName() string {
	return "supply_chain_recommendation_contributions"
}

type SupplyChainNotificationEvent struct {
	ID               string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID         uint      `gorm:"not null;uniqueIndex:uq_supply_chain_notification_event,priority:1" json:"tenant_id"`
	PairID           string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_notification_event,priority:2" json:"pair_id"`
	ChannelAccountID string    `gorm:"type:varchar(128);not null;uniqueIndex:uq_supply_chain_notification_event,priority:3" json:"channel_account_id"`
	Channel          string    `gorm:"type:varchar(16);not null;default:'';uniqueIndex:uq_supply_chain_notification_event,priority:4" json:"channel"`
	GroupVersion     uint      `gorm:"not null;default:0" json:"group_version"`
	ViewLevel        string    `gorm:"type:varchar(16);not null;default:'safe_task'" json:"view_level"`
	TemplateVersion  uint      `gorm:"not null;default:0" json:"template_version"`
	Status           string    `gorm:"type:varchar(16);not null;default:'pending'" json:"status"`
	CreatedAt        time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainNotificationEvent) TableName() string { return "supply_chain_notification_events" }

type SupplyChainNotificationRecipient struct {
	ID              uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID        uint      `gorm:"not null;uniqueIndex:uq_supply_chain_notification_recipient,priority:1" json:"tenant_id"`
	NotificationID  string    `gorm:"type:varchar(64);not null;uniqueIndex:uq_supply_chain_notification_recipient,priority:2" json:"notification_id"`
	EmployeeUserID  uint      `gorm:"not null;uniqueIndex:uq_supply_chain_notification_recipient,priority:3" json:"employee_user_id"`
	ChannelIdentity string    `gorm:"type:varchar(256);not null;default:''" json:"channel_identity"`
	IdentityVersion uint      `gorm:"not null;default:0" json:"identity_version"`
	CreatedAt       time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainNotificationRecipient) TableName() string {
	return "supply_chain_notification_recipients"
}

type SupplyChainOutboxDelivery struct {
	ID             uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID       uint       `gorm:"not null;uniqueIndex:uq_supply_chain_outbox,priority:1;index:idx_supply_chain_outbox_due,priority:1" json:"tenant_id"`
	RecipientID    uint64     `gorm:"not null;uniqueIndex:uq_supply_chain_outbox,priority:2" json:"recipient_id"`
	IdempotencyKey string     `gorm:"type:varchar(160);not null;uniqueIndex:uq_supply_chain_outbox,priority:3" json:"idempotency_key"`
	Status         string     `gorm:"type:varchar(16);not null;default:'pending';index:idx_supply_chain_outbox_due,priority:2" json:"status"`
	AttemptCount   uint       `gorm:"not null;default:0" json:"attempt_count"`
	LastAttemptKey string     `gorm:"type:varchar(160);not null;default:''" json:"last_attempt_key"`
	FailureCode    string     `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	NextAttemptAt  *time.Time `json:"next_attempt_at,omitempty"`
	LastAttemptAt  *time.Time `json:"last_attempt_at,omitempty"`
	ClaimToken     string     `gorm:"type:varchar(64);not null;default:''" json:"-"`
	LeaseUntil     *time.Time `gorm:"type:timestamptz" json:"-"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplyChainOutboxDelivery) TableName() string { return "supply_chain_outbox_deliveries" }

type SupplyChainOutboxDeliveryHistory struct {
	ID                    uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID              uint      `gorm:"not null;index:idx_supply_chain_delivery_history,priority:1" json:"tenant_id"`
	DeliveryID            uint64    `gorm:"not null;index:idx_supply_chain_delivery_history,priority:2" json:"delivery_id"`
	PartIndex             uint      `gorm:"not null;default:0" json:"part_index"`
	RecipientID           uint64    `gorm:"not null" json:"recipient_id"`
	AttemptKey            string    `gorm:"type:varchar(160);not null;default:''" json:"attempt_key"`
	Outcome               string    `gorm:"type:varchar(32);not null" json:"outcome"`
	PreviousStatus        string    `gorm:"type:varchar(16);not null" json:"previous_status"`
	NextStatus            string    `gorm:"type:varchar(16);not null" json:"next_status"`
	Attempts              uint      `gorm:"not null;default:0" json:"attempts"`
	FailureCode           string    `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	AuditAction           string    `gorm:"type:varchar(64);not null" json:"audit_action"`
	Reason                string    `gorm:"type:text;not null;default:''" json:"reason"`
	VerificationReference string    `gorm:"type:varchar(512);not null;default:''" json:"verification_reference"`
	ActorUserID           uint      `gorm:"not null;default:0" json:"actor_user_id"`
	OccurredAt            time.Time `gorm:"not null" json:"occurred_at"`
	CreatedAt             time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainOutboxDeliveryHistory) TableName() string {
	return "supply_chain_outbox_delivery_history"
}

type SupplyChainEmployeeAction struct {
	ID             string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID       uint      `gorm:"not null;index:idx_supply_chain_employee_action_target,priority:1" json:"tenant_id"`
	NotificationID string    `gorm:"type:varchar(64);not null;index:idx_supply_chain_employee_action_target,priority:2" json:"notification_id"`
	ActorUserID    uint      `gorm:"not null" json:"actor_user_id"`
	Action         string    `gorm:"type:varchar(32);not null" json:"action"`
	PairID         string    `gorm:"type:varchar(64);not null;default:'';index:idx_supply_chain_employee_action_target,priority:3" json:"pair_id"`
	BeforeState    string    `gorm:"type:varchar(24);not null;default:''" json:"before_state"`
	AfterState     string    `gorm:"type:varchar(24);not null;default:''" json:"after_state"`
	CustomerID     string    `gorm:"type:varchar(128);not null;default:''" json:"customer_id"`
	EvidenceID     string    `gorm:"type:varchar(128);not null;default:''" json:"evidence_id"`
	Reason         string    `gorm:"type:text;not null;default:''" json:"reason"`
	OccurredAt     time.Time `gorm:"not null;autoCreateTime" json:"occurred_at"`
}

func (SupplyChainEmployeeAction) TableName() string { return "supply_chain_employee_actions" }

type SupplyChainTraceEvent struct {
	ID            string    `gorm:"type:varchar(64);primaryKey" json:"id"`
	TenantID      uint      `gorm:"not null;index:idx_supply_chain_trace_correlation,priority:1" json:"tenant_id"`
	CorrelationID string    `gorm:"type:varchar(128);not null;index:idx_supply_chain_trace_correlation,priority:2" json:"correlation_id"`
	TaskID        string    `gorm:"type:varchar(64);not null;default:''" json:"task_id"`
	Node          string    `gorm:"type:varchar(48);not null" json:"node"`
	State         string    `gorm:"type:varchar(24);not null" json:"state"`
	FailureCode   string    `gorm:"type:varchar(64);not null;default:''" json:"failure_code"`
	ElapsedMS     uint64    `gorm:"not null;default:0" json:"elapsed_ms"`
	CreatedAt     time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplyChainTraceEvent) TableName() string { return "supply_chain_trace_events" }
