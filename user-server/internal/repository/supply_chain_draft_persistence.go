package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSupplyChainDraftRepositoryUnavailable = errors.New("supply-chain draft repository unavailable")

type SupplyChainDraftWrite struct {
	TaskID               string
	Ordinal              uint
	ModelVersion         string
	LeaseToken           string
	LeaseCheckedAt       time.Time
	AgentID              uint64
	AgentVersion         uint
	ConfigurationVersion uint
	AuthorizationID      string
	AuthorizationVersion uint
	AccountGroupID       string
	AccountGroupVersion  uint
	Status               string
	StatusReason         string
	PrincipalType        string
	Role                 string
	CustomerID           string
	SourceAccountID      string
	ConversationID       string
	SystemMessageID      uint64
	GroupCode            string
	SenderID             string
	OccurredAt           time.Time
	Title                string
	ProductServiceType   string
	Description          string
	Specifications       map[string]string
	QuantityDelivery     map[string]string
	LocationRemote       map[string]string
	Price                string
	PriceJSON            string
	TimeWindow           string
	TimeWindowJSON       string
	Constraints          map[string]any
	AssociationAction    string
	LinkedItemID         string
	ExpectedRevision     uint
	Evidence             []SupplyChainEvidenceWrite
}

type SupplyChainEvidenceWrite struct {
	Field           string
	Quote           string
	SystemMessageID uint64
	SourceAccountID string
	ConversationID  string
	GroupCode       string
	MessageRef      string
	OccurredAt      time.Time
	ContentHash     string
	SourceType      string
	ExternalEventID string
	ManualRecordID  string
	AuthorID        string
}

type SupplyChainDraftRepository interface {
	SaveNormalizedSupplyChainDraft(context.Context, uint, SupplyChainDraftWrite) (*model.SupplyChainItem, error)
}

type supplyChainDraftRepository struct {
	database *gorm.DB
}

func NewSupplyChainDraftRepository() SupplyChainDraftRepository {
	return NewSupplyChainDraftRepositoryWithDB(db.GetDB())
}

func NewSupplyChainDraftRepositoryWithDB(database *gorm.DB) SupplyChainDraftRepository {
	return &supplyChainDraftRepository{database: database}
}

func (repository *supplyChainDraftRepository) SaveNormalizedSupplyChainDraft(ctx context.Context, tenantID uint, draft SupplyChainDraftWrite) (*model.SupplyChainItem, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if repository == nil || repository.database == nil || ctx == nil || tenant.IsSystemScope(ctx) || !ok || contextTenantID == 0 || contextTenantID != tenantID || tenantID == 0 {
		return nil, ErrSupplyChainDraftRepositoryUnavailable
	}
	if !validSupplyChainDraftWrite(draft) {
		return nil, ErrSupplyChainDraftRepositoryUnavailable
	}
	itemStatus := strings.TrimSpace(draft.Status)
	if itemStatus == "" {
		itemStatus = "review_required"
	}
	principalType := strings.TrimSpace(draft.PrincipalType)
	if principalType == "" {
		principalType = "unknown"
	}
	statusReason := strings.TrimSpace(draft.StatusReason)
	if statusReason == "" {
		statusReason = "normalized_" + itemStatus
	}
	now := draft.LeaseCheckedAt
	if now.IsZero() {
		now = time.Now()
	}
	identityHash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%d", tenantID, draft.TaskID, draft.Ordinal)))
	itemID := hex.EncodeToString(identityHash[:])
	created := &model.SupplyChainItem{ID: itemID, TenantID: tenantID, CustomerID: draft.CustomerID, Role: draft.Role,
		SourceAccountID: draft.SourceAccountID, PrincipalType: principalType, Status: itemStatus,
		CurrentRevision: 1, SubstantiveRevision: 1}
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, draft.TaskID).First(&task).Error; err != nil {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, err)
		}
		if task.Status != model.SupplyChainStatusRunning || task.LeaseToken == "" || task.LeaseToken != draft.LeaseToken ||
			task.LeaseUntil == nil || !task.LeaseUntil.After(now) {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, ErrSupplyChainTaskUnavailable)
		}
		if task.ChannelAccountID != draft.SourceAccountID || task.SystemMessageID != draft.SystemMessageID ||
			task.TenantID != tenantID || task.AgentID == 0 || task.ConfigurationVersion == 0 ||
			task.AuthorizationID == "" || task.AuthorizationVersion == 0 ||
			task.AccountGroupID == "" || task.AccountGroupVersion == 0 {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, ErrSupplyChainTaskAuthorizationRevoked)
		}
		if (draft.AgentID != 0 && draft.AgentID != task.AgentID) ||
			(draft.AgentVersion != 0 && draft.AgentVersion != task.AgentVersion) ||
			(draft.ConfigurationVersion != 0 && draft.ConfigurationVersion != task.ConfigurationVersion) ||
			(draft.AuthorizationID != "" && draft.AuthorizationID != task.AuthorizationID) ||
			(draft.AuthorizationVersion != 0 && draft.AuthorizationVersion != task.AuthorizationVersion) ||
			(draft.AccountGroupID != "" && draft.AccountGroupID != task.AccountGroupID) ||
			(draft.AccountGroupVersion != 0 && draft.AccountGroupVersion != task.AccountGroupVersion) {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, ErrSupplyChainTaskAuthorizationRevoked)
		}
		binding, authorization, agent, authErr := loadSupplyChainTaskAuthorization(transaction, tenantID, task.ChannelAccountID, task.AuthorizationID, now)
		if authErr != nil || binding == nil || authorization == nil || agent == nil {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, ErrSupplyChainTaskAuthorizationRevoked)
		}
		if task.ConfigurationVersion != binding.Version || task.AgentID != binding.AgentID ||
			task.AgentVersion != 0 && task.AgentVersion != agent.Version ||
			task.AuthorizationID != authorization.ID || task.AuthorizationVersion != authorization.Version ||
			task.AccountGroupID != binding.AccountGroupID || task.AccountGroupVersion != binding.AccountGroupVersion {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, ErrSupplyChainTaskAuthorizationRevoked)
		}
		var hub model.MessageHub
		if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, draft.SystemMessageID).First(&hub).Error; err != nil {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, err)
		}
		if uint64(hub.ID) != draft.SystemMessageID || hub.TenantID != tenantID || hub.AccountID != draft.SourceAccountID ||
			hub.ConversationID != draft.ConversationID || hub.GroupCode != resolvedGroupCode(draft.GroupCode) || hub.SenderID != draft.SenderID ||
			hub.Direction != "inbound" || hub.RecalledAt != nil || strings.TrimSpace(hub.Content) == "" {
			return ErrSupplyChainDraftRepositoryUnavailable
		}
		var existingTaskItem model.SupplyChainTaskItem
		err := transaction.Where("tenant_id = ? AND task_id = ? AND ordinal = ?", tenantID, draft.TaskID, draft.Ordinal).First(&existingTaskItem).Error
		if err == nil {
			var existingItem model.SupplyChainItem
			if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, existingTaskItem.ItemID).First(&existingItem).Error; err != nil {
				return err
			}
			created = &existingItem
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if draft.AssociationAction == "correct_item" || draft.AssociationAction == "continue_item" {
			updated, revisionErr := saveSupplyChainCorrectedItemRevision(transaction, tenantID, draft, now, draft.AssociationAction == "continue_item")
			if revisionErr != nil {
				return revisionErr
			}
			taskItem := model.SupplyChainTaskItem{TenantID: tenantID, TaskID: draft.TaskID, Ordinal: draft.Ordinal, ItemID: updated.ID}
			if err := transaction.Create(&taskItem).Error; err != nil {
				return err
			}
			created = updated
			return nil
		}
		specificationsJSON, err := supplyChainDraftJSON(draft.Specifications)
		if err != nil {
			return err
		}
		quantityDeliveryJSON, err := supplyChainDraftJSON(draft.QuantityDelivery)
		if err != nil {
			return err
		}
		locationRemoteJSON, err := supplyChainDraftJSON(draft.LocationRemote)
		if err != nil {
			return err
		}
		constraintsJSON, err := supplyChainDraftConstraintsJSON(draft.Constraints)
		if err != nil {
			return err
		}
		priceJSON, err := supplyChainDraftStoredPriceJSON(draft.PriceJSON, draft.Price)
		if err != nil {
			return err
		}
		timeWindowJSON, err := supplyChainDraftStoredTimeWindowJSON(draft.TimeWindowJSON, draft.TimeWindow)
		if err != nil {
			return err
		}
		if err := transaction.Create(created).Error; err != nil {
			return err
		}
		taskItem := model.SupplyChainTaskItem{TenantID: tenantID, TaskID: draft.TaskID, Ordinal: draft.Ordinal, ItemID: itemID}
		if err := transaction.Create(&taskItem).Error; err != nil {
			return err
		}
		revision := model.SupplyChainItemRevision{
			TenantID: tenantID, ItemID: created.ID, Revision: 1, Title: draft.Title,
			ProductServiceType: draft.ProductServiceType, Description: draft.Description,
			SpecificationsJSON: string(specificationsJSON), QuantityDeliveryJSON: string(quantityDeliveryJSON),
			LocationRemoteJSON: string(locationRemoteJSON), PriceJSON: string(priceJSON),
			TimeWindowJSON: string(timeWindowJSON), ConstraintsJSON: string(constraintsJSON),
			StatusReason: statusReason, ExtractionTaskID: draft.TaskID, ModelVersion: draft.ModelVersion,
		}
		hashInput, err := json.Marshal(revision)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(hashInput)
		revision.ContentHash = hex.EncodeToString(hash[:])
		substantiveHash, substantiveErr := supplyChainSubstantiveRevisionHash(revision)
		if substantiveErr != nil {
			return substantiveErr
		}
		revision.SubstantiveHash = substantiveHash
		if err := transaction.Create(&revision).Error; err != nil {
			return err
		}
		created.SubstantiveRevision = 1
		evidenceRows := make([]model.SupplyChainItemEvidence, 0, len(draft.Evidence))
		for _, sourceEvidence := range draft.Evidence {
			row, evidenceErr := supplyChainDraftEvidenceRow(tenantID, draft, created.ID, sourceEvidence)
			if evidenceErr != nil {
				return evidenceErr
			}
			evidenceRows = append(evidenceRows, row)
		}
		if err := transaction.Create(&evidenceRows).Error; err != nil {
			return err
		}
		return appendSupplyChainRevisionDerivedState(transaction, tenantID, created, 1, evidenceRows)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func saveSupplyChainCorrectedItemRevision(transaction *gorm.DB, tenantID uint, draft SupplyChainDraftWrite, now time.Time, allowContinue bool) (*model.SupplyChainItem, error) {
	linkedItemID := strings.TrimSpace(draft.LinkedItemID)
	if linkedItemID == "" || len(linkedItemID) > 64 || draft.ExpectedRevision == 0 {
		return nil, ErrSupplyChainDraftRepositoryUnavailable
	}
	var item model.SupplyChainItem
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenantID, linkedItemID).
		First(&item).Error; err != nil {
		return nil, errors.Join(ErrSupplyChainDraftRepositoryUnavailable, err)
	}
	if item.CustomerID != draft.CustomerID || item.Role != draft.Role || item.SourceAccountID != draft.SourceAccountID ||
		item.CurrentRevision != draft.ExpectedRevision {
		return nil, ErrSupplyChainDraftRepositoryUnavailable
	}
	statusReason := strings.TrimSpace(draft.StatusReason)
	if allowContinue {
		if (item.Status != "active" && item.Status != "review_required") ||
			(draft.Status != "active" && draft.Status != "review_required") ||
			(item.Status == "review_required" && draft.Status == "active") {
			return nil, ErrSupplyChainDraftRepositoryUnavailable
		}
		if err := mergeSupplyChainContinueRevision(transaction, tenantID, item, &draft); err != nil {
			return nil, err
		}
	} else if err := validateSupplyChainCorrectionTransition(item.Status, draft.Status); err != nil {
		return nil, err
	}
	specificationsJSON, err := supplyChainDraftJSON(draft.Specifications)
	if err != nil {
		return nil, err
	}
	quantityDeliveryJSON, err := supplyChainDraftJSON(draft.QuantityDelivery)
	if err != nil {
		return nil, err
	}
	locationRemoteJSON, err := supplyChainDraftJSON(draft.LocationRemote)
	if err != nil {
		return nil, err
	}
	constraintsJSON, err := supplyChainDraftConstraintsJSON(draft.Constraints)
	if err != nil {
		return nil, err
	}
	priceJSON, err := supplyChainDraftStoredPriceJSON(draft.PriceJSON, draft.Price)
	if err != nil {
		return nil, err
	}
	timeWindowJSON, err := supplyChainDraftStoredTimeWindowJSON(draft.TimeWindowJSON, draft.TimeWindow)
	if err != nil {
		return nil, err
	}
	nextRevision := item.CurrentRevision + 1
	revision := model.SupplyChainItemRevision{
		TenantID: tenantID, ItemID: item.ID, Revision: nextRevision, Title: draft.Title,
		ProductServiceType: draft.ProductServiceType, Description: draft.Description,
		SpecificationsJSON: string(specificationsJSON), QuantityDeliveryJSON: string(quantityDeliveryJSON),
		LocationRemoteJSON: string(locationRemoteJSON), PriceJSON: string(priceJSON),
		TimeWindowJSON: string(timeWindowJSON), ConstraintsJSON: string(constraintsJSON),
		StatusReason: statusReason, ExtractionTaskID: draft.TaskID, ModelVersion: draft.ModelVersion,
	}
	hashInput, err := json.Marshal(revision)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(hashInput)
	revision.ContentHash = hex.EncodeToString(hash[:])
	substantiveRevision := item.SubstantiveRevision
	if substantiveRevision == 0 {
		substantiveRevision = item.CurrentRevision
	}
	nextSubstantive, substantiveErr := advanceSupplyChainSubstantiveRevision(transaction, tenantID, item.ID, substantiveRevision, nextRevision, &revision)
	if substantiveErr != nil {
		return nil, substantiveErr
	}
	substantiveRevision = nextSubstantive
	if err := transaction.Create(&revision).Error; err != nil {
		return nil, err
	}
	evidenceRows := make([]model.SupplyChainItemEvidence, 0, len(draft.Evidence))
	for _, sourceEvidence := range draft.Evidence {
		row, evidenceErr := supplyChainDraftEvidenceRow(tenantID, draft, item.ID, sourceEvidence)
		if evidenceErr != nil {
			return nil, evidenceErr
		}
		row.ItemRevision = nextRevision
		evidenceRows = append(evidenceRows, row)
	}
	if err := transaction.Create(&evidenceRows).Error; err != nil {
		return nil, err
	}
	item.CurrentRevision = nextRevision
	item.Status = draft.Status
	if !allowContinue {
		if !draft.OccurredAt.IsZero() {
			item.ValidFrom = &draft.OccurredAt
		}
	} else if item.ValidFrom == nil && !draft.OccurredAt.IsZero() {
		item.ValidFrom = &draft.OccurredAt
	}
	if err := transaction.Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", tenantID, item.ID).
		Updates(map[string]any{
			"current_revision":     nextRevision,
			"substantive_revision": substantiveRevision,
			"status":               draft.Status,
			"valid_from":           item.ValidFrom,
		}).Error; err != nil {
		return nil, err
	}
	item.SubstantiveRevision = substantiveRevision
	if err := appendSupplyChainRevisionDerivedState(transaction, tenantID, &item, nextRevision, evidenceRows); err != nil {
		return nil, err
	}
	return &item, nil
}

func mergeSupplyChainContinueRevision(transaction *gorm.DB, tenantID uint, item model.SupplyChainItem, draft *SupplyChainDraftWrite) error {
	var previous model.SupplyChainItemRevision
	if err := transaction.Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, item.ID, item.CurrentRevision).
		First(&previous).Error; err != nil {
		return err
	}
	if strings.TrimSpace(draft.Title) == "" {
		draft.Title = previous.Title
	}
	if strings.TrimSpace(draft.ProductServiceType) == "" {
		draft.ProductServiceType = previous.ProductServiceType
	}
	if strings.TrimSpace(draft.Description) == "" {
		draft.Description = previous.Description
	}
	if strings.TrimSpace(draft.Price) == "" && (strings.TrimSpace(draft.PriceJSON) == "" || strings.TrimSpace(draft.PriceJSON) == "{}") {
		draft.PriceJSON = previous.PriceJSON
	}
	if strings.TrimSpace(draft.TimeWindow) == "" && (strings.TrimSpace(draft.TimeWindowJSON) == "" || strings.TrimSpace(draft.TimeWindowJSON) == "{}") {
		draft.TimeWindowJSON = previous.TimeWindowJSON
	}
	var err error
	if draft.Specifications, err = mergeSupplyChainContinueStringMap(previous.SpecificationsJSON, draft.Specifications); err != nil {
		return err
	}
	if draft.QuantityDelivery, err = mergeSupplyChainContinueStringMap(previous.QuantityDeliveryJSON, draft.QuantityDelivery); err != nil {
		return err
	}
	if draft.LocationRemote, err = mergeSupplyChainContinueStringMap(previous.LocationRemoteJSON, draft.LocationRemote); err != nil {
		return err
	}
	previousConstraints := map[string]any{}
	if strings.TrimSpace(previous.ConstraintsJSON) != "" {
		if err := json.Unmarshal([]byte(previous.ConstraintsJSON), &previousConstraints); err != nil {
			return err
		}
	}
	mergedConstraints := make(map[string]any, len(previousConstraints)+len(draft.Constraints))
	for key, value := range previousConstraints {
		mergedConstraints[key] = value
	}
	for key, value := range draft.Constraints {
		mergedConstraints[key] = value
	}
	draft.Constraints = mergedConstraints
	return nil
}

func mergeSupplyChainContinueStringMap(previousJSON string, current map[string]string) (map[string]string, error) {
	merged := map[string]string{}
	if strings.TrimSpace(previousJSON) != "" {
		if err := json.Unmarshal([]byte(previousJSON), &merged); err != nil {
			return nil, err
		}
	}
	for key, value := range current {
		if strings.TrimSpace(key) != "" && strings.TrimSpace(value) != "" {
			merged[key] = value
		}
	}
	return merged, nil
}

func supplyChainDraftEvidenceRow(tenantID uint, draft SupplyChainDraftWrite, itemID string, sourceEvidence SupplyChainEvidenceWrite) (model.SupplyChainItemEvidence, error) {
	if strings.TrimSpace(sourceEvidence.Field) == "" || strings.TrimSpace(sourceEvidence.Quote) == "" {
		return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
	}
	quoteHash := sha256.Sum256([]byte(sourceEvidence.Quote))
	sourceType := strings.TrimSpace(sourceEvidence.SourceType)
	if sourceType == "" {
		sourceType = "system_message"
	}
	row := model.SupplyChainItemEvidence{
		ID: uuid.NewString(), TenantID: tenantID, ItemID: itemID, ItemRevision: 1,
		SourceType: sourceType, SupportedField: sourceEvidence.Field, QuoteReference: sourceEvidence.Quote,
		ContentHash: hex.EncodeToString(quoteHash[:]), OccurredAt: draft.OccurredAt,
	}
	switch sourceType {
	case "system_message":
		if strings.TrimSpace(sourceEvidence.ExternalEventID) != "" || strings.TrimSpace(sourceEvidence.ManualRecordID) != "" {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
		systemMessageID := sourceEvidence.SystemMessageID
		sourceAccountID := strings.TrimSpace(sourceEvidence.SourceAccountID)
		conversationID := strings.TrimSpace(sourceEvidence.ConversationID)
		authorID := strings.TrimSpace(sourceEvidence.AuthorID)
		occurredAt := sourceEvidence.OccurredAt
		contentHash := strings.TrimSpace(sourceEvidence.ContentHash)
		messageRef := strings.TrimSpace(sourceEvidence.MessageRef)
		if systemMessageID == 0 && sourceAccountID == "" && conversationID == "" && authorID == "" && occurredAt.IsZero() && contentHash == "" && messageRef == "" {
			systemMessageID = draft.SystemMessageID
			sourceAccountID = draft.SourceAccountID
			conversationID = draft.ConversationID
			authorID = draft.SenderID
			occurredAt = draft.OccurredAt
		}
		if systemMessageID == 0 || sourceAccountID == "" || conversationID == "" || authorID == "" || occurredAt.IsZero() {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
		if messageRef != "" && messageRef != fmt.Sprintf("hub:%d", systemMessageID) {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
		if contentHash == "" {
			contentHash = hex.EncodeToString(quoteHash[:])
		}
		row.ChannelAccountID = sourceAccountID
		row.ConversationID = conversationID
		row.SystemMessageID = systemMessageID
		row.AuthorID = authorID
		row.OccurredAt = occurredAt
		row.ContentHash = contentHash
	case "external_event":
		if strings.TrimSpace(sourceEvidence.ExternalEventID) == "" || strings.TrimSpace(sourceEvidence.ManualRecordID) != "" {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
		row.ChannelAccountID = draft.SourceAccountID
		row.ConversationID = draft.ConversationID
		row.ExternalEventID = strings.TrimSpace(sourceEvidence.ExternalEventID)
		row.AuthorID = draft.SenderID
	case "manual":
		if strings.TrimSpace(sourceEvidence.ExternalEventID) != "" || strings.TrimSpace(sourceEvidence.ManualRecordID) == "" {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
		row.AuthorID = strings.TrimSpace(sourceEvidence.AuthorID)
		if row.AuthorID == "" {
			row.AuthorID = strings.TrimSpace(sourceEvidence.ManualRecordID)
		}
		if row.AuthorID == "" {
			return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
		}
	default:
		return model.SupplyChainItemEvidence{}, ErrSupplyChainDraftRepositoryUnavailable
	}
	return row, nil
}

func supplyChainDraftJSON(values map[string]string) ([]byte, error) {
	if values == nil {
		values = map[string]string{}
	}
	return json.Marshal(values)
}

func supplyChainDraftConstraintsJSON(values map[string]any) ([]byte, error) {
	if values == nil {
		values = map[string]any{}
	}
	return json.Marshal(values)
}

func supplyChainDraftStoredPriceJSON(stored string, raw string) ([]byte, error) {
	if trimmed := strings.TrimSpace(stored); trimmed != "" {
		if !json.Valid([]byte(trimmed)) {
			return nil, ErrSupplyChainDraftRepositoryUnavailable
		}
		return []byte(trimmed), nil
	}
	rawExpression := strings.TrimSpace(raw)
	if rawExpression == "" {
		return []byte("{}"), nil
	}
	kind := "unknown"
	switch {
	case strings.Contains(rawExpression, "面议"):
		kind = "negotiable"
	case strings.Contains(rawExpression, "免费"):
		kind = "free"
	case strings.Contains(rawExpression, "未知") || strings.Contains(rawExpression, "不知道") || strings.Contains(rawExpression, "不清楚") || strings.Contains(rawExpression, "没问"):
		kind = "unknown"
	}
	return json.Marshal(struct {
		Kind        string `json:"kind"`
		Status      string `json:"status"`
		TaxIncluded string `json:"tax_included"`
		Raw         string `json:"raw"`
	}{Kind: kind, Status: kind, TaxIncluded: "unknown", Raw: raw})
}

func supplyChainDraftStoredTimeWindowJSON(stored string, raw string) ([]byte, error) {
	if trimmed := strings.TrimSpace(stored); trimmed != "" {
		if !json.Valid([]byte(trimmed)) {
			return nil, ErrSupplyChainDraftRepositoryUnavailable
		}
		return []byte(trimmed), nil
	}
	rawExpression := strings.TrimSpace(raw)
	if rawExpression == "" {
		return []byte("{}"), nil
	}
	return json.Marshal(struct {
		Raw     string `json:"raw"`
		Unknown bool   `json:"unknown"`
	}{Raw: raw, Unknown: true})
}

func validSupplyChainDraftWrite(draft SupplyChainDraftWrite) bool {
	status := strings.TrimSpace(draft.Status)
	if status != "" {
		switch status {
		case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived":
		default:
			return false
		}
	}
	principalType := strings.TrimSpace(draft.PrincipalType)
	if principalType != "" {
		switch principalType {
		case "self", "authorized_proxy", "third_party", "unknown":
		default:
			return false
		}
	}
	return draft.TaskID != "" && len(draft.TaskID) <= 64 && draft.Ordinal > 0 && draft.ModelVersion != "" && len(draft.ModelVersion) <= 128 &&
		strings.TrimSpace(draft.LeaseToken) != "" && len(draft.LeaseToken) <= 64 &&
		len(strings.TrimSpace(draft.StatusReason)) <= 160 &&
		(draft.Role == model.SupplyChainRoleBuyer || draft.Role == model.SupplyChainRoleSeller) && draft.CustomerID != "" &&
		draft.SourceAccountID != "" && draft.SourceAccountID != "default" && draft.ConversationID != "" &&
		draft.SystemMessageID != 0 && draft.GroupCode != "" && draft.SenderID == draft.CustomerID && !draft.OccurredAt.IsZero() && draft.Title != "" &&
		draft.ProductServiceType != "" && draft.Description != "" && len(draft.Evidence) > 0
}

func validateSupplyChainCorrectionTransition(currentStatus, targetStatus string) error {
	if targetStatus != "review_required" && targetStatus != "fulfilled" && targetStatus != "withdrawn" {
		return ErrSupplyChainDraftRepositoryUnavailable
	}
	switch currentStatus {
	case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired":
		return nil
	default:
		return ErrSupplyChainDraftRepositoryUnavailable
	}
}
