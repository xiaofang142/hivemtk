package service

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainReadonlyTraceUnauthorized  = errors.New("supply-chain readonly trace unauthorized")
	ErrSupplyChainReadonlyTraceForbidden     = errors.New("supply-chain readonly trace forbidden")
	ErrSupplyChainReadonlyTraceInvalidAnchor = repository.ErrSupplyChainReadonlyTraceInvalidAnchor
	ErrSupplyChainReadonlyTraceNotFound      = repository.ErrSupplyChainReadonlyTraceNotFound
	ErrSupplyChainReadonlyTraceUnavailable   = repository.ErrSupplyChainReadonlyTraceUnavailable
)

type SupplyChainReadonlyTraceRequest struct {
	TenantID       uint   `json:"tenant_id"`
	EventID        string `json:"event_id"`
	MsgID          string `json:"msg_id"`
	HubID          uint64 `json:"hub_id"`
	TaskID         string `json:"task_id"`
	ItemID         string `json:"item_id"`
	PairID         string `json:"pair_id"`
	NotificationID string `json:"notification_id"`
}

type SupplyChainTraceAuthorizer interface {
	AuthorizeSupplyChainTrace(context.Context, uint, uint) (bool, error)
}

type SupplyChainReadonlyTraceService interface {
	GetSupplyChainReadonlyTrace(context.Context, uint, SupplyChainReadonlyTraceRequest) (*SupplyChainReadonlyTraceResult, error)
}

type supplyChainReadonlyTraceService struct {
	repository repository.SupplyChainReadonlyTraceRepository
	authorizer SupplyChainTraceAuthorizer
}

func NewSupplyChainReadonlyTraceService(traceRepository repository.SupplyChainReadonlyTraceRepository, authorizer SupplyChainTraceAuthorizer) SupplyChainReadonlyTraceService {
	return &supplyChainReadonlyTraceService{repository: traceRepository, authorizer: authorizer}
}

type SupplyChainReadonlyTraceAnchor struct {
	EventID        string `json:"event_id,omitempty"`
	MsgID          string `json:"msg_id,omitempty"`
	HubID          uint64 `json:"hub_id,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	ItemID         string `json:"item_id,omitempty"`
	PairID         string `json:"pair_id,omitempty"`
	NotificationID string `json:"notification_id,omitempty"`
}

type SupplyChainReadonlyTraceTask struct {
	ID                   string     `json:"id"`
	EventID              string     `json:"event_id"`
	HubID                uint64     `json:"hub_id"`
	ChannelAccountID     string     `json:"channel_account_id"`
	AgentID              uint64     `json:"agent_id"`
	ConfigurationVersion uint       `json:"configuration_version"`
	AuthorizationID      string     `json:"authorization_id"`
	AuthorizationVersion uint       `json:"authorization_version"`
	AccountGroupID       string     `json:"account_group_id"`
	AccountGroupVersion  uint       `json:"account_group_version"`
	Status               string     `json:"status"`
	Attempts             uint       `json:"attempts"`
	FailureCode          string     `json:"failure_code"`
	LeaseUntil           *time.Time `json:"lease_until,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type SupplyChainReadonlyTraceHub struct {
	ID             uint      `json:"id"`
	GroupCode      string    `json:"group_code"`
	MsgID          string    `json:"msg_id"`
	AccountID      string    `json:"account_id"`
	ConversationID string    `json:"conversation_id"`
	Direction      string    `json:"direction"`
	Status         string    `json:"status"`
	TraceID        string    `json:"trace_id"`
	CreatedAt      time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceRevision struct {
	ItemID           string    `json:"item_id"`
	Revision         uint      `json:"revision"`
	ExtractionTaskID string    `json:"extraction_task_id"`
	ModelVersion     string    `json:"model_version"`
	ManualSource     string    `json:"manual_source"`
	ContentHash      string    `json:"content_hash"`
	CreatedAt        time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceEvidence struct {
	ID               string    `json:"id"`
	ItemID           string    `json:"item_id"`
	ItemRevision     uint      `json:"item_revision"`
	SourceType       string    `json:"source_type"`
	ChannelAccountID string    `json:"channel_account_id"`
	ConversationID   string    `json:"conversation_id"`
	SystemMessageID  uint64    `json:"system_message_id"`
	ExternalEventID  string    `json:"external_event_id"`
	SupportedField   string    `json:"supported_field"`
	ContentHash      string    `json:"content_hash"`
	OccurredAt       time.Time `json:"occurred_at"`
	CreatedAt        time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceItem struct {
	ID              string                             `json:"id"`
	Role            string                             `json:"role"`
	Status          string                             `json:"status"`
	SourceAccountID string                             `json:"source_account_id"`
	PrincipalType   string                             `json:"principal_type"`
	CurrentRevision uint                               `json:"current_revision"`
	CreatedAt       time.Time                          `json:"created_at"`
	UpdatedAt       time.Time                          `json:"updated_at"`
	Revisions       []SupplyChainReadonlyTraceRevision `json:"revisions"`
	Evidence        []SupplyChainReadonlyTraceEvidence `json:"evidence"`
}

type SupplyChainReadonlyTracePair struct {
	ID                string     `json:"id"`
	BuyerItemID       string     `json:"buyer_item_id"`
	BuyerRevision     uint       `json:"buyer_revision"`
	SellerItemID      string     `json:"seller_item_id"`
	SellerRevision    uint       `json:"seller_revision"`
	MatchScopeID      *string    `json:"match_scope_id,omitempty"`
	MatchScopeVersion *uint      `json:"match_scope_version,omitempty"`
	FitClass          string     `json:"fit_class"`
	Status            string     `json:"status"`
	InvalidatedAt     *time.Time `json:"invalidated_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type SupplyChainReadonlyTraceRecipient struct {
	ID                 uint64    `json:"id"`
	NotificationID     string    `json:"notification_id"`
	EmployeeUserID     uint      `json:"employee_user_id"`
	IdentityVersion    uint      `json:"identity_version"`
	HasChannelIdentity bool      `json:"has_channel_identity"`
	CreatedAt          time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceDelivery struct {
	ID            uint64     `json:"id"`
	RecipientID   uint64     `json:"recipient_id"`
	Status        string     `json:"status"`
	AttemptCount  uint       `json:"attempt_count"`
	FailureCode   string     `json:"failure_code"`
	NextAttemptAt *time.Time `json:"next_attempt_at,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type SupplyChainReadonlyTraceDeliveryHistory struct {
	ID             uint64    `json:"id"`
	DeliveryID     uint64    `json:"delivery_id"`
	RecipientID    uint64    `json:"recipient_id"`
	Outcome        string    `json:"outcome"`
	PreviousStatus string    `json:"previous_status"`
	NextStatus     string    `json:"next_status"`
	Attempts       uint      `json:"attempts"`
	FailureCode    string    `json:"failure_code"`
	AuditAction    string    `json:"audit_action"`
	ActorUserID    uint      `json:"actor_user_id"`
	OccurredAt     time.Time `json:"occurred_at"`
	CreatedAt      time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceNotification struct {
	ID               string                                    `json:"id"`
	PairID           string                                    `json:"pair_id"`
	ChannelAccountID string                                    `json:"channel_account_id"`
	GroupVersion     uint                                      `json:"group_version"`
	ViewLevel        string                                    `json:"view_level"`
	TemplateVersion  uint                                      `json:"template_version"`
	Status           string                                    `json:"status"`
	CreatedAt        time.Time                                 `json:"created_at"`
	Recipients       []SupplyChainReadonlyTraceRecipient       `json:"recipients"`
	Deliveries       []SupplyChainReadonlyTraceDelivery        `json:"deliveries"`
	History          []SupplyChainReadonlyTraceDeliveryHistory `json:"history"`
}

type SupplyChainReadonlyTraceGroupMember struct {
	GroupID            string    `json:"group_id"`
	GroupVersion       uint      `json:"group_version"`
	ChannelAccountID   string    `json:"channel_account_id"`
	EmployeeUserID     uint      `json:"employee_user_id"`
	HasChannelIdentity bool      `json:"has_channel_identity"`
	IdentitySource     string    `json:"identity_source"`
	CreatedAt          time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceEmployeeAction struct {
	ID             string    `json:"id"`
	NotificationID string    `json:"notification_id"`
	PairID         string    `json:"pair_id"`
	ActorUserID    uint      `json:"actor_user_id"`
	Action         string    `json:"action"`
	BeforeState    string    `json:"before_state"`
	AfterState     string    `json:"after_state"`
	EvidenceID     string    `json:"evidence_id"`
	OccurredAt     time.Time `json:"occurred_at"`
}

type SupplyChainReadonlyTraceTraceEvent struct {
	ID            string    `json:"id"`
	CorrelationID string    `json:"correlation_id"`
	TaskID        string    `json:"task_id"`
	Node          string    `json:"node"`
	State         string    `json:"state"`
	FailureCode   string    `json:"failure_code"`
	ElapsedMS     uint64    `json:"elapsed_ms"`
	CreatedAt     time.Time `json:"created_at"`
}

type SupplyChainReadonlyTraceMessageTrace struct {
	ID             uint       `json:"id"`
	TraceID        string     `json:"trace_id"`
	ConversationID string     `json:"conversation_id"`
	AccountID      string     `json:"account_id"`
	GroupCode      string     `json:"group_code"`
	Node           string     `json:"node"`
	NodeOrder      int        `json:"node_order"`
	Direction      string     `json:"direction"`
	MsgID          string     `json:"msg_id"`
	DurationMs     int64      `json:"duration_ms"`
	Status         string     `json:"status"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type SupplyChainReadonlyTraceAudit struct {
	Category        string    `json:"category"`
	ID              string    `json:"id"`
	Action          string    `json:"action"`
	ActorUserID     uint      `json:"actor_user_id"`
	AuthorizationID string    `json:"authorization_id,omitempty"`
	GroupID         string    `json:"group_id,omitempty"`
	EntityType      string    `json:"entity_type,omitempty"`
	EntityID        string    `json:"entity_id,omitempty"`
	TemplateKey     string    `json:"template_key,omitempty"`
	Module          string    `json:"module,omitempty"`
	Resource        string    `json:"resource,omitempty"`
	ResourceID      string    `json:"resource_id,omitempty"`
	ScopeVersion    uint      `json:"scope_version,omitempty"`
	GroupVersion    uint      `json:"group_version,omitempty"`
	OldVersion      uint      `json:"old_version,omitempty"`
	NewVersion      uint      `json:"new_version,omitempty"`
	FromVersion     uint      `json:"from_version,omitempty"`
	ToVersion       uint      `json:"to_version,omitempty"`
	OccurredAt      time.Time `json:"occurred_at"`
}

type SupplyChainReadonlyTraceResult struct {
	TenantID        uint                                     `json:"tenant_id"`
	Anchor          SupplyChainReadonlyTraceAnchor           `json:"anchor"`
	Tasks           []SupplyChainReadonlyTraceTask           `json:"tasks"`
	MessageHubs     []SupplyChainReadonlyTraceHub            `json:"message_hubs"`
	Items           []SupplyChainReadonlyTraceItem           `json:"items"`
	Pairs           []SupplyChainReadonlyTracePair           `json:"pairs"`
	Notifications   []SupplyChainReadonlyTraceNotification   `json:"notifications"`
	GroupMembers    []SupplyChainReadonlyTraceGroupMember    `json:"group_members"`
	EmployeeActions []SupplyChainReadonlyTraceEmployeeAction `json:"employee_actions"`
	TraceEvents     []SupplyChainReadonlyTraceTraceEvent     `json:"trace_events"`
	MessageTraces   []SupplyChainReadonlyTraceMessageTrace   `json:"message_traces"`
	Audits          []SupplyChainReadonlyTraceAudit          `json:"audits"`
}

func (service *supplyChainReadonlyTraceService) GetSupplyChainReadonlyTrace(ctx context.Context, userID uint, request SupplyChainReadonlyTraceRequest) (*SupplyChainReadonlyTraceResult, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainReadonlyTraceUnauthorized
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || request.TenantID == 0 || contextTenantID != request.TenantID || userID == 0 {
		return nil, ErrSupplyChainReadonlyTraceUnauthorized
	}
	if service == nil {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	if service.authorizer == nil {
		return nil, ErrSupplyChainReadonlyTraceForbidden
	}
	allowed, err := service.authorizer.AuthorizeSupplyChainTrace(ctx, request.TenantID, userID)
	if err != nil {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	if !allowed {
		return nil, ErrSupplyChainReadonlyTraceForbidden
	}
	if service.repository == nil {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	anchor, err := repository.NormalizeSupplyChainReadonlyTraceAnchor(repository.SupplyChainReadonlyTraceAnchor{
		EventID: request.EventID, MsgID: request.MsgID, HubID: request.HubID,
		TaskID: request.TaskID, ItemID: request.ItemID, PairID: request.PairID,
		NotificationID: request.NotificationID,
	})
	if err != nil {
		return nil, ErrSupplyChainReadonlyTraceInvalidAnchor
	}
	snapshot, err := service.repository.LoadSupplyChainReadonlyTrace(ctx, request.TenantID, anchor)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrSupplyChainReadonlyTraceNotFound):
			return nil, ErrSupplyChainReadonlyTraceNotFound
		case errors.Is(err, repository.ErrSupplyChainReadonlyTraceInvalidAnchor):
			return nil, ErrSupplyChainReadonlyTraceInvalidAnchor
		default:
			return nil, ErrSupplyChainReadonlyTraceUnavailable
		}
	}
	if snapshot == nil {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	return mapSupplyChainReadonlyTraceResult(request.TenantID, snapshot), nil
}

func mapSupplyChainReadonlyTraceResult(tenantID uint, snapshot *repository.SupplyChainReadonlyTraceSnapshot) *SupplyChainReadonlyTraceResult {
	result := &SupplyChainReadonlyTraceResult{
		TenantID: tenantID,
		Anchor: SupplyChainReadonlyTraceAnchor{
			EventID: snapshot.Anchor.EventID, MsgID: snapshot.Anchor.MsgID, HubID: snapshot.Anchor.HubID,
			TaskID: snapshot.Anchor.TaskID, ItemID: snapshot.Anchor.ItemID,
			PairID: snapshot.Anchor.PairID, NotificationID: snapshot.Anchor.NotificationID,
		},
		Tasks:           make([]SupplyChainReadonlyTraceTask, 0, len(snapshot.Tasks)),
		MessageHubs:     make([]SupplyChainReadonlyTraceHub, 0, len(snapshot.MessageHubs)),
		Items:           make([]SupplyChainReadonlyTraceItem, 0, len(snapshot.Items)),
		Pairs:           make([]SupplyChainReadonlyTracePair, 0, len(snapshot.Pairs)),
		Notifications:   make([]SupplyChainReadonlyTraceNotification, 0, len(snapshot.Notifications)),
		GroupMembers:    make([]SupplyChainReadonlyTraceGroupMember, 0, len(snapshot.GroupMembers)),
		EmployeeActions: make([]SupplyChainReadonlyTraceEmployeeAction, 0, len(snapshot.EmployeeActions)),
		TraceEvents:     make([]SupplyChainReadonlyTraceTraceEvent, 0, len(snapshot.TraceEvents)),
		MessageTraces:   make([]SupplyChainReadonlyTraceMessageTrace, 0, len(snapshot.MessageTraces)),
		Audits:          make([]SupplyChainReadonlyTraceAudit, 0, len(snapshot.Audits)),
	}
	for _, task := range snapshot.Tasks {
		result.Tasks = append(result.Tasks, SupplyChainReadonlyTraceTask{
			ID: task.ID, EventID: task.EventID, HubID: task.HubID, ChannelAccountID: task.ChannelAccountID,
			AgentID: task.AgentID, ConfigurationVersion: task.ConfigurationVersion,
			AuthorizationID: task.AuthorizationID, AuthorizationVersion: task.AuthorizationVersion,
			AccountGroupID: task.AccountGroupID, AccountGroupVersion: task.AccountGroupVersion,
			Status: task.Status, Attempts: task.Attempts, FailureCode: task.FailureCode,
			LeaseUntil: task.LeaseUntil, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
		})
	}
	for _, hub := range snapshot.MessageHubs {
		result.MessageHubs = append(result.MessageHubs, SupplyChainReadonlyTraceHub{
			ID: hub.ID, GroupCode: hub.GroupCode, MsgID: hub.MsgID, AccountID: hub.AccountID,
			ConversationID: hub.ConversationID, Direction: hub.Direction, Status: hub.Status,
			TraceID: hub.TraceID, CreatedAt: hub.CreatedAt,
		})
	}
	for _, item := range snapshot.Items {
		row := SupplyChainReadonlyTraceItem{
			ID: item.ID, Role: item.Role, Status: item.Status, SourceAccountID: item.SourceAccountID,
			PrincipalType: item.PrincipalType, CurrentRevision: item.CurrentRevision,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
			Revisions: make([]SupplyChainReadonlyTraceRevision, 0, len(item.Revisions)),
			Evidence:  make([]SupplyChainReadonlyTraceEvidence, 0, len(item.Evidence)),
		}
		for _, revision := range item.Revisions {
			row.Revisions = append(row.Revisions, SupplyChainReadonlyTraceRevision{
				ItemID: revision.ItemID, Revision: revision.Revision, ExtractionTaskID: revision.ExtractionTaskID,
				ModelVersion: revision.ModelVersion, ManualSource: revision.ManualSource,
				ContentHash: revision.ContentHash, CreatedAt: revision.CreatedAt,
			})
		}
		for _, evidence := range item.Evidence {
			row.Evidence = append(row.Evidence, SupplyChainReadonlyTraceEvidence{
				ID: evidence.ID, ItemID: evidence.ItemID, ItemRevision: evidence.ItemRevision,
				SourceType: evidence.SourceType, ChannelAccountID: evidence.ChannelAccountID,
				ConversationID: evidence.ConversationID, SystemMessageID: evidence.SystemMessageID,
				ExternalEventID: evidence.ExternalEventID, SupportedField: evidence.SupportedField,
				ContentHash: evidence.ContentHash, OccurredAt: evidence.OccurredAt, CreatedAt: evidence.CreatedAt,
			})
		}
		result.Items = append(result.Items, row)
	}
	for _, pair := range snapshot.Pairs {
		result.Pairs = append(result.Pairs, SupplyChainReadonlyTracePair{
			ID: pair.ID, BuyerItemID: pair.BuyerItemID, BuyerRevision: pair.BuyerRevision,
			SellerItemID: pair.SellerItemID, SellerRevision: pair.SellerRevision,
			MatchScopeID: pair.MatchScopeID, MatchScopeVersion: pair.MatchScopeVersion,
			FitClass: pair.FitClass, Status: pair.Status, InvalidatedAt: pair.InvalidatedAt,
			CreatedAt: pair.CreatedAt, UpdatedAt: pair.UpdatedAt,
		})
	}
	for _, notification := range snapshot.Notifications {
		row := SupplyChainReadonlyTraceNotification{
			ID: notification.ID, PairID: notification.PairID, ChannelAccountID: notification.ChannelAccountID,
			GroupVersion: notification.GroupVersion, ViewLevel: notification.ViewLevel,
			TemplateVersion: notification.TemplateVersion, Status: notification.Status,
			CreatedAt:  notification.CreatedAt,
			Recipients: make([]SupplyChainReadonlyTraceRecipient, 0, len(notification.Recipients)),
			Deliveries: make([]SupplyChainReadonlyTraceDelivery, 0, len(notification.Deliveries)),
			History:    make([]SupplyChainReadonlyTraceDeliveryHistory, 0, len(notification.History)),
		}
		for _, recipient := range notification.Recipients {
			row.Recipients = append(row.Recipients, SupplyChainReadonlyTraceRecipient{
				ID: recipient.ID, NotificationID: recipient.NotificationID, EmployeeUserID: recipient.EmployeeUserID,
				IdentityVersion: recipient.IdentityVersion, HasChannelIdentity: recipient.HasChannelIdentity,
				CreatedAt: recipient.CreatedAt,
			})
		}
		for _, delivery := range notification.Deliveries {
			row.Deliveries = append(row.Deliveries, SupplyChainReadonlyTraceDelivery{
				ID: delivery.ID, RecipientID: delivery.RecipientID, Status: delivery.Status,
				AttemptCount: delivery.AttemptCount, FailureCode: delivery.FailureCode,
				NextAttemptAt: delivery.NextAttemptAt, LastAttemptAt: delivery.LastAttemptAt,
				CreatedAt: delivery.CreatedAt, UpdatedAt: delivery.UpdatedAt,
			})
		}
		for _, history := range notification.History {
			row.History = append(row.History, SupplyChainReadonlyTraceDeliveryHistory{
				ID: history.ID, DeliveryID: history.DeliveryID, RecipientID: history.RecipientID,
				Outcome: history.Outcome, PreviousStatus: history.PreviousStatus, NextStatus: history.NextStatus,
				Attempts: history.Attempts, FailureCode: history.FailureCode, AuditAction: history.AuditAction,
				ActorUserID: history.ActorUserID, OccurredAt: history.OccurredAt, CreatedAt: history.CreatedAt,
			})
		}
		result.Notifications = append(result.Notifications, row)
	}
	for _, member := range snapshot.GroupMembers {
		result.GroupMembers = append(result.GroupMembers, SupplyChainReadonlyTraceGroupMember{
			GroupID: member.GroupID, GroupVersion: member.GroupVersion, ChannelAccountID: member.ChannelAccountID,
			EmployeeUserID: member.EmployeeUserID, HasChannelIdentity: member.HasChannelIdentity,
			IdentitySource: member.IdentitySource, CreatedAt: member.CreatedAt,
		})
	}
	for _, action := range snapshot.EmployeeActions {
		result.EmployeeActions = append(result.EmployeeActions, SupplyChainReadonlyTraceEmployeeAction{
			ID: action.ID, NotificationID: action.NotificationID, PairID: action.PairID,
			ActorUserID: action.ActorUserID, Action: action.Action, BeforeState: action.BeforeState,
			AfterState: action.AfterState, EvidenceID: action.EvidenceID, OccurredAt: action.OccurredAt,
		})
	}
	for _, event := range snapshot.TraceEvents {
		result.TraceEvents = append(result.TraceEvents, SupplyChainReadonlyTraceTraceEvent{
			ID: event.ID, CorrelationID: event.CorrelationID, TaskID: event.TaskID,
			Node: event.Node, State: event.State, FailureCode: event.FailureCode,
			ElapsedMS: event.ElapsedMS, CreatedAt: event.CreatedAt,
		})
	}
	for _, trace := range snapshot.MessageTraces {
		result.MessageTraces = append(result.MessageTraces, SupplyChainReadonlyTraceMessageTrace{
			ID: trace.ID, TraceID: trace.TraceID, ConversationID: trace.ConversationID,
			AccountID: trace.AccountID, GroupCode: trace.GroupCode, Node: trace.Node,
			NodeOrder: trace.NodeOrder, Direction: trace.Direction, MsgID: trace.MsgID,
			DurationMs: trace.DurationMs, Status: trace.Status, StartedAt: trace.StartedAt,
			CompletedAt: trace.CompletedAt, CreatedAt: trace.CreatedAt,
		})
	}
	for _, audit := range snapshot.Audits {
		result.Audits = append(result.Audits, SupplyChainReadonlyTraceAudit{
			Category: audit.Category, ID: audit.ID, Action: audit.Action, ActorUserID: audit.ActorUserID,
			AuthorizationID: audit.AuthorizationID, GroupID: audit.GroupID,
			EntityType: audit.EntityType, EntityID: audit.EntityID, TemplateKey: audit.TemplateKey,
			Module: audit.Module, Resource: audit.Resource, ResourceID: audit.ResourceID,
			ScopeVersion: audit.ScopeVersion, GroupVersion: audit.GroupVersion,
			OldVersion: audit.OldVersion, NewVersion: audit.NewVersion,
			FromVersion: audit.FromVersion, ToVersion: audit.ToVersion, OccurredAt: audit.OccurredAt,
		})
	}
	return result
}
