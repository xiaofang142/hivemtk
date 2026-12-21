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

var (
	ErrSupplyChainManualItemUnavailable      = errors.New("supply-chain manual item repository unavailable")
	ErrSupplyChainManualItemInvalid          = errors.New("supply-chain manual item invalid")
	ErrSupplyChainManualItemNotFound         = errors.New("supply-chain manual item not found")
	ErrSupplyChainManualItemIdentityChanged  = errors.New("supply-chain item identity cannot change")
	ErrSupplyChainManualItemVersionConflict  = errors.New("supply-chain item version conflict")
	ErrSupplyChainManualItemTransitionDenied = errors.New("supply-chain item transition denied")
)

type SupplyChainManualEvidenceWrite struct {
	Field string
	Value string
}

type SupplyChainManualItemWrite struct {
	ExpectedVersion    uint
	Role               string
	CustomerID         string
	SourceAccountID    string
	Status             string
	ValidFrom          *time.Time
	ValidUntil         *time.Time
	Title              string
	ProductServiceType string
	Description        string
	Specifications     map[string]string
	QuantityDelivery   map[string]string
	LocationRemote     map[string]string
	Price              string
	TimeWindow         string
	Constraints        map[string]string
	StatusReason       string
	ActorID            string
	OccurredAt         time.Time
	Evidence           []SupplyChainManualEvidenceWrite
}

type SupplyChainItemRepository interface {
	CreateManualSupplyChainItem(context.Context, uint, SupplyChainManualItemWrite) (*model.SupplyChainItem, error)
	AppendManualSupplyChainRevision(context.Context, uint, string, SupplyChainManualItemWrite) (*model.SupplyChainItem, error)
	TransitionSupplyChainItemStatus(context.Context, uint, string, string, string, string) (*model.SupplyChainItem, error)
}

type supplyChainItemRepository struct {
	database *gorm.DB
}

func NewSupplyChainItemRepository() SupplyChainItemRepository {
	return NewSupplyChainItemRepositoryWithDB(db.GetDB())
}

func NewSupplyChainItemRepositoryWithDB(database *gorm.DB) SupplyChainItemRepository {
	return &supplyChainItemRepository{database: database}
}

func (repository *supplyChainItemRepository) CreateManualSupplyChainItem(ctx context.Context, tenantID uint, write SupplyChainManualItemWrite) (*model.SupplyChainItem, error) {
	if !validSupplyChainManualContext(repository, ctx, tenantID) || !validSupplyChainManualWrite(write, 0, true) {
		return nil, ErrSupplyChainManualItemUnavailable
	}
	item := &model.SupplyChainItem{
		ID: uuid.NewString(), TenantID: tenantID, CustomerID: write.CustomerID, Role: write.Role,
		SourceAccountID: write.SourceAccountID, PrincipalType: "self", Status: write.Status,
		CurrentRevision: 1, SubstantiveRevision: 1, ValidFrom: write.ValidFrom, ValidUntil: write.ValidUntil,
	}
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Create(item).Error; err != nil {
			return err
		}
		revision, err := supplyChainManualRevision(tenantID, item.ID, 1, write, "manual")
		if err != nil {
			return err
		}
		if err := transaction.Create(revision).Error; err != nil {
			return err
		}
		evidence, err := supplyChainManualEvidence(tenantID, item.ID, 1, write)
		if err != nil {
			return err
		}
		if err := transaction.Create(&evidence).Error; err != nil {
			return err
		}
		if err := appendSupplyChainRevisionDerivedState(transaction, tenantID, item, 1, evidence); err != nil {
			return err
		}
		return upsertSupplyChainMatchItemTrigger(transaction, tenantID, item, time.Now().UTC())
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (repository *supplyChainItemRepository) AppendManualSupplyChainRevision(ctx context.Context, tenantID uint, itemID string, write SupplyChainManualItemWrite) (*model.SupplyChainItem, error) {
	if !validSupplyChainManualContext(repository, ctx, tenantID) || strings.TrimSpace(itemID) == "" || !validSupplyChainManualWrite(write, 0, false) {
		return nil, ErrSupplyChainManualItemUnavailable
	}
	var updated model.SupplyChainItem
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&updated).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainManualItemNotFound
			}
			return err
		}
		if write.Role != updated.Role || write.CustomerID != updated.CustomerID || write.SourceAccountID != updated.SourceAccountID {
			return ErrSupplyChainManualItemIdentityChanged
		}
		if write.ExpectedVersion > 0 && write.ExpectedVersion != updated.CurrentRevision {
			return ErrSupplyChainManualItemVersionConflict
		}
		if write.Status != updated.Status && !validSupplyChainManualStatusTransition(updated.Status, write.Status) {
			return ErrSupplyChainManualItemTransitionDenied
		}
		nextRevision := updated.CurrentRevision + 1
		revision, err := supplyChainManualRevision(tenantID, updated.ID, nextRevision, write, "manual")
		if err != nil {
			return err
		}
		substantiveRevision := updated.SubstantiveRevision
		if substantiveRevision == 0 {
			substantiveRevision = updated.CurrentRevision
		}
		nextSubstantive, substantiveErr := advanceSupplyChainSubstantiveRevision(transaction, tenantID, updated.ID, substantiveRevision, nextRevision, revision)
		if substantiveErr != nil {
			return substantiveErr
		}
		substantiveRevision = nextSubstantive
		if err := transaction.Create(revision).Error; err != nil {
			return err
		}
		evidence, err := supplyChainManualEvidence(tenantID, updated.ID, nextRevision, write)
		if err != nil {
			return err
		}
		if err := transaction.Create(&evidence).Error; err != nil {
			return err
		}
		if err := appendSupplyChainRevisionDerivedState(transaction, tenantID, &updated, nextRevision, evidence); err != nil {
			return err
		}
		if err := transaction.Model(&model.SupplyChainItem{}).Where("tenant_id = ? AND id = ?", tenantID, updated.ID).
			Updates(map[string]any{"current_revision": nextRevision, "substantive_revision": substantiveRevision, "status": write.Status, "valid_from": write.ValidFrom, "valid_until": write.ValidUntil}).Error; err != nil {
			return err
		}
		updated.CurrentRevision = nextRevision
		updated.SubstantiveRevision = substantiveRevision
		updated.Status = write.Status
		updated.ValidFrom = write.ValidFrom
		updated.ValidUntil = write.ValidUntil
		return upsertSupplyChainMatchItemTrigger(transaction, tenantID, &updated, time.Now().UTC())
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func (repository *supplyChainItemRepository) TransitionSupplyChainItemStatus(ctx context.Context, tenantID uint, itemID string, status string, reason string, actorID string) (*model.SupplyChainItem, error) {
	return repository.transitionSupplyChainItemStatus(ctx, tenantID, itemID, 0, status, reason, actorID)
}

func (repository *supplyChainItemRepository) TransitionSupplyChainItemStatusWithVersion(ctx context.Context, tenantID uint, itemID string, expectedVersion uint, status string, reason string, actorID string) (*model.SupplyChainItem, error) {
	return repository.transitionSupplyChainItemStatus(ctx, tenantID, itemID, expectedVersion, status, reason, actorID)
}

func (repository *supplyChainItemRepository) transitionSupplyChainItemStatus(ctx context.Context, tenantID uint, itemID string, expectedVersion uint, status string, reason string, actorID string) (*model.SupplyChainItem, error) {
	if !validSupplyChainManualContext(repository, ctx, tenantID) || strings.TrimSpace(itemID) == "" ||
		!validSupplyChainManualStatus(status) || strings.TrimSpace(reason) == "" || len(reason) > 160 ||
		strings.TrimSpace(actorID) == "" || len(actorID) > 128 {
		return nil, ErrSupplyChainManualItemUnavailable
	}
	var updated model.SupplyChainItem
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&updated).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainManualItemNotFound
			}
			return err
		}
		if expectedVersion > 0 && expectedVersion != updated.CurrentRevision {
			return ErrSupplyChainManualItemVersionConflict
		}
		if updated.Status == status || !validSupplyChainManualStatusTransition(updated.Status, status) {
			return ErrSupplyChainManualItemTransitionDenied
		}
		var current model.SupplyChainItemRevision
		if err := transaction.Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, updated.ID, updated.CurrentRevision).First(&current).Error; err != nil {
			return err
		}
		nextRevisionNumber := updated.CurrentRevision + 1
		revision := model.SupplyChainItemRevision{
			TenantID: tenantID, ItemID: updated.ID, Revision: nextRevisionNumber, Title: current.Title,
			ProductServiceType: current.ProductServiceType, Description: current.Description,
			SpecificationsJSON: current.SpecificationsJSON, QuantityDeliveryJSON: current.QuantityDeliveryJSON,
			LocationRemoteJSON: current.LocationRemoteJSON, PriceJSON: current.PriceJSON,
			TimeWindowJSON: current.TimeWindowJSON, ConstraintsJSON: current.ConstraintsJSON,
			StatusReason: reason, ManualSource: "manual_status",
		}
		hash, err := supplyChainManualRevisionHash(revision)
		if err != nil {
			return err
		}
		revision.ContentHash = hash
		revision.SubstantiveHash = current.SubstantiveHash
		if revision.SubstantiveHash == "" {
			substantiveHash, substantiveErr := supplyChainSubstantiveRevisionHash(revision)
			if substantiveErr != nil {
				return substantiveErr
			}
			revision.SubstantiveHash = substantiveHash
		}
		if err := transaction.Create(&revision).Error; err != nil {
			return err
		}
		quote := fmt.Sprintf("status=%s; reason=%s", status, reason)
		quoteHash := sha256.Sum256([]byte(quote))
		evidence := model.SupplyChainItemEvidence{
			ID: uuid.NewString(), TenantID: tenantID, ItemID: updated.ID, ItemRevision: nextRevisionNumber,
			SourceType: "manual", AuthorID: actorID, SupportedField: "status", QuoteReference: quote,
			ContentHash: hex.EncodeToString(quoteHash[:]), OccurredAt: time.Now().UTC(),
		}
		if err := transaction.Create(&evidence).Error; err != nil {
			return err
		}
		if err := appendSupplyChainRevisionDerivedState(transaction, tenantID, &updated, nextRevisionNumber, []model.SupplyChainItemEvidence{evidence}); err != nil {
			return err
		}
		if err := transaction.Model(&model.SupplyChainItem{}).Where("tenant_id = ? AND id = ?", tenantID, updated.ID).
			Updates(map[string]any{"current_revision": nextRevisionNumber, "substantive_revision": updated.SubstantiveRevision, "status": status}).Error; err != nil {
			return err
		}
		updated.CurrentRevision = nextRevisionNumber
		updated.Status = status
		return upsertSupplyChainMatchItemTrigger(transaction, tenantID, &updated, time.Now().UTC())
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func validSupplyChainManualContext(repository *supplyChainItemRepository, ctx context.Context, tenantID uint) bool {
	if repository == nil || repository.database == nil || ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func validSupplyChainManualWrite(write SupplyChainManualItemWrite, itemCurrentRevision uint, creating bool) bool {
	roleValid := write.Role == model.SupplyChainRoleBuyer || write.Role == model.SupplyChainRoleSeller
	identityValid := strings.TrimSpace(write.CustomerID) != "" && strings.TrimSpace(write.SourceAccountID) != "" && write.SourceAccountID != "default"
	contentValid := strings.TrimSpace(write.Title) != "" && len(write.Title) <= 240 &&
		strings.TrimSpace(write.ProductServiceType) != "" && len(write.ProductServiceType) <= 128 &&
		strings.TrimSpace(write.Description) != "" && len(write.StatusReason) <= 160
	actorValid := strings.TrimSpace(write.ActorID) != "" && len(write.ActorID) <= 128 && !write.OccurredAt.IsZero()
	statusValid := validSupplyChainManualStatus(write.Status)
	if !creating && !validSupplyChainManualStatus(write.Status) {
		return false
	}
	if !roleValid || !identityValid || !contentValid || !actorValid || !statusValid || len(write.Evidence) == 0 {
		return false
	}
	for _, evidence := range write.Evidence {
		if strings.TrimSpace(evidence.Field) == "" || len(evidence.Field) > 128 || strings.TrimSpace(evidence.Value) == "" {
			return false
		}
	}
	return true
}

func validSupplyChainManualStatus(status string) bool {
	switch status {
	case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived":
		return true
	default:
		return false
	}
}

func validSupplyChainManualStatusTransition(from, to string) bool {
	if !validSupplyChainManualStatus(from) || !validSupplyChainManualStatus(to) {
		return false
	}
	if from == to {
		return true
	}
	switch from {
	case "review_required":
		switch to {
		case "active", "paused", "withdrawn", "archived":
			return true
		}
	case "active":
		switch to {
		case "paused", "fulfilled", "withdrawn", "expired", "archived":
			return true
		}
	case "paused":
		switch to {
		case "active", "fulfilled", "withdrawn", "expired", "archived":
			return true
		}
	case "fulfilled":
		switch to {
		case "active", "withdrawn", "archived":
			return true
		}
	case "withdrawn":
		switch to {
		case "review_required", "active", "archived":
			return true
		}
	case "expired":
		switch to {
		case "active", "withdrawn", "archived":
			return true
		}
	case "archived":
		return false
	}
	return false
}

func supplyChainManualRevision(tenantID uint, itemID string, revisionNumber uint, write SupplyChainManualItemWrite, manualSource string) (*model.SupplyChainItemRevision, error) {
	specificationsJSON, err := supplyChainDraftJSON(write.Specifications)
	if err != nil {
		return nil, err
	}
	quantityDeliveryJSON, err := supplyChainDraftJSON(write.QuantityDelivery)
	if err != nil {
		return nil, err
	}
	locationRemoteJSON, err := supplyChainDraftJSON(write.LocationRemote)
	if err != nil {
		return nil, err
	}
	constraintsJSON, err := supplyChainDraftJSON(write.Constraints)
	if err != nil {
		return nil, err
	}
	priceJSON, err := json.Marshal(map[string]string{"raw": write.Price})
	if err != nil {
		return nil, err
	}
	timeWindowJSON, err := json.Marshal(map[string]string{"raw": write.TimeWindow})
	if err != nil {
		return nil, err
	}
	revision := &model.SupplyChainItemRevision{
		TenantID: tenantID, ItemID: itemID, Revision: revisionNumber, Title: write.Title,
		ProductServiceType: write.ProductServiceType, Description: write.Description,
		SpecificationsJSON: string(specificationsJSON), QuantityDeliveryJSON: string(quantityDeliveryJSON),
		LocationRemoteJSON: string(locationRemoteJSON), PriceJSON: string(priceJSON),
		TimeWindowJSON: string(timeWindowJSON), ConstraintsJSON: string(constraintsJSON),
		StatusReason: write.StatusReason, ManualSource: manualSource,
	}
	hash, err := supplyChainManualRevisionHash(*revision)
	if err != nil {
		return nil, err
	}
	revision.ContentHash = hash
	substantiveHash, err := supplyChainSubstantiveRevisionHash(*revision)
	if err != nil {
		return nil, err
	}
	revision.SubstantiveHash = substantiveHash
	return revision, nil
}

func supplyChainSubstantiveRevisionHash(revision model.SupplyChainItemRevision) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"title": strings.TrimSpace(revision.Title), "product_service_type": strings.TrimSpace(revision.ProductServiceType),
		"description": strings.TrimSpace(revision.Description), "specifications": revision.SpecificationsJSON,
		"quantity_delivery": revision.QuantityDeliveryJSON, "location_remote": revision.LocationRemoteJSON,
		"price": revision.PriceJSON, "time_window": revision.TimeWindowJSON,
		"constraints": revision.ConstraintsJSON,
	})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), nil
}

func advanceSupplyChainSubstantiveRevision(transaction *gorm.DB, tenantID uint, itemID string, substantiveRevision uint, nextRevision uint, revision *model.SupplyChainItemRevision) (uint, error) {
	var previous model.SupplyChainItemRevision
	err := transaction.Where("tenant_id = ? AND item_id = ? AND revision = ?", tenantID, itemID, substantiveRevision).First(&previous).Error
	switch {
	case err == nil:
		if revision.SubstantiveHash == "" {
			substantiveHash, hashErr := supplyChainSubstantiveRevisionHash(*revision)
			if hashErr != nil {
				return 0, hashErr
			}
			revision.SubstantiveHash = substantiveHash
		}
		if previous.SubstantiveHash != "" && previous.SubstantiveHash == revision.SubstantiveHash {
			return substantiveRevision, nil
		}
		return nextRevision, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nextRevision, nil
	default:
		return 0, err
	}
}

func supplyChainManualRevisionHash(revision model.SupplyChainItemRevision) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"title": revision.Title, "product_service_type": revision.ProductServiceType,
		"description": revision.Description, "specifications": revision.SpecificationsJSON,
		"quantity_delivery": revision.QuantityDeliveryJSON, "location_remote": revision.LocationRemoteJSON,
		"price": revision.PriceJSON, "time_window": revision.TimeWindowJSON,
		"constraints": revision.ConstraintsJSON, "status_reason": revision.StatusReason,
		"extraction_task_id": revision.ExtractionTaskID, "model_version": revision.ModelVersion,
		"manual_source": revision.ManualSource,
	})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), nil
}

func supplyChainManualEvidence(tenantID uint, itemID string, revision uint, write SupplyChainManualItemWrite) ([]model.SupplyChainItemEvidence, error) {
	rows := make([]model.SupplyChainItemEvidence, 0, len(write.Evidence))
	for _, entry := range write.Evidence {
		valueHash := sha256.Sum256([]byte(entry.Value))
		rows = append(rows, model.SupplyChainItemEvidence{
			ID: uuid.NewString(), TenantID: tenantID, ItemID: itemID, ItemRevision: revision,
			SourceType: "manual", AuthorID: write.ActorID, SupportedField: entry.Field,
			QuoteReference: entry.Value, ContentHash: hex.EncodeToString(valueHash[:]), OccurredAt: write.OccurredAt,
		})
	}
	return rows, nil
}
