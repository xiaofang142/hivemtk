package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const SupplyChainTraceObserverRole = "trace_observer"

var (
	ErrSupplyChainReadonlyTraceUnavailable   = errors.New("supply-chain readonly trace unavailable")
	ErrSupplyChainReadonlyTraceInvalidAnchor = errors.New("supply-chain readonly trace anchor invalid")
	ErrSupplyChainReadonlyTraceNotFound      = errors.New("supply-chain readonly trace not found")
)

type SupplyChainReadonlyTraceAnchor struct {
	EventID        string `json:"event_id,omitempty"`
	MsgID          string `json:"msg_id,omitempty"`
	HubID          uint64 `json:"hub_id,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	ItemID         string `json:"item_id,omitempty"`
	PairID         string `json:"pair_id,omitempty"`
	NotificationID string `json:"notification_id,omitempty"`
}

func NormalizeSupplyChainReadonlyTraceAnchor(anchor SupplyChainReadonlyTraceAnchor) (SupplyChainReadonlyTraceAnchor, error) {
	normalized := SupplyChainReadonlyTraceAnchor{
		EventID:        strings.TrimSpace(anchor.EventID),
		MsgID:          strings.TrimSpace(anchor.MsgID),
		HubID:          anchor.HubID,
		TaskID:         strings.TrimSpace(anchor.TaskID),
		ItemID:         strings.TrimSpace(anchor.ItemID),
		PairID:         strings.TrimSpace(anchor.PairID),
		NotificationID: strings.TrimSpace(anchor.NotificationID),
	}
	if normalized.EventID == "" && normalized.MsgID == "" && normalized.HubID == 0 &&
		normalized.TaskID == "" && normalized.ItemID == "" && normalized.PairID == "" &&
		normalized.NotificationID == "" {
		return SupplyChainReadonlyTraceAnchor{}, ErrSupplyChainReadonlyTraceInvalidAnchor
	}
	return normalized, nil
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
	Platform       string    `json:"platform"`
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
	Channel        string     `json:"channel"`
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

type SupplyChainReadonlyTraceSnapshot struct {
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

type SupplyChainReadonlyTraceRepository interface {
	LoadSupplyChainReadonlyTrace(context.Context, uint, SupplyChainReadonlyTraceAnchor) (*SupplyChainReadonlyTraceSnapshot, error)
}

type supplyChainReadonlyTraceRepository struct {
	database *gorm.DB
}

func NewSupplyChainReadonlyTraceRepository() SupplyChainReadonlyTraceRepository {
	return NewSupplyChainReadonlyTraceRepositoryWithDB(db.GetDB())
}

func NewSupplyChainReadonlyTraceRepositoryWithDB(database *gorm.DB) SupplyChainReadonlyTraceRepository {
	return &supplyChainReadonlyTraceRepository{database: database}
}

type SupplyChainTraceRoleAuthorizer struct {
	database *gorm.DB
}

func NewSupplyChainTraceRoleAuthorizerWithDB(database *gorm.DB) *SupplyChainTraceRoleAuthorizer {
	return &SupplyChainTraceRoleAuthorizer{database: database}
}

func (authorizer *SupplyChainTraceRoleAuthorizer) AuthorizeSupplyChainTrace(ctx context.Context, tenantID, userID uint) (bool, error) {
	if authorizer == nil || authorizer.database == nil || ctx == nil || tenantID == 0 || userID == 0 ||
		tenant.IsSystemScope(ctx) {
		return false, ErrSupplyChainReadonlyTraceUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return false, ErrSupplyChainReadonlyTraceUnavailable
	}
	var count int64
	if err := authorizer.database.WithContext(ctx).Model(&model.SystemUser{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND enabled = ? AND role IN ?",
			tenantID, userID, 1, true, []string{model.SystemUserRoleAdmin, SupplyChainTraceObserverRole}).
		Count(&count).Error; err != nil {
		return false, ErrSupplyChainReadonlyTraceUnavailable
	}
	return count == 1, nil
}

type supplyChainReadonlyTracePredicate struct {
	condition string
	arguments []any
}

type supplyChainReadonlyTraceRecipientScan struct {
	ID                 uint64    `gorm:"column:id"`
	NotificationID     string    `gorm:"column:notification_id"`
	EmployeeUserID     uint      `gorm:"column:employee_user_id"`
	IdentityVersion    uint      `gorm:"column:identity_version"`
	HasChannelIdentity bool      `gorm:"column:has_channel_identity"`
	CreatedAt          time.Time `gorm:"column:created_at"`
}

type supplyChainReadonlyTraceGroupMemberScan struct {
	GroupID            string    `gorm:"column:group_id"`
	GroupVersion       uint      `gorm:"column:group_version"`
	ChannelAccountID   string    `gorm:"column:channel_account_id"`
	EmployeeUserID     uint      `gorm:"column:employee_user_id"`
	HasChannelIdentity bool      `gorm:"column:has_channel_identity"`
	IdentitySource     string    `gorm:"column:identity_source"`
	CreatedAt          time.Time `gorm:"column:created_at"`
}

type supplyChainReadonlyTraceGroupVersionKey struct {
	groupID string
	version uint
}

func (repository *supplyChainReadonlyTraceRepository) LoadSupplyChainReadonlyTrace(ctx context.Context, tenantID uint, anchor SupplyChainReadonlyTraceAnchor) (*SupplyChainReadonlyTraceSnapshot, error) {
	if repository == nil || repository.database == nil || ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	normalized, err := NormalizeSupplyChainReadonlyTraceAnchor(anchor)
	if err != nil {
		return nil, err
	}
	database := repository.database.WithContext(ctx)

	taskMap := map[string]model.SupplyChainTask{}
	itemMap := map[string]model.SupplyChainItem{}
	revisionMap := map[string][]model.SupplyChainItemRevision{}
	evidenceMap := map[string]model.SupplyChainItemEvidence{}
	pairMap := map[string]model.SupplyChainMatchPair{}
	notificationMap := map[string]model.SupplyChainNotificationEvent{}
	hubMap := map[uint64]model.MessageHub{}
	taskIDs := map[string]struct{}{}
	itemIDs := map[string]struct{}{}
	pairIDs := map[string]struct{}{}
	notificationIDs := map[string]struct{}{}
	hubIDs := map[uint64]struct{}{}
	loadedTaskIDs := map[string]struct{}{}
	loadedItemIDs := map[string]struct{}{}
	loadedRevisionItemIDs := map[string]struct{}{}

	if normalized.TaskID != "" {
		taskIDs[normalized.TaskID] = struct{}{}
	}
	if normalized.ItemID != "" {
		itemIDs[normalized.ItemID] = struct{}{}
	}
	if normalized.PairID != "" {
		pairIDs[normalized.PairID] = struct{}{}
	}
	if normalized.NotificationID != "" {
		notificationIDs[normalized.NotificationID] = struct{}{}
	}
	if normalized.HubID != 0 {
		hubIDs[normalized.HubID] = struct{}{}
	}
	if normalized.MsgID != "" {
		var hubs []model.MessageHub
		if err := database.Model(&model.MessageHub{}).
			Select("id, tenant_id, platform, msg_id, account_id, conversation_id, direction, status, trace_id, created_at").
			Where("tenant_id = ? AND msg_id = ?", tenantID, normalized.MsgID).Find(&hubs).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, hub := range hubs {
			hubMap[uint64(hub.ID)] = hub
			hubIDs[uint64(hub.ID)] = struct{}{}
		}
	}
	if normalized.EventID != "" {
		var tasks []model.SupplyChainTask
		if err := database.Where("tenant_id = ? AND event_id = ?", tenantID, normalized.EventID).Find(&tasks).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, task := range tasks {
			taskMap[task.ID] = task
			taskIDs[task.ID] = struct{}{}
			if task.SystemMessageID != 0 {
				hubIDs[task.SystemMessageID] = struct{}{}
			}
		}
	}

	for iteration := 0; iteration < 8; iteration++ {
		before := len(taskMap) + len(itemMap) + len(pairMap) + len(notificationMap) + len(hubIDs) + len(evidenceMap) + len(taskIDs) + len(itemIDs) + len(pairIDs) + len(notificationIDs)

		missingTaskIDs := supplyChainReadonlyTraceMissingStringIDs(taskIDs, loadedTaskIDs)
		taskPredicates := make([]supplyChainReadonlyTracePredicate, 0, 2)
		if len(missingTaskIDs) > 0 {
			taskPredicates = append(taskPredicates, supplyChainReadonlyTracePredicate{condition: "id IN ?", arguments: []any{missingTaskIDs}})
		}
		if len(hubIDs) > 0 {
			taskPredicates = append(taskPredicates, supplyChainReadonlyTracePredicate{condition: "system_message_id IN ?", arguments: []any{supplyChainReadonlyTraceUint64Keys(hubIDs)}})
		}
		if len(taskPredicates) > 0 {
			var tasks []model.SupplyChainTask
			query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), taskPredicates)
			if err := query.Find(&tasks).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, task := range tasks {
				taskMap[task.ID] = task
				taskIDs[task.ID] = struct{}{}
				loadedTaskIDs[task.ID] = struct{}{}
				if task.SystemMessageID != 0 {
					hubIDs[task.SystemMessageID] = struct{}{}
				}
			}
		}
		if len(taskIDs) > 0 {
			var taskItems []model.SupplyChainTaskItem
			if err := database.Where("tenant_id = ? AND task_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(taskIDs)).Find(&taskItems).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, taskItem := range taskItems {
				if taskItem.ItemID != "" {
					itemIDs[taskItem.ItemID] = struct{}{}
				}
			}
		}
		evidencePredicates := make([]supplyChainReadonlyTracePredicate, 0, 2)
		if len(itemIDs) > 0 {
			evidencePredicates = append(evidencePredicates, supplyChainReadonlyTracePredicate{condition: "item_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(itemIDs)}})
		}
		if len(hubIDs) > 0 {
			evidencePredicates = append(evidencePredicates, supplyChainReadonlyTracePredicate{condition: "system_message_id IN ?", arguments: []any{supplyChainReadonlyTraceUint64Keys(hubIDs)}})
		}
		if len(evidencePredicates) > 0 {
			var evidenceRows []model.SupplyChainItemEvidence
			query := database.Model(&model.SupplyChainItemEvidence{}).
				Select("id, tenant_id, item_id, item_revision, source_type, channel_account_id, conversation_id, system_message_id, external_event_id, supported_field, content_hash, occurred_at, created_at")
			if err := supplyChainReadonlyTraceWhereAny(query.Where("tenant_id = ?", tenantID), evidencePredicates).Find(&evidenceRows).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, evidence := range evidenceRows {
				evidenceMap[evidence.ID] = evidence
				if evidence.ItemID != "" {
					itemIDs[evidence.ItemID] = struct{}{}
				}
				if evidence.SystemMessageID != 0 {
					hubIDs[evidence.SystemMessageID] = struct{}{}
				}
			}
		}
		missingItemIDs := supplyChainReadonlyTraceMissingStringIDs(itemIDs, loadedItemIDs)
		if len(missingItemIDs) > 0 {
			var items []model.SupplyChainItem
			if err := database.Where("tenant_id = ? AND id IN ?", tenantID, missingItemIDs).Find(&items).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, item := range items {
				itemMap[item.ID] = item
				loadedItemIDs[item.ID] = struct{}{}
			}
		}
		missingRevisionItemIDs := supplyChainReadonlyTraceMissingStringIDs(itemIDs, loadedRevisionItemIDs)
		if len(missingRevisionItemIDs) > 0 {
			var revisions []model.SupplyChainItemRevision
			if err := database.Where("tenant_id = ? AND item_id IN ?", tenantID, missingRevisionItemIDs).
				Order("item_id ASC, revision ASC").Find(&revisions).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, revision := range revisions {
				revisionMap[revision.ItemID] = append(revisionMap[revision.ItemID], revision)
				if revision.ExtractionTaskID != "" {
					taskIDs[revision.ExtractionTaskID] = struct{}{}
				}
			}
			for _, itemID := range missingRevisionItemIDs {
				loadedRevisionItemIDs[itemID] = struct{}{}
			}
		}
		pairPredicates := make([]supplyChainReadonlyTracePredicate, 0, 3)
		if len(pairIDs) > 0 {
			pairPredicates = append(pairPredicates, supplyChainReadonlyTracePredicate{condition: "id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(pairIDs)}})
		}
		if len(itemIDs) > 0 {
			itemIDValues := supplyChainReadonlyTraceStringKeys(itemIDs)
			pairPredicates = append(pairPredicates,
				supplyChainReadonlyTracePredicate{condition: "buyer_item_id IN ?", arguments: []any{itemIDValues}},
				supplyChainReadonlyTracePredicate{condition: "seller_item_id IN ?", arguments: []any{itemIDValues}},
			)
		}
		if len(pairPredicates) > 0 {
			var pairs []model.SupplyChainMatchPair
			query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), pairPredicates)
			if err := query.Find(&pairs).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, pair := range pairs {
				pairMap[pair.ID] = pair
				pairIDs[pair.ID] = struct{}{}
				if pair.BuyerItemID != "" {
					itemIDs[pair.BuyerItemID] = struct{}{}
				}
				if pair.SellerItemID != "" {
					itemIDs[pair.SellerItemID] = struct{}{}
				}
			}
		}
		notificationPredicates := make([]supplyChainReadonlyTracePredicate, 0, 2)
		if len(notificationIDs) > 0 {
			notificationPredicates = append(notificationPredicates, supplyChainReadonlyTracePredicate{condition: "id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(notificationIDs)}})
		}
		if len(pairIDs) > 0 {
			notificationPredicates = append(notificationPredicates, supplyChainReadonlyTracePredicate{condition: "pair_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(pairIDs)}})
		}
		if len(notificationPredicates) > 0 {
			var notifications []model.SupplyChainNotificationEvent
			query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), notificationPredicates)
			if err := query.Find(&notifications).Error; err != nil {
				return nil, supplyChainReadonlyTraceUnavailable(err)
			}
			for _, notification := range notifications {
				notificationMap[notification.ID] = notification
				notificationIDs[notification.ID] = struct{}{}
				if notification.PairID != "" {
					pairIDs[notification.PairID] = struct{}{}
				}
			}
		}

		after := len(taskMap) + len(itemMap) + len(pairMap) + len(notificationMap) + len(hubIDs) + len(evidenceMap) + len(taskIDs) + len(itemIDs) + len(pairIDs) + len(notificationIDs)
		if after == before {
			break
		}
	}

	missingHubIDs := make([]uint64, 0, len(hubIDs))
	for hubID := range hubIDs {
		if _, exists := hubMap[hubID]; !exists {
			missingHubIDs = append(missingHubIDs, hubID)
		}
	}
	if len(missingHubIDs) > 0 {
		sort.Slice(missingHubIDs, func(left, right int) bool { return missingHubIDs[left] < missingHubIDs[right] })
		var hubs []model.MessageHub
		if err := database.Model(&model.MessageHub{}).
			Select("id, tenant_id, platform, msg_id, account_id, conversation_id, direction, status, trace_id, created_at").
			Where("tenant_id = ? AND id IN ?", tenantID, missingHubIDs).Find(&hubs).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, hub := range hubs {
			hubMap[uint64(hub.ID)] = hub
		}
	}

	var recipientRows []supplyChainReadonlyTraceRecipientScan
	if len(notificationIDs) > 0 {
		if err := database.Model(&model.SupplyChainNotificationRecipient{}).
			Select("id, notification_id, employee_user_id, identity_version, (channel_identity <> '') AS has_channel_identity, created_at").
			Where("tenant_id = ? AND notification_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(notificationIDs)).
			Order("id ASC").Scan(&recipientRows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
	}
	recipientIDs := make([]uint64, 0, len(recipientRows))
	for _, recipient := range recipientRows {
		recipientIDs = append(recipientIDs, recipient.ID)
	}
	var deliveryRows []model.SupplyChainOutboxDelivery
	if len(recipientIDs) > 0 {
		if err := database.Model(&model.SupplyChainOutboxDelivery{}).
			Select("id, recipient_id, status, attempt_count, failure_code, next_attempt_at, last_attempt_at, created_at, updated_at").
			Where("tenant_id = ? AND recipient_id IN ?", tenantID, recipientIDs).
			Order("id ASC").Find(&deliveryRows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
	}
	deliveryIDs := make([]uint64, 0, len(deliveryRows))
	for _, delivery := range deliveryRows {
		deliveryIDs = append(deliveryIDs, delivery.ID)
	}
	var historyRows []model.SupplyChainOutboxDeliveryHistory
	if len(deliveryIDs) > 0 {
		if err := database.Model(&model.SupplyChainOutboxDeliveryHistory{}).
			Select("id, delivery_id, recipient_id, outcome, previous_status, next_status, attempts, failure_code, audit_action, actor_user_id, occurred_at, created_at").
			Where("tenant_id = ? AND delivery_id IN ?", tenantID, deliveryIDs).
			Order("occurred_at ASC, id ASC").Find(&historyRows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
	}

	accounts := map[string]struct{}{}
	for _, task := range taskMap {
		if task.ChannelAccountID != "" {
			accounts[task.ChannelAccountID] = struct{}{}
		}
	}
	for _, item := range itemMap {
		if item.SourceAccountID != "" {
			accounts[item.SourceAccountID] = struct{}{}
		}
	}
	for _, notification := range notificationMap {
		if notification.ChannelAccountID != "" {
			accounts[notification.ChannelAccountID] = struct{}{}
		}
	}
	for _, evidence := range evidenceMap {
		if evidence.ChannelAccountID != "" {
			accounts[evidence.ChannelAccountID] = struct{}{}
		}
	}
	bindingGroupByAccount := map[string]string{}
	var accountBindings []model.SupplyChainAccountBinding
	if len(accounts) > 0 {
		if err := database.Model(&model.SupplyChainAccountBinding{}).
			Select("channel_account_id, account_group_id, account_group_version").
			Where("tenant_id = ? AND channel_account_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(accounts)).
			Find(&accountBindings).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, binding := range accountBindings {
			if binding.AccountGroupID != "" {
				bindingGroupByAccount[binding.ChannelAccountID] = binding.AccountGroupID
			}
		}
	}
	groupKeys := map[supplyChainReadonlyTraceGroupVersionKey]struct{}{}
	for _, task := range taskMap {
		if task.AccountGroupID != "" && task.AccountGroupVersion > 0 {
			groupKeys[supplyChainReadonlyTraceGroupVersionKey{groupID: task.AccountGroupID, version: task.AccountGroupVersion}] = struct{}{}
		}
	}
	for _, notification := range notificationMap {
		if notification.GroupVersion == 0 {
			continue
		}
		if groupID := bindingGroupByAccount[notification.ChannelAccountID]; groupID != "" {
			groupKeys[supplyChainReadonlyTraceGroupVersionKey{groupID: groupID, version: notification.GroupVersion}] = struct{}{}
		}
	}
	for _, binding := range accountBindings {
		if binding.AccountGroupID != "" && binding.AccountGroupVersion > 0 {
			groupKeys[supplyChainReadonlyTraceGroupVersionKey{groupID: binding.AccountGroupID, version: binding.AccountGroupVersion}] = struct{}{}
		}
	}
	groupMembers := make([]SupplyChainReadonlyTraceGroupMember, 0)
	if len(groupKeys) > 0 {
		groupIDSet := map[string]struct{}{}
		for key := range groupKeys {
			groupIDSet[key.groupID] = struct{}{}
		}
		var memberRows []supplyChainReadonlyTraceGroupMemberScan
		if err := database.Model(&model.SupplyChainAccountGroupSnapshot{}).
			Select("group_id, group_version, channel_account_id, employee_user_id, identity_source, (channel_identity <> '') AS has_channel_identity, created_at").
			Where("tenant_id = ? AND group_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(groupIDSet)).
			Order("group_id ASC, group_version ASC, channel_account_id ASC, employee_user_id ASC").Scan(&memberRows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, member := range memberRows {
			if _, exists := groupKeys[supplyChainReadonlyTraceGroupVersionKey{groupID: member.GroupID, version: member.GroupVersion}]; !exists {
				continue
			}
			groupMembers = append(groupMembers, SupplyChainReadonlyTraceGroupMember{
				GroupID: member.GroupID, GroupVersion: member.GroupVersion, ChannelAccountID: member.ChannelAccountID,
				EmployeeUserID: member.EmployeeUserID, HasChannelIdentity: member.HasChannelIdentity,
				IdentitySource: member.IdentitySource, CreatedAt: member.CreatedAt,
			})
		}
	}

	employeeActionPredicates := make([]supplyChainReadonlyTracePredicate, 0, 3)
	if len(notificationIDs) > 0 {
		employeeActionPredicates = append(employeeActionPredicates, supplyChainReadonlyTracePredicate{condition: "notification_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(notificationIDs)}})
	}
	if len(pairIDs) > 0 {
		employeeActionPredicates = append(employeeActionPredicates, supplyChainReadonlyTracePredicate{condition: "pair_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(pairIDs)}})
	}
	if len(evidenceMap) > 0 {
		evidenceIDSet := map[string]struct{}{}
		for evidenceID := range evidenceMap {
			evidenceIDSet[evidenceID] = struct{}{}
		}
		employeeActionPredicates = append(employeeActionPredicates, supplyChainReadonlyTracePredicate{condition: "evidence_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(evidenceIDSet)}})
	}
	employeeActions := make([]SupplyChainReadonlyTraceEmployeeAction, 0)
	if len(employeeActionPredicates) > 0 {
		var actions []model.SupplyChainEmployeeAction
		query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), employeeActionPredicates).
			Select("id, notification_id, pair_id, actor_user_id, action, before_state, after_state, evidence_id, occurred_at").
			Order("occurred_at ASC, id ASC")
		if err := query.Find(&actions).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, action := range actions {
			employeeActions = append(employeeActions, SupplyChainReadonlyTraceEmployeeAction{
				ID: action.ID, NotificationID: action.NotificationID, PairID: action.PairID,
				ActorUserID: action.ActorUserID, Action: action.Action, BeforeState: action.BeforeState,
				AfterState: action.AfterState, EvidenceID: action.EvidenceID, OccurredAt: action.OccurredAt,
			})
		}
	}

	traceEventPredicates := make([]supplyChainReadonlyTracePredicate, 0, 2)
	if len(taskIDs) > 0 {
		traceEventPredicates = append(traceEventPredicates, supplyChainReadonlyTracePredicate{condition: "task_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(taskIDs)}})
	}
	correlationIDSet := map[string]struct{}{}
	if normalized.EventID != "" {
		correlationIDSet[normalized.EventID] = struct{}{}
	}
	if normalized.MsgID != "" {
		correlationIDSet[normalized.MsgID] = struct{}{}
	}
	for _, task := range taskMap {
		if task.EventID != "" {
			correlationIDSet[task.EventID] = struct{}{}
		}
		correlationIDSet[task.ID] = struct{}{}
	}
	if len(correlationIDSet) > 0 {
		traceEventPredicates = append(traceEventPredicates, supplyChainReadonlyTracePredicate{condition: "correlation_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(correlationIDSet)}})
	}
	traceEvents := make([]SupplyChainReadonlyTraceTraceEvent, 0)
	if len(traceEventPredicates) > 0 {
		var events []model.SupplyChainTraceEvent
		query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), traceEventPredicates).
			Select("id, correlation_id, task_id, node, state, failure_code, elapsed_ms, created_at").
			Order("created_at ASC, id ASC")
		if err := query.Find(&events).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, event := range events {
			traceEvents = append(traceEvents, SupplyChainReadonlyTraceTraceEvent{
				ID: event.ID, CorrelationID: event.CorrelationID, TaskID: event.TaskID,
				Node: event.Node, State: event.State, FailureCode: event.FailureCode,
				ElapsedMS: event.ElapsedMS, CreatedAt: event.CreatedAt,
			})
		}
	}

	messageTracePredicates := make([]supplyChainReadonlyTracePredicate, 0, 3)
	hubMsgIDs := map[string]struct{}{}
	hubConversationIDs := map[string]struct{}{}
	hubTraceIDs := map[string]struct{}{}
	for _, hub := range hubMap {
		if hub.MsgID != "" {
			hubMsgIDs[hub.MsgID] = struct{}{}
		}
		if hub.ConversationID != "" {
			hubConversationIDs[hub.ConversationID] = struct{}{}
		}
		if hub.TraceID != "" {
			hubTraceIDs[hub.TraceID] = struct{}{}
		}
	}
	for _, evidence := range evidenceMap {
		if evidence.ConversationID != "" {
			hubConversationIDs[evidence.ConversationID] = struct{}{}
		}
	}
	if len(hubMsgIDs) > 0 {
		messageTracePredicates = append(messageTracePredicates, supplyChainReadonlyTracePredicate{condition: "msg_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(hubMsgIDs)}})
	}
	if len(hubConversationIDs) > 0 {
		messageTracePredicates = append(messageTracePredicates, supplyChainReadonlyTracePredicate{condition: "conversation_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(hubConversationIDs)}})
	}
	if len(hubTraceIDs) > 0 {
		messageTracePredicates = append(messageTracePredicates, supplyChainReadonlyTracePredicate{condition: "trace_id IN ?", arguments: []any{supplyChainReadonlyTraceStringKeys(hubTraceIDs)}})
	}
	messageTraces := make([]SupplyChainReadonlyTraceMessageTrace, 0)
	if len(messageTracePredicates) > 0 {
		var traces []model.MessageTrace
		query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), messageTracePredicates).
			Select("id, trace_id, conversation_id, account_id, channel, node, node_order, direction, msg_id, duration_ms, status, started_at, completed_at, created_at").
			Order("created_at ASC, id ASC").Limit(500)
		if err := query.Find(&traces).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, trace := range traces {
			messageTraces = append(messageTraces, SupplyChainReadonlyTraceMessageTrace{
				ID: trace.ID, TraceID: trace.TraceID, ConversationID: trace.ConversationID,
				AccountID: trace.AccountID, Channel: trace.Channel, Node: trace.Node,
				NodeOrder: trace.NodeOrder, Direction: trace.Direction, MsgID: trace.MsgID,
				DurationMs: trace.DurationMs, Status: trace.Status, StartedAt: trace.StartedAt,
				CompletedAt: trace.CompletedAt, CreatedAt: trace.CreatedAt,
			})
		}
	}

	audits := make([]SupplyChainReadonlyTraceAudit, 0)
	scopeIDSet := map[string]struct{}{}
	for _, task := range taskMap {
		if task.AuthorizationID != "" {
			scopeIDSet[task.AuthorizationID] = struct{}{}
		}
	}
	for _, pair := range pairMap {
		if pair.MatchScopeID != nil && *pair.MatchScopeID != "" {
			scopeIDSet[*pair.MatchScopeID] = struct{}{}
		}
	}
	if len(scopeIDSet) > 0 {
		var rows []model.SupplyChainMatchScopeAuditEvent
		if err := database.Model(&model.SupplyChainMatchScopeAuditEvent{}).
			Select("id, authorization_id, group_id, actor_user_id, action, scope_version, group_version, occurred_at").
			Where("tenant_id = ? AND authorization_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(scopeIDSet)).
			Order("occurred_at ASC, id ASC").Find(&rows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, row := range rows {
			audits = append(audits, SupplyChainReadonlyTraceAudit{
				Category: "scope", ID: row.ID, Action: row.Action, ActorUserID: row.ActorUserID,
				AuthorizationID: row.AuthorizationID, GroupID: row.GroupID,
				ScopeVersion: row.ScopeVersion, GroupVersion: row.GroupVersion, OccurredAt: row.OccurredAt,
			})
		}
	}
	groupIDSet := map[string]struct{}{}
	for key := range groupKeys {
		groupIDSet[key.groupID] = struct{}{}
	}
	for _, task := range taskMap {
		if task.AccountGroupID != "" {
			groupIDSet[task.AccountGroupID] = struct{}{}
		}
	}
	for _, bindingGroupID := range bindingGroupByAccount {
		if bindingGroupID != "" {
			groupIDSet[bindingGroupID] = struct{}{}
		}
	}
	if len(groupIDSet) > 0 {
		var rows []model.SupplyChainAccountGroupAudit
		if err := database.Model(&model.SupplyChainAccountGroupAudit{}).
			Select("id, group_id, actor_user_id, action, old_group_version, new_group_version, created_at").
			Where("tenant_id = ? AND group_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(groupIDSet)).
			Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, row := range rows {
			audits = append(audits, SupplyChainReadonlyTraceAudit{
				Category: "group", ID: strconv.FormatUint(row.ID, 10), Action: row.Action,
				ActorUserID: row.ActorUserID, GroupID: row.GroupID,
				OldVersion: row.OldGroupVersion, NewVersion: row.NewGroupVersion, OccurredAt: row.CreatedAt,
			})
		}
	}
	configPredicates := make([]supplyChainReadonlyTracePredicate, 0, 2)
	agentIDSet := map[string]struct{}{}
	for _, task := range taskMap {
		if task.AgentID != 0 {
			agentIDSet[strconv.FormatUint(task.AgentID, 10)] = struct{}{}
		}
	}
	if len(agentIDSet) > 0 {
		configPredicates = append(configPredicates, supplyChainReadonlyTracePredicate{
			condition: "entity_type = ? AND entity_id IN ?", arguments: []any{"agent", supplyChainReadonlyTraceStringKeys(agentIDSet)},
		})
	}
	if len(accounts) > 0 {
		configPredicates = append(configPredicates, supplyChainReadonlyTracePredicate{
			condition: "entity_type = ? AND entity_id IN ?", arguments: []any{"binding", supplyChainReadonlyTraceStringKeys(accounts)},
		})
	}
	if len(configPredicates) > 0 {
		var rows []model.SupplyChainConfigAudit
		query := supplyChainReadonlyTraceWhereAny(database.Where("tenant_id = ?", tenantID), configPredicates).
			Select("id, entity_type, entity_id, actor_user_id, action, old_version, new_version, created_at").
			Order("created_at ASC, id ASC")
		if err := query.Find(&rows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, row := range rows {
			audits = append(audits, SupplyChainReadonlyTraceAudit{
				Category: "config", ID: strconv.FormatUint(row.ID, 10), Action: row.Action,
				ActorUserID: row.ActorUserID, EntityType: row.EntityType, EntityID: row.EntityID,
				OldVersion: row.OldVersion, NewVersion: row.NewVersion, OccurredAt: row.CreatedAt,
			})
		}
	}
	templateVersions := map[uint]struct{}{}
	for _, notification := range notificationMap {
		if notification.TemplateVersion > 0 {
			templateVersions[notification.TemplateVersion] = struct{}{}
		}
	}
	if len(templateVersions) > 0 {
		versionValues := make([]uint, 0, len(templateVersions))
		for version := range templateVersions {
			versionValues = append(versionValues, version)
		}
		sort.Slice(versionValues, func(left, right int) bool { return versionValues[left] < versionValues[right] })
		var rows []model.SupplyChainNotificationTemplateRelease
		if err := database.Model(&model.SupplyChainNotificationTemplateRelease{}).
			Select("id, template_key, action, from_version, to_version, actor_user_id, created_at").
			Where("tenant_id = ? AND (from_version IN ? OR to_version IN ?)", tenantID, versionValues, versionValues).
			Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, row := range rows {
			audits = append(audits, SupplyChainReadonlyTraceAudit{
				Category: "template", ID: row.ID, Action: row.Action, ActorUserID: row.ActorUserID,
				TemplateKey: row.TemplateKey, FromVersion: row.FromVersion, ToVersion: row.ToVersion,
				OccurredAt: row.CreatedAt,
			})
		}
	}
	operationIDSet := map[string]struct{}{}
	for _, value := range []string{normalized.EventID, normalized.MsgID, normalized.TaskID, normalized.ItemID, normalized.PairID, normalized.NotificationID} {
		if value != "" {
			operationIDSet[value] = struct{}{}
		}
	}
	if normalized.HubID != 0 {
		operationIDSet[strconv.FormatUint(normalized.HubID, 10)] = struct{}{}
	}
	for _, task := range taskMap {
		operationIDSet[task.ID] = struct{}{}
		if task.EventID != "" {
			operationIDSet[task.EventID] = struct{}{}
		}
	}
	for itemID := range itemMap {
		operationIDSet[itemID] = struct{}{}
	}
	for pairID := range pairMap {
		operationIDSet[pairID] = struct{}{}
	}
	for notificationID := range notificationMap {
		operationIDSet[notificationID] = struct{}{}
	}
	for evidenceID := range evidenceMap {
		operationIDSet[evidenceID] = struct{}{}
	}
	for hubID := range hubIDs {
		operationIDSet[strconv.FormatUint(hubID, 10)] = struct{}{}
	}
	if len(operationIDSet) > 0 {
		var rows []model.OperationLog
		if err := database.Model(&model.OperationLog{}).
			Select("id, user_id, action, module, resource, resource_id, created_at").
			Where("tenant_id = ? AND resource_id IN ?", tenantID, supplyChainReadonlyTraceStringKeys(operationIDSet)).
			Order("created_at ASC, id ASC").Limit(200).Find(&rows).Error; err != nil {
			return nil, supplyChainReadonlyTraceUnavailable(err)
		}
		for _, row := range rows {
			audits = append(audits, SupplyChainReadonlyTraceAudit{
				Category: "operation", ID: strconv.FormatUint(uint64(row.ID), 10), Action: row.Action,
				ActorUserID: row.UserID, Module: row.Module, Resource: row.Resource,
				ResourceID: row.ResourceID, OccurredAt: row.CreatedAt,
			})
		}
	}
	sort.Slice(audits, func(left, right int) bool {
		if !audits[left].OccurredAt.Equal(audits[right].OccurredAt) {
			return audits[left].OccurredAt.Before(audits[right].OccurredAt)
		}
		if audits[left].Category != audits[right].Category {
			return audits[left].Category < audits[right].Category
		}
		return audits[left].ID < audits[right].ID
	})

	if len(taskMap) == 0 && len(hubMap) == 0 && len(itemMap) == 0 && len(pairMap) == 0 &&
		len(notificationMap) == 0 && len(employeeActions) == 0 && len(traceEvents) == 0 {
		return nil, ErrSupplyChainReadonlyTraceNotFound
	}

	snapshot := &SupplyChainReadonlyTraceSnapshot{
		Anchor:          normalized,
		Tasks:           make([]SupplyChainReadonlyTraceTask, 0, len(taskMap)),
		MessageHubs:     make([]SupplyChainReadonlyTraceHub, 0, len(hubMap)),
		Items:           make([]SupplyChainReadonlyTraceItem, 0, len(itemMap)),
		Pairs:           make([]SupplyChainReadonlyTracePair, 0, len(pairMap)),
		Notifications:   make([]SupplyChainReadonlyTraceNotification, 0, len(notificationMap)),
		GroupMembers:    groupMembers,
		EmployeeActions: employeeActions,
		TraceEvents:     traceEvents,
		MessageTraces:   messageTraces,
		Audits:          audits,
	}
	taskKeys := supplyChainReadonlyTraceTaskKeys(taskMap)
	for _, taskID := range taskKeys {
		task := taskMap[taskID]
		snapshot.Tasks = append(snapshot.Tasks, SupplyChainReadonlyTraceTask{
			ID: task.ID, EventID: task.EventID, HubID: task.SystemMessageID,
			ChannelAccountID: task.ChannelAccountID, AgentID: task.AgentID,
			ConfigurationVersion: task.ConfigurationVersion, AuthorizationID: task.AuthorizationID,
			AuthorizationVersion: task.AuthorizationVersion, AccountGroupID: task.AccountGroupID,
			AccountGroupVersion: task.AccountGroupVersion, Status: task.Status, Attempts: task.Attempts,
			FailureCode: task.FailureCode, LeaseUntil: task.LeaseUntil,
			CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
		})
	}
	hubKeys := supplyChainReadonlyTraceUint64Keys(hubIDs)
	for _, hubID := range hubKeys {
		hub, exists := hubMap[hubID]
		if !exists {
			continue
		}
		snapshot.MessageHubs = append(snapshot.MessageHubs, SupplyChainReadonlyTraceHub{
			ID: hub.ID, Platform: hub.Platform, MsgID: hub.MsgID, AccountID: hub.AccountID,
			ConversationID: hub.ConversationID, Direction: hub.Direction, Status: hub.Status,
			TraceID: hub.TraceID, CreatedAt: hub.CreatedAt,
		})
	}
	evidenceByItem := map[string][]model.SupplyChainItemEvidence{}
	for _, evidence := range evidenceMap {
		evidenceByItem[evidence.ItemID] = append(evidenceByItem[evidence.ItemID], evidence)
	}
	itemKeys := supplyChainReadonlyTraceItemKeys(itemMap)
	for _, itemID := range itemKeys {
		item := itemMap[itemID]
		revisions := append([]model.SupplyChainItemRevision(nil), revisionMap[itemID]...)
		sort.Slice(revisions, func(left, right int) bool { return revisions[left].Revision < revisions[right].Revision })
		itemRow := SupplyChainReadonlyTraceItem{
			ID: item.ID, Role: item.Role, Status: item.Status, SourceAccountID: item.SourceAccountID,
			PrincipalType: item.PrincipalType, CurrentRevision: item.CurrentRevision,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
			Revisions: make([]SupplyChainReadonlyTraceRevision, 0, len(revisions)),
			Evidence:  make([]SupplyChainReadonlyTraceEvidence, 0, len(evidenceByItem[itemID])),
		}
		for _, revision := range revisions {
			itemRow.Revisions = append(itemRow.Revisions, SupplyChainReadonlyTraceRevision{
				ItemID: revision.ItemID, Revision: revision.Revision, ExtractionTaskID: revision.ExtractionTaskID,
				ModelVersion: revision.ModelVersion, ManualSource: revision.ManualSource,
				ContentHash: revision.ContentHash, CreatedAt: revision.CreatedAt,
			})
		}
		itemEvidence := append([]model.SupplyChainItemEvidence(nil), evidenceByItem[itemID]...)
		sort.Slice(itemEvidence, func(left, right int) bool {
			if itemEvidence[left].ItemRevision != itemEvidence[right].ItemRevision {
				return itemEvidence[left].ItemRevision < itemEvidence[right].ItemRevision
			}
			return itemEvidence[left].ID < itemEvidence[right].ID
		})
		for _, evidence := range itemEvidence {
			itemRow.Evidence = append(itemRow.Evidence, SupplyChainReadonlyTraceEvidence{
				ID: evidence.ID, ItemID: evidence.ItemID, ItemRevision: evidence.ItemRevision,
				SourceType: evidence.SourceType, ChannelAccountID: evidence.ChannelAccountID,
				ConversationID: evidence.ConversationID, SystemMessageID: evidence.SystemMessageID,
				ExternalEventID: evidence.ExternalEventID, SupportedField: evidence.SupportedField,
				ContentHash: evidence.ContentHash, OccurredAt: evidence.OccurredAt, CreatedAt: evidence.CreatedAt,
			})
		}
		snapshot.Items = append(snapshot.Items, itemRow)
	}
	pairKeys := supplyChainReadonlyTracePairKeys(pairMap)
	for _, pairID := range pairKeys {
		pair := pairMap[pairID]
		snapshot.Pairs = append(snapshot.Pairs, SupplyChainReadonlyTracePair{
			ID: pair.ID, BuyerItemID: pair.BuyerItemID, BuyerRevision: pair.BuyerRevision,
			SellerItemID: pair.SellerItemID, SellerRevision: pair.SellerRevision,
			MatchScopeID: pair.MatchScopeID, MatchScopeVersion: pair.MatchScopeVersion,
			FitClass: pair.FitClass, Status: pair.Status, InvalidatedAt: pair.InvalidatedAt,
			CreatedAt: pair.CreatedAt, UpdatedAt: pair.UpdatedAt,
		})
	}
	recipientsByNotification := map[string][]SupplyChainReadonlyTraceRecipient{}
	for _, recipient := range recipientRows {
		recipientsByNotification[recipient.NotificationID] = append(recipientsByNotification[recipient.NotificationID], SupplyChainReadonlyTraceRecipient{
			ID: recipient.ID, NotificationID: recipient.NotificationID, EmployeeUserID: recipient.EmployeeUserID,
			IdentityVersion: recipient.IdentityVersion, HasChannelIdentity: recipient.HasChannelIdentity, CreatedAt: recipient.CreatedAt,
		})
	}
	deliveriesByRecipient := map[uint64][]SupplyChainReadonlyTraceDelivery{}
	for _, delivery := range deliveryRows {
		deliveriesByRecipient[delivery.RecipientID] = append(deliveriesByRecipient[delivery.RecipientID], SupplyChainReadonlyTraceDelivery{
			ID: delivery.ID, RecipientID: delivery.RecipientID, Status: delivery.Status,
			AttemptCount: delivery.AttemptCount, FailureCode: delivery.FailureCode,
			NextAttemptAt: delivery.NextAttemptAt, LastAttemptAt: delivery.LastAttemptAt,
			CreatedAt: delivery.CreatedAt, UpdatedAt: delivery.UpdatedAt,
		})
	}
	historyByDelivery := map[uint64][]SupplyChainReadonlyTraceDeliveryHistory{}
	for _, history := range historyRows {
		historyByDelivery[history.DeliveryID] = append(historyByDelivery[history.DeliveryID], SupplyChainReadonlyTraceDeliveryHistory{
			ID: history.ID, DeliveryID: history.DeliveryID, RecipientID: history.RecipientID,
			Outcome: history.Outcome, PreviousStatus: history.PreviousStatus, NextStatus: history.NextStatus,
			Attempts: history.Attempts, FailureCode: history.FailureCode, AuditAction: history.AuditAction,
			ActorUserID: history.ActorUserID, OccurredAt: history.OccurredAt, CreatedAt: history.CreatedAt,
		})
	}
	notificationKeys := supplyChainReadonlyTraceNotificationKeys(notificationMap)
	for _, notificationID := range notificationKeys {
		notification := notificationMap[notificationID]
		row := SupplyChainReadonlyTraceNotification{
			ID: notification.ID, PairID: notification.PairID, ChannelAccountID: notification.ChannelAccountID,
			GroupVersion: notification.GroupVersion, ViewLevel: notification.ViewLevel,
			TemplateVersion: notification.TemplateVersion, Status: notification.Status,
			CreatedAt:  notification.CreatedAt,
			Recipients: recipientsByNotification[notificationID],
			Deliveries: make([]SupplyChainReadonlyTraceDelivery, 0),
			History:    make([]SupplyChainReadonlyTraceDeliveryHistory, 0),
		}
		for _, recipient := range row.Recipients {
			deliveries := deliveriesByRecipient[recipient.ID]
			row.Deliveries = append(row.Deliveries, deliveries...)
			for _, delivery := range deliveries {
				row.History = append(row.History, historyByDelivery[delivery.ID]...)
			}
		}
		snapshot.Notifications = append(snapshot.Notifications, row)
	}
	return snapshot, nil
}

func supplyChainReadonlyTraceUnavailable(err error) error {
	if err == nil {
		return ErrSupplyChainReadonlyTraceUnavailable
	}
	return fmt.Errorf("%w: %v", ErrSupplyChainReadonlyTraceUnavailable, err)
}

func supplyChainReadonlyTraceWhereAny(query *gorm.DB, predicates []supplyChainReadonlyTracePredicate) *gorm.DB {
	conditions := make([]string, 0, len(predicates))
	arguments := make([]any, 0, len(predicates)*2)
	for _, predicate := range predicates {
		if predicate.condition == "" {
			continue
		}
		conditions = append(conditions, "("+predicate.condition+")")
		arguments = append(arguments, predicate.arguments...)
	}
	if len(conditions) == 0 {
		return query.Where("1 = 0")
	}
	return query.Where(strings.Join(conditions, " OR "), arguments...)
}

func supplyChainReadonlyTraceStringKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func supplyChainReadonlyTraceUint64Keys(set map[uint64]struct{}) []uint64 {
	keys := make([]uint64, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(left, right int) bool { return keys[left] < keys[right] })
	return keys
}

func supplyChainReadonlyTraceMissingStringIDs(required, loaded map[string]struct{}) []string {
	missing := make([]string, 0)
	for id := range required {
		if _, exists := loaded[id]; !exists {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	return missing
}

func supplyChainReadonlyTraceTaskKeys(values map[string]model.SupplyChainTask) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func supplyChainReadonlyTraceItemKeys(values map[string]model.SupplyChainItem) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func supplyChainReadonlyTracePairKeys(values map[string]model.SupplyChainMatchPair) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func supplyChainReadonlyTraceNotificationKeys(values map[string]model.SupplyChainNotificationEvent) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
