package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSupplyChainExtractionSourceUnavailable = errors.New("supply-chain extraction source unavailable")

type SupplyChainExistingItemRow struct {
	ItemID          string
	CustomerID      string
	Role            string
	SourceAccountID string
	Title           string
	Status          string
	CurrentRevision uint
}

type SupplyChainTaskWorkerRepository interface {
	SupplyChainTaskRepository
	CompleteSupplyChainTask(context.Context, uint, string, string, time.Time) error
	FailSupplyChainTask(context.Context, uint, string, string, string, string, time.Time) error
	CancelSupplyChainTask(context.Context, uint, string, string, string, time.Time) error
	LoadSupplyChainExtractionResult(context.Context, uint, string) (*model.SupplyChainExtractionResult, error)
	SaveSupplyChainExtractionResult(context.Context, uint, string, string, string, string, time.Time) (*model.SupplyChainExtractionResult, error)
	ListDueSupplyChainTaskIDs(context.Context, uint, time.Time, int) ([]string, error)
	ListSupplyChainExistingSemanticItems(ctx context.Context, tenantID uint, customerID, role, sourceAccountID string) ([]SupplyChainExistingItemRow, error)
}

func NewSupplyChainTaskWorkerRepositoryWithDB(database *gorm.DB) SupplyChainTaskWorkerRepository {
	return &supplyChainTaskRepository{db: database}
}

func (repository *supplyChainTaskRepository) ListSupplyChainExistingSemanticItems(ctx context.Context, tenantID uint, customerID, role, sourceAccountID string) ([]SupplyChainExistingItemRow, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainTaskUnavailable
	}
	customerID = strings.TrimSpace(customerID)
	role = strings.TrimSpace(role)
	sourceAccountID = strings.TrimSpace(sourceAccountID)
	if customerID == "" || role == "" || sourceAccountID == "" {
		return nil, ErrSupplyChainTaskUnavailable
	}
	var rows []SupplyChainExistingItemRow
	if err := repository.db.WithContext(ctx).
		Model(&model.SupplyChainItem{}).
		Joins("JOIN supply_chain_item_revisions ON supply_chain_item_revisions.tenant_id = supply_chain_items.tenant_id AND supply_chain_item_revisions.item_id = supply_chain_items.id AND supply_chain_item_revisions.revision = supply_chain_items.current_revision").
		Where("supply_chain_items.tenant_id = ? AND supply_chain_items.customer_id = ? AND supply_chain_items.role = ? AND supply_chain_items.source_account_id = ?", tenantID, customerID, role, sourceAccountID).
		Order("supply_chain_items.id ASC").
		Limit(200).
		Select("supply_chain_items.id AS item_id", "supply_chain_items.customer_id", "supply_chain_items.role", "supply_chain_items.source_account_id", "supply_chain_items.status", "supply_chain_items.current_revision", "supply_chain_item_revisions.title AS title").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func supplyChainTaskWorkerTenantValid(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func (repository *supplyChainTaskRepository) CompleteSupplyChainTask(ctx context.Context, tenantID uint, taskID, leaseToken string, now time.Time) error {
	return repository.finishSupplyChainTask(ctx, tenantID, taskID, leaseToken, model.SupplyChainStatusComplete, "", now)
}

func (repository *supplyChainTaskRepository) FailSupplyChainTask(ctx context.Context, tenantID uint, taskID, leaseToken, nextStatus, failureCode string, now time.Time) error {
	if nextStatus != model.SupplyChainStatusPending && nextStatus != model.SupplyChainStatusFailed {
		return ErrSupplyChainTaskUnavailable
	}
	return repository.finishSupplyChainTask(ctx, tenantID, taskID, leaseToken, nextStatus, failureCode, now)
}

func (repository *supplyChainTaskRepository) CancelSupplyChainTask(ctx context.Context, tenantID uint, taskID, leaseToken, failureCode string, now time.Time) error {
	return repository.finishSupplyChainTask(ctx, tenantID, taskID, leaseToken, "cancelled", failureCode, now)
}

func (repository *supplyChainTaskRepository) finishSupplyChainTask(ctx context.Context, tenantID uint, taskID, leaseToken, nextStatus, failureCode string, now time.Time) error {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) ||
		strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseToken) == "" {
		return ErrSupplyChainTaskUnavailable
	}
	if (nextStatus == model.SupplyChainStatusPending || nextStatus == model.SupplyChainStatusFailed || nextStatus == "cancelled") && len(failureCode) > 64 {
		return ErrSupplyChainTaskUnavailable
	}
	if nextStatus == model.SupplyChainStatusFailed || nextStatus == "cancelled" {
		if strings.TrimSpace(failureCode) == "" {
			return ErrSupplyChainTaskUnavailable
		}
	}
	if now.IsZero() {
		now = time.Now()
	}
	updates := map[string]any{
		"status":       nextStatus,
		"failure_code": failureCode,
		"lease_token":  "",
		"lease_until":  nil,
	}
	result := repository.db.WithContext(ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSupplyChainTaskUnavailable
	}
	return nil
}

func (repository *supplyChainTaskRepository) LoadSupplyChainExtractionResult(ctx context.Context, tenantID uint, taskID string) (*model.SupplyChainExtractionResult, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) || strings.TrimSpace(taskID) == "" {
		return nil, ErrSupplyChainTaskUnavailable
	}
	var result model.SupplyChainExtractionResult
	err := repository.db.WithContext(ctx).Where("tenant_id = ? AND task_id = ?", tenantID, taskID).First(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (repository *supplyChainTaskRepository) SaveSupplyChainExtractionResult(ctx context.Context, tenantID uint, taskID, leaseToken, modelVersion, resultJSON string, now time.Time) (*model.SupplyChainExtractionResult, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) ||
		strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseToken) == "" ||
		strings.TrimSpace(modelVersion) == "" || len(modelVersion) > 128 ||
		strings.TrimSpace(resultJSON) == "" || !json.Valid([]byte(resultJSON)) {
		return nil, ErrSupplyChainTaskUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	var saved model.SupplyChainExtractionResult
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).
			First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainTaskUnavailable
			}
			return err
		}
		row := model.SupplyChainExtractionResult{TenantID: tenantID, TaskID: taskID, ModelVersion: modelVersion, ResultJSON: resultJSON}
		created := transaction.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "task_id"}},
			DoNothing: true,
		}).Create(&row)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 1 {
			saved = row
			return nil
		}
		return transaction.Where("tenant_id = ? AND task_id = ?", tenantID, taskID).First(&saved).Error
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (repository *supplyChainTaskRepository) ListDueSupplyChainTaskIDs(ctx context.Context, tenantID uint, now time.Time, limit int) ([]string, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainTaskUnavailable
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if now.IsZero() {
		now = time.Now()
	}
	ids := make([]string, 0)
	err := repository.db.WithContext(ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND (status = ? OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?))",
			tenantID, model.SupplyChainStatusPending, model.SupplyChainStatusRunning, now).
		Order("created_at ASC").
		Order("id ASC").
		Limit(limit).
		Pluck("id", &ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

type SupplyChainExtractionSourceStore struct {
	database *gorm.DB
}

func NewSupplyChainExtractionSourceStore() *SupplyChainExtractionSourceStore {
	return NewSupplyChainExtractionSourceStoreWithDB(_db.GetDB())
}

func NewSupplyChainExtractionSourceStoreWithDB(database *gorm.DB) *SupplyChainExtractionSourceStore {
	return &SupplyChainExtractionSourceStore{database: database}
}

func (store *SupplyChainExtractionSourceStore) ReauthorizeSupplyChainSource(ctx context.Context, tenantID uint, accountID string, systemMessageID uint64) (*model.MessageHub, error) {
	accountID = strings.TrimSpace(accountID)
	if store == nil || store.database == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) ||
		accountID == "" || accountID == "default" || systemMessageID == 0 {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	var hub model.MessageHub
	err := store.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND account_id = ? AND direction = ?", tenantID, systemMessageID, accountID, "inbound").
		First(&hub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	if err != nil {
		return nil, err
	}
	if hub.TenantID != tenantID || hub.ID == 0 || uint64(hub.ID) != systemMessageID ||
		hub.AccountID != accountID || hub.Direction != "inbound" || hub.RecalledAt != nil ||
		strings.TrimSpace(hub.Platform) == "" || strings.TrimSpace(hub.ConversationID) == "" ||
		strings.TrimSpace(hub.SenderID) == "" || strings.TrimSpace(hub.Content) == "" {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	return &hub, nil
}
