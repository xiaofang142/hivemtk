package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var (
	ErrSupplyChainNotificationDetailUnavailable = errors.New("supply-chain notification detail unavailable")
	ErrSupplyChainNotificationDetailForbidden   = errors.New("supply-chain notification detail forbidden")
)

type SupplyChainNotificationDetailQuery struct {
	TenantID       uint
	NotificationID string
	RecipientID    uint64
	EmployeeUserID uint
}

type SupplyChainNotificationDetailSource struct {
	EvidenceID      string
	AccountID       string
	SourceType      string
	SessionID       string
	MessageID       string
	ExternalEventID string
	AuthorID        string
	AuthorName      string
	OccurredAt      time.Time
	ContentHash     string
	SupportedField  string
	Excerpt         string
}

type SupplyChainNotificationDetailSide struct {
	TenantID         uint
	CustomerID       string
	CustomerName     string
	Channel          string
	AccountID        string
	AccountName      string
	Role             string
	ItemID           string
	ItemName         string
	Specification    string
	Price            string
	TimeLocation     string
	ItemStatus       string
	Historical       bool
	GroupID          string
	GroupVersion     uint64
	CurrentMember    bool
	Sources          []SupplyChainNotificationDetailSource
	storedCustomerID string
}

type SupplyChainNotificationDetailEmployeeAction struct {
	ID          string
	Action      string
	BeforeState string
	AfterState  string
	Reason      string
	OccurredAt  time.Time
}

type SupplyChainNotificationDetailRecord struct {
	TenantID          uint
	EventID           string
	RecipientID       uint64
	EmployeeUserID    uint
	EventStatus       string
	EventViewLevel    string
	TemplateVersion   uint32
	GroupVersion      uint64
	PairID            string
	PairStatus        string
	FitClass          string
	QualificationJSON string
	PriceReason       string
	MatchScopeID      string
	MatchScopeVersion uint64
	MatchExists       *bool
	MatchCount        *uint64
	Buyer             SupplyChainNotificationDetailSide
	Seller            SupplyChainNotificationDetailSide
	EmployeeState     string
	NotificationRead  bool
	EmployeeTimeline  []SupplyChainNotificationDetailEmployeeAction
}

type SupplyChainNotificationDetailRepository interface {
	LoadSupplyChainNotificationDetail(context.Context, SupplyChainNotificationDetailQuery) (*SupplyChainNotificationDetailRecord, error)
}

type supplyChainNotificationDetailRepository struct {
	database *gorm.DB
}

func NewSupplyChainNotificationDetailRepository() SupplyChainNotificationDetailRepository {
	return NewSupplyChainNotificationDetailRepositoryWithDB(_db.GetDB())
}

func NewSupplyChainNotificationDetailRepositoryWithDB(database *gorm.DB) SupplyChainNotificationDetailRepository {
	return &supplyChainNotificationDetailRepository{database: database}
}

func (repository *supplyChainNotificationDetailRepository) LoadSupplyChainNotificationDetail(ctx context.Context, query SupplyChainNotificationDetailQuery) (*SupplyChainNotificationDetailRecord, error) {
	if repository == nil || repository.database == nil || !supplyChainNotificationDetailTenantAllowed(ctx, query.TenantID) ||
		strings.TrimSpace(query.NotificationID) == "" || query.RecipientID == 0 || query.EmployeeUserID == 0 {
		return nil, ErrSupplyChainNotificationDetailUnavailable
	}
	notificationID := strings.TrimSpace(query.NotificationID)
	var event model.SupplyChainNotificationEvent
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", query.TenantID, notificationID).First(&event).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainNotificationDetailForbidden
		}
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if event.TenantID != query.TenantID || event.ID != notificationID || strings.TrimSpace(event.PairID) == "" ||
		strings.TrimSpace(event.ChannelAccountID) == "" || event.GroupVersion == 0 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	var recipient model.SupplyChainNotificationRecipient
	if err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND notification_id = ? AND employee_user_id = ?",
			query.TenantID, query.RecipientID, notificationID, query.EmployeeUserID).
		First(&recipient).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainNotificationDetailForbidden
		}
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if recipient.TenantID != query.TenantID || recipient.ID != query.RecipientID || recipient.NotificationID != notificationID ||
		recipient.EmployeeUserID != query.EmployeeUserID || strings.TrimSpace(recipient.ChannelIdentity) == "" || recipient.IdentityVersion == 0 {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	var pair model.SupplyChainMatchPair
	if err := repository.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", query.TenantID, event.PairID).First(&pair).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainNotificationDetailForbidden
		}
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if !supplyChainNotificationDetailPairActive(pair, query.TenantID, event.PairID) {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	buyer, err := loadSupplyChainNotificationDetailSide(ctx, repository.database, query.TenantID, pair.BuyerItemID, pair.BuyerRevision, model.SupplyChainRoleBuyer, query.EmployeeUserID, recipient.ChannelIdentity, event.Channel)
	if err != nil {
		return nil, err
	}
	seller, err := loadSupplyChainNotificationDetailSide(ctx, repository.database, query.TenantID, pair.SellerItemID, pair.SellerRevision, model.SupplyChainRoleSeller, query.EmployeeUserID, recipient.ChannelIdentity, event.Channel)
	if err != nil {
		return nil, err
	}
	if buyer.GroupID == seller.GroupID && buyer.GroupVersion != seller.GroupVersion {
		return nil, ErrSupplyChainNotificationDetailForbidden
	}
	if err := verifySupplyChainNotificationDetailScope(ctx, repository.database, query.TenantID, pair, buyer, seller); err != nil {
		return nil, err
	}
	if err := verifySupplyChainNotificationDetailEventSide(event, buyer, seller); err != nil {
		return nil, err
	}
	matchScopeID := ""
	if pair.MatchScopeID != nil {
		matchScopeID = strings.TrimSpace(*pair.MatchScopeID)
	}
	matchScopeVersion := uint64(0)
	if pair.MatchScopeVersion != nil {
		matchScopeVersion = uint64(*pair.MatchScopeVersion)
	}
	pairExists := true
	notificationMatchCount := uint64(1)
	employeeState, notificationRead, employeeTimeline, err := loadSupplyChainNotificationDetailEmployeeState(
		ctx, repository.database, query.TenantID, event.ID, recipient.EmployeeUserID, buyer, seller,
	)
	if err != nil {
		return nil, err
	}
	return &SupplyChainNotificationDetailRecord{
		TenantID: query.TenantID, EventID: event.ID, RecipientID: recipient.ID, EmployeeUserID: recipient.EmployeeUserID,
		EventStatus: strings.TrimSpace(event.Status), EventViewLevel: strings.TrimSpace(event.ViewLevel),
		TemplateVersion: uint32(event.TemplateVersion), GroupVersion: uint64(event.GroupVersion),
		PairID: pair.ID, PairStatus: strings.TrimSpace(pair.Status), FitClass: strings.TrimSpace(pair.FitClass),
		QualificationJSON: strings.TrimSpace(pair.QualificationJSON), PriceReason: strings.TrimSpace(pair.PriceReason),
		MatchScopeID: matchScopeID, MatchScopeVersion: matchScopeVersion,
		MatchExists: &pairExists, MatchCount: &notificationMatchCount,
		Buyer: buyer, Seller: seller,
		EmployeeState: employeeState, NotificationRead: notificationRead, EmployeeTimeline: employeeTimeline,
	}, nil
}

func loadSupplyChainNotificationDetailEmployeeState(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	notificationID string,
	viewerUserID uint,
	buyer SupplyChainNotificationDetailSide,
	seller SupplyChainNotificationDetailSide,
) (string, bool, []SupplyChainNotificationDetailEmployeeAction, error) {
	canonicalCustomerIDs := make(map[string]bool, 2)
	customerAliases := make(map[string]bool, 8)
	for _, side := range []SupplyChainNotificationDetailSide{buyer, seller} {
		sideCustomerID := strings.TrimSpace(side.CustomerID)
		appendSupplyChainEmployeeCustomerAlias(customerAliases, sideCustomerID)
		appendSupplyChainEmployeeCustomerAlias(customerAliases, side.storedCustomerID)
		if sideCustomerID == "" {
			continue
		}
		canonicalCustomerIDs[sideCustomerID] = true
		originIDs, err := supplyChainCustomerOriginIDs(ctx, database, tenantID, sideCustomerID)
		if err != nil {
			return "", false, nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		for _, originID := range originIDs {
			appendSupplyChainEmployeeCustomerAlias(customerAliases, originID)
		}
		storedAliases, err := supplyChainQueryCustomerStoredAliases(ctx, database, tenantID, []string{sideCustomerID})
		if err != nil {
			return "", false, nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
		for _, alias := range storedAliases {
			appendSupplyChainEmployeeCustomerAlias(customerAliases, alias)
		}
		var customer model.Customer
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, sideCustomerID).First(&customer).Error; err == nil {
			unifiedID := strings.TrimSpace(customer.UnifiedID)
			if separator := strings.Index(unifiedID, ":"); separator >= 0 && separator+1 < len(unifiedID) {
				appendSupplyChainEmployeeCustomerAlias(customerAliases, unifiedID[separator+1:])
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
		}
	}
	var actions []model.SupplyChainEmployeeAction
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND notification_id = ?", tenantID, notificationID).
		Order("occurred_at ASC").Order("id ASC").
		Find(&actions).Error; err != nil {
		return "", false, nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	state := "unhandled"
	notificationRead := false
	timeline := make([]SupplyChainNotificationDetailEmployeeAction, 0)
	for _, action := range actions {
		customerID := strings.TrimSpace(action.CustomerID)
		matchesLead := customerAliases[customerID]
		if !matchesLead && customerID != "" {
			resolved, resolveErr := resolveSupplyChainCustomerByIDLookup(ctx, database, tenantID, customerID)
			if resolveErr == nil && resolved != nil && canonicalCustomerIDs[resolved.ID] {
				matchesLead = true
			} else if resolveErr != nil && errors.Is(resolveErr, ErrSupplyChainNotificationDetailUnavailable) {
				return "", false, nil, resolveErr
			}
		}
		if !matchesLead {
			continue
		}
		if action.Action == "read" && action.ActorUserID == viewerUserID {
			notificationRead = true
		}
		if action.ActorUserID == viewerUserID {
			timeline = append(timeline, SupplyChainNotificationDetailEmployeeAction{
				ID: action.ID, Action: action.Action, BeforeState: action.BeforeState,
				AfterState: action.AfterState, Reason: action.Reason, OccurredAt: action.OccurredAt,
			})
		}
		switch action.Action {
		case "read", "opened", "source_clicked", "evidence_accessed", "delivered":
			continue
		}
		state = strings.TrimSpace(action.AfterState)
		if state == "" {
			state = "unhandled"
		}
	}
	return state, notificationRead, timeline, nil
}

func appendSupplyChainEmployeeCustomerAlias(aliases map[string]bool, customerID string) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return
	}
	aliases[customerID] = true
}

func supplyChainNotificationDetailTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	current, ok := tenant.FromContext(ctx)
	return ok && current != 0 && current == tenantID
}

func supplyChainNotificationDetailPairActive(pair model.SupplyChainMatchPair, tenantID uint, expectedID string) bool {
	if pair.TenantID != tenantID || pair.ID != expectedID || pair.InvalidatedAt != nil ||
		strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 ||
		pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 {
		return false
	}
	switch pair.Status {
	case "pending", "notified", "accepted":
		return true
	default:
		return false
	}
}

func loadSupplyChainNotificationDetailSide(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	itemID string,
	revision uint,
	role string,
	employeeUserID uint,
	recipientIdentity string,
	recipientChannel string,
) (SupplyChainNotificationDetailSide, error) {
	var item model.SupplyChainItem
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if item.TenantID != tenantID || item.ID != itemID || item.Role != role ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	itemStatus := strings.TrimSpace(item.Status)
	now := time.Now().UTC()
	historical := itemStatus != model.SupplyChainStatusActive || SupplyChainItemVisibleRevision(item) != revision ||
		(item.ValidFrom != nil && now.Before(*item.ValidFrom)) ||
		(item.ValidUntil != nil && !now.Before(*item.ValidUntil))
	var revisionRow model.SupplyChainItemRevision
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, revision).
		First(&revisionRow).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if revisionRow.TenantID != tenantID || revisionRow.ItemID != itemID || revisionRow.Revision != revision {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	customer, err := resolveSupplyChainCustomerForItem(ctx, database, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
	if err != nil {
		return SupplyChainNotificationDetailSide{}, err
	}
	accountID := strings.TrimSpace(item.SourceAccountID)
	var binding model.SupplyChainAccountBinding
	if err := database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&binding).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if binding.TenantID != tenantID || binding.ChannelAccountID != accountID || !binding.Enabled || binding.Version == 0 ||
		strings.TrimSpace(binding.AccountGroupID) == "" || binding.AccountGroupVersion == 0 || binding.AgentID == 0 {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	var agent model.SupplyChainAgent
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).
		First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if agent.TenantID != tenantID || agent.ID != binding.AgentID || agent.Version == 0 {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := database.WithContext(ctx).Where("tenant_id = ? AND group_id = ?", tenantID, binding.AccountGroupID).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if group.TenantID != tenantID || group.GroupID != binding.AccountGroupID || group.Version == 0 || group.Version != binding.AccountGroupVersion {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&assignment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if assignment.TenantID != tenantID || assignment.ChannelAccountID != accountID || assignment.GroupID != group.GroupID || assignment.GroupVersion != group.Version {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	currentMember := false
	if IsSupplyChainAutoGroupIDForTenant(tenantID, group.GroupID) {
		matched, ownerErr := supplyChainOwnerSnapshotContains(ctx, database, tenantID, accountID, group.GroupID, group.Version, employeeUserID, recipientChannel, recipientIdentity)
		if ownerErr != nil {
			return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, ownerErr)
		}
		currentMember = matched
	} else {
		var snapshot model.SupplyChainAccountGroupSnapshot
		snapshotErr := database.WithContext(ctx).
			Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ? AND employee_user_id = ? AND channel_identity = ? AND LOWER(identity_source) = ?",
				tenantID, accountID, group.GroupID, group.Version, employeeUserID, recipientIdentity, strings.ToLower(strings.TrimSpace(recipientChannel))).
			First(&snapshot).Error
		if snapshotErr == nil {
			currentMember = snapshot.EmployeeUserID == employeeUserID && snapshot.ChannelIdentity == recipientIdentity
		} else if !errors.Is(snapshotErr, gorm.ErrRecordNotFound) {
			return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, snapshotErr)
		}
	}
	accountName, channelName, err := loadSupplyChainNotificationDetailAccountDisplay(ctx, database, tenantID, accountID)
	if err != nil {
		return SupplyChainNotificationDetailSide{}, err
	}
	var evidenceRows []model.SupplyChainItemEvidence
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND item_id = ? AND item_revision = ?", tenantID, itemID, revision).
		Order("occurred_at ASC").Order("id ASC").
		Find(&evidenceRows).Error; err != nil {
		return SupplyChainNotificationDetailSide{}, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if len(evidenceRows) == 0 {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	hubNames, err := loadSupplyChainNotificationDetailEvidenceAuthorNames(ctx, database, tenantID, evidenceRows)
	if err != nil {
		return SupplyChainNotificationDetailSide{}, err
	}
	sources := make([]SupplyChainNotificationDetailSource, 0, len(evidenceRows))
	for _, row := range evidenceRows {
		sourceType := strings.TrimSpace(row.SourceType)
		messageID := supplyChainNotificationDetailEvidenceMessageID(row)
		evidenceAccountID := strings.TrimSpace(row.ChannelAccountID)
		sessionID := strings.TrimSpace(row.ConversationID)
		authorID := strings.TrimSpace(row.AuthorID)
		externalEventID := strings.TrimSpace(row.ExternalEventID)
		if row.TenantID != tenantID || row.ItemID != itemID || row.ItemRevision != revision {
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		switch sourceType {
		case "manual":
			if row.SystemMessageID != 0 || externalEventID != "" || sessionID != "" || authorID == "" ||
				strings.TrimSpace(row.SupportedField) == "" || strings.TrimSpace(row.QuoteReference) == "" ||
				(evidenceAccountID != "" && evidenceAccountID != accountID) {
				return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
			}
			evidenceAccountID = accountID
			messageID = ""
		case "system_message", "external_event":
			if evidenceAccountID == "" || sessionID == "" || messageID == "" || authorID == "" {
				return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
			}
		default:
			return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
		}
		sources = append(sources, SupplyChainNotificationDetailSource{
			EvidenceID: strings.TrimSpace(row.ID), AccountID: evidenceAccountID, SourceType: sourceType,
			SessionID: sessionID, MessageID: messageID, ExternalEventID: externalEventID,
			AuthorID: authorID, AuthorName: hubNames[row.SystemMessageID], OccurredAt: row.OccurredAt,
			ContentHash:    strings.TrimSpace(row.ContentHash),
			SupportedField: strings.TrimSpace(row.SupportedField), Excerpt: strings.TrimSpace(row.QuoteReference),
		})
	}
	itemName := strings.TrimSpace(revisionRow.Title)
	if itemName == "" {
		itemName = strings.TrimSpace(revisionRow.ProductServiceType)
	}
	if itemName == "" {
		itemName = strings.TrimSpace(revisionRow.Description)
	}
	price := supplyChainNotificationDetailRawField(revisionRow.PriceJSON)
	if itemName == "" {
		return SupplyChainNotificationDetailSide{}, ErrSupplyChainNotificationDetailForbidden
	}
	specification := supplyChainNotificationDetailRawField(revisionRow.SpecificationsJSON)
	if specification == "" {
		specification = supplyChainNotificationDetailJSONText(revisionRow.SpecificationsJSON)
	}
	if specification == "" {
		specification = strings.TrimSpace(revisionRow.ProductServiceType)
	}
	if specification == "" {
		specification = strings.TrimSpace(revisionRow.Description)
	}
	timeLocationParts := make([]string, 0, 2)
	if value := supplyChainNotificationDetailJSONText(revisionRow.TimeWindowJSON); value != "" {
		timeLocationParts = append(timeLocationParts, value)
	}
	if value := supplyChainNotificationDetailJSONText(revisionRow.LocationRemoteJSON); value != "" {
		timeLocationParts = append(timeLocationParts, value)
	}
	return SupplyChainNotificationDetailSide{
		TenantID: tenantID, CustomerID: customer.ID, CustomerName: strings.TrimSpace(customer.Name),
		Channel: channelName, AccountID: accountID, AccountName: accountName, Role: item.Role,
		ItemID: item.ID, ItemName: itemName, Specification: specification, Price: price,
		TimeLocation: strings.Join(timeLocationParts, " "),
		ItemStatus:   itemStatus, Historical: historical,
		GroupID: group.GroupID, GroupVersion: uint64(group.Version), CurrentMember: currentMember,
		Sources: sources, storedCustomerID: strings.TrimSpace(item.CustomerID),
	}, nil
}

func supplyChainNotificationDetailEvidenceMessageID(row model.SupplyChainItemEvidence) string {
	sourceType := strings.TrimSpace(row.SourceType)
	switch sourceType {
	case "system_message":
		if row.SystemMessageID == 0 {
			return ""
		}
		return strconv.FormatUint(row.SystemMessageID, 10)
	case "external_event":
		return strings.TrimSpace(row.ExternalEventID)
	default:
		return ""
	}
}

func loadSupplyChainNotificationDetailEvidenceAuthorNames(ctx context.Context, database *gorm.DB, tenantID uint, rows []model.SupplyChainItemEvidence) (map[uint64]string, error) {
	names := make(map[uint64]string)
	if database == nil || tenantID == 0 || len(rows) == 0 || !database.Migrator().HasTable(&model.MessageHub{}) {
		return names, nil
	}
	ids := make([]uint64, 0)
	seen := make(map[uint64]bool)
	for _, row := range rows {
		if row.SystemMessageID == 0 || seen[row.SystemMessageID] {
			continue
		}
		seen[row.SystemMessageID] = true
		ids = append(ids, row.SystemMessageID)
	}
	if len(ids) == 0 {
		return names, nil
	}
	var hubs []model.MessageHub
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&hubs).Error; err != nil {
		return nil, errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	for _, hub := range hubs {
		if hub.TenantID != tenantID {
			continue
		}
		if name := strings.TrimSpace(hub.SenderName); name != "" {
			names[uint64(hub.ID)] = name
		}
	}
	return names, nil
}

func loadSupplyChainNotificationDetailAccountDisplay(ctx context.Context, database *gorm.DB, tenantID uint, accountID string) (string, string, error) {
	parsed, parseErr := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if parseErr != nil || parsed == 0 {
		return "", "", ErrSupplyChainNotificationDetailForbidden
	}
	var account model.ChannelAccount
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = 1", tenantID, uint(parsed)).First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", ErrSupplyChainNotificationDetailForbidden
		}
		return "", "", errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if account.TenantID != tenantID || uint(account.ID) != uint(parsed) || account.Status != 1 {
		return "", "", ErrSupplyChainNotificationDetailForbidden
	}
	accountName := strings.TrimSpace(account.Name)
	if accountName == "" {
		accountName = accountID
	}
	channelName := "unknown"
	var channel model.Channel
	if err := database.WithContext(ctx).Where("id = ?", account.ChannelID).First(&channel).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return accountName, channelName, nil
		}
		return "", "", errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if code := strings.TrimSpace(channel.Code); code != "" {
		channelName = code
	}
	return accountName, channelName, nil
}

func supplyChainNotificationDetailRawField(rawJSON string) string {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return ""
	}
	if value, ok := decoded["raw"].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func supplyChainNotificationDetailJSONText(rawJSON string) string {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return ""
	}
	if value, ok := decoded["raw"].(string); ok {
		return strings.TrimSpace(value)
	}
	keys := make([]string, 0, len(decoded))
	for key := range decoded {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		switch value := decoded[key].(type) {
		case string:
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				values = append(values, trimmed)
			}
		case float64:
			values = append(values, strconv.FormatFloat(value, 'f', -1, 64))
		case bool:
			values = append(values, strconv.FormatBool(value))
		}
	}
	return strings.Join(values, "，")
}

func verifySupplyChainNotificationDetailScope(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	pair model.SupplyChainMatchPair,
	buyer SupplyChainNotificationDetailSide,
	seller SupplyChainNotificationDetailSide,
) error {
	scopeID := strings.TrimSpace(*pair.MatchScopeID)
	scopeVersion := *pair.MatchScopeVersion
	var scope model.SupplyChainMatchScopeAuthorization
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, scopeID, scopeVersion).
		First(&scope).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainNotificationDetailForbidden
		}
		return errors.Join(ErrSupplyChainNotificationDetailUnavailable, err)
	}
	if scope.TenantID != tenantID || scope.ID != scopeID || scope.Version != scopeVersion || scope.Status != model.SupplyChainStatusActive {
		return ErrSupplyChainNotificationDetailForbidden
	}
	now := time.Now().UTC()
	if scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt) {
		return ErrSupplyChainNotificationDetailForbidden
	}
	if scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt) {
		return ErrSupplyChainNotificationDetailForbidden
	}
	if scope.AgentID > 0 {
		if scope.GrantedToGroupID != SupplyChainAgentAutoGroupID(tenantID, scope.AgentID) {
			return ErrSupplyChainNotificationDetailForbidden
		}
		for _, side := range []SupplyChainNotificationDetailSide{buyer, seller} {
			if scope.GrantedToGroupID != side.GroupID || uint64(scope.GroupVersion) != side.GroupVersion {
				return ErrSupplyChainNotificationDetailForbidden
			}
		}
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &accountIDs); err != nil {
		return ErrSupplyChainNotificationDetailForbidden
	}
	buyerCovered := false
	sellerCovered := false
	for _, accountID := range accountIDs {
		trimmed := strings.TrimSpace(accountID)
		if trimmed == buyer.AccountID {
			buyerCovered = true
		}
		if trimmed == seller.AccountID {
			sellerCovered = true
		}
	}
	if !buyerCovered || !sellerCovered {
		return ErrSupplyChainNotificationDetailForbidden
	}
	return nil
}

func verifySupplyChainNotificationDetailEventSide(event model.SupplyChainNotificationEvent, buyer SupplyChainNotificationDetailSide, seller SupplyChainNotificationDetailSide) error {
	accountID := strings.TrimSpace(event.ChannelAccountID)
	matched := false
	if accountID == buyer.AccountID {
		if uint64(event.GroupVersion) != buyer.GroupVersion || !buyer.CurrentMember {
			return ErrSupplyChainNotificationDetailForbidden
		}
		matched = true
	}
	if accountID == seller.AccountID {
		if uint64(event.GroupVersion) != seller.GroupVersion || !seller.CurrentMember {
			return ErrSupplyChainNotificationDetailForbidden
		}
		matched = true
	}
	if !matched {
		return ErrSupplyChainNotificationDetailForbidden
	}
	return nil
}
