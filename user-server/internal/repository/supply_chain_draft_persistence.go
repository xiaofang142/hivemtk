package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	TaskID             string
	Ordinal            uint
	ModelVersion       string
	Role               string
	CustomerID         string
	SourceAccountID    string
	ConversationID     string
	SystemMessageID    uint64
	Platform           string
	SenderID           string
	OccurredAt         time.Time
	Title              string
	ProductServiceType string
	Description        string
	Specifications     map[string]string
	QuantityDelivery   map[string]string
	LocationRemote     map[string]string
	Price              string
	TimeWindow         string
	Evidence           []SupplyChainEvidenceWrite
}

type SupplyChainEvidenceWrite struct {
	Field string
	Quote string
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
	identityHash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%d", tenantID, draft.TaskID, draft.Ordinal)))
	itemID := hex.EncodeToString(identityHash[:])
	created := &model.SupplyChainItem{ID: itemID, TenantID: tenantID, CustomerID: draft.CustomerID, Role: draft.Role,
		SourceAccountID: draft.SourceAccountID, PrincipalType: "unknown", Status: "review_required", CurrentRevision: 1}
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, draft.TaskID).First(&task).Error; err != nil {
			return errors.Join(ErrSupplyChainDraftRepositoryUnavailable, err)
		}
		if task.ChannelAccountID != draft.SourceAccountID || task.SystemMessageID != draft.SystemMessageID {
			return ErrSupplyChainDraftRepositoryUnavailable
		}
		taskItem := model.SupplyChainTaskItem{TenantID: tenantID, TaskID: draft.TaskID, Ordinal: draft.Ordinal, ItemID: itemID}
		linkResult := transaction.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "task_id"}, {Name: "ordinal"}},
			DoNothing: true,
		}).Create(&taskItem)
		if linkResult.Error != nil {
			return linkResult.Error
		}
		if linkResult.RowsAffected == 0 {
			var existingTaskItem model.SupplyChainTaskItem
			if err := transaction.Where("tenant_id = ? AND task_id = ? AND ordinal = ?", tenantID, draft.TaskID, draft.Ordinal).First(&existingTaskItem).Error; err != nil {
				return err
			}
			var existingItem model.SupplyChainItem
			if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, existingTaskItem.ItemID).First(&existingItem).Error; err != nil {
				return err
			}
			created = &existingItem
			return nil
		}
		if err := transaction.Create(created).Error; err != nil {
			return err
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
		priceJSON, err := json.Marshal(map[string]string{"raw": draft.Price})
		if err != nil {
			return err
		}
		timeWindowJSON, err := json.Marshal(map[string]string{"raw": draft.TimeWindow})
		if err != nil {
			return err
		}
		constraintsJSON, err := json.Marshal(map[string]string{})
		if err != nil {
			return err
		}
		revision := model.SupplyChainItemRevision{
			TenantID: tenantID, ItemID: created.ID, Revision: 1, Title: draft.Title,
			ProductServiceType: draft.ProductServiceType, Description: draft.Description,
			SpecificationsJSON: string(specificationsJSON), QuantityDeliveryJSON: string(quantityDeliveryJSON),
			LocationRemoteJSON: string(locationRemoteJSON), PriceJSON: string(priceJSON),
			TimeWindowJSON: string(timeWindowJSON), ConstraintsJSON: string(constraintsJSON),
			StatusReason: "normalized_review_required", ExtractionTaskID: draft.TaskID, ModelVersion: draft.ModelVersion,
		}
		hashInput, err := json.Marshal(revision)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(hashInput)
		revision.ContentHash = hex.EncodeToString(hash[:])
		if err := transaction.Create(&revision).Error; err != nil {
			return err
		}
		evidenceRows := make([]model.SupplyChainItemEvidence, 0, len(draft.Evidence))
		for _, sourceEvidence := range draft.Evidence {
			quoteHash := sha256.Sum256([]byte(sourceEvidence.Quote))
			evidenceRows = append(evidenceRows, model.SupplyChainItemEvidence{
				ID: uuid.NewString(), TenantID: tenantID, ItemID: created.ID, ItemRevision: 1,
				SourceType: "system_message", ChannelAccountID: draft.SourceAccountID,
				ConversationID: draft.ConversationID, SystemMessageID: draft.SystemMessageID,
				ExternalEventID: fmt.Sprintf("hub:%d", draft.SystemMessageID), AuthorID: draft.SenderID,
				SupportedField: sourceEvidence.Field, QuoteReference: sourceEvidence.Quote,
				ContentHash: hex.EncodeToString(quoteHash[:]), OccurredAt: draft.OccurredAt,
			})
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

func supplyChainDraftJSON(values map[string]string) ([]byte, error) {
	if values == nil {
		values = map[string]string{}
	}
	return json.Marshal(values)
}

func validSupplyChainDraftWrite(draft SupplyChainDraftWrite) bool {
	return draft.TaskID != "" && len(draft.TaskID) <= 64 && draft.Ordinal > 0 && draft.ModelVersion != "" && len(draft.ModelVersion) <= 128 &&
		(draft.Role == model.SupplyChainRoleBuyer || draft.Role == model.SupplyChainRoleSeller) && draft.CustomerID != "" &&
		draft.SourceAccountID != "" && draft.SourceAccountID != "default" && draft.ConversationID != "" &&
		draft.SystemMessageID != 0 && draft.Platform != "" && draft.SenderID == draft.CustomerID && !draft.OccurredAt.IsZero() && draft.Title != "" &&
		draft.ProductServiceType != "" && draft.Description != "" && len(draft.Evidence) > 0
}
