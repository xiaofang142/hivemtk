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
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSupplyChainExtractionSourceUnavailable = errors.New("supply-chain extraction source unavailable")
var ErrSupplyChainContextUnavailable = errors.New("supply-chain context unavailable")

type SupplyChainExistingItemRow struct {
	ItemID          string
	CustomerID      string
	Role            string
	SourceAccountID string
	Title           string
	Status          string
	CurrentRevision uint
	ConversationID  string
}

type SupplyChainTaskWorkerRepository interface {
	SupplyChainTaskRepository
	CompleteSupplyChainTask(context.Context, uint, string, string, time.Time) error
	FailSupplyChainTask(context.Context, uint, string, string, string, string, time.Time) error
	CancelSupplyChainTask(context.Context, uint, string, string, string, time.Time) error
	LoadSupplyChainExtractionResult(context.Context, uint, string) (*model.SupplyChainExtractionResult, error)
	SaveSupplyChainExtractionResult(context.Context, uint, string, string, string, string, model.SupplyChainExtractionTrace, time.Time) (*model.SupplyChainExtractionResult, error)
	ListDueSupplyChainTaskIDs(context.Context, uint, time.Time, int) ([]string, error)
	ListRecentSupplyChainContextMessages(context.Context, *model.MessageHub, int) ([]model.MessageHub, error)
	FreezeSupplyChainTaskContext(context.Context, uint, string, string, model.SupplyChainContextSnapshot, time.Time) (*model.SupplyChainTask, error)
	LoadFrozenSupplyChainContext(context.Context, uint, string, string, time.Time) ([]model.MessageHub, error)
	ListSupplyChainExistingSemanticItems(ctx context.Context, tenantID uint, customerID, role, sourceAccountID string) ([]SupplyChainExistingItemRow, error)
	LoadSupplyChainAgentSystemPrompt(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error)
	LoadSupplyChainAgentRuntimeConfig(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (SupplyChainAgentRuntimeConfig, error)
	ResolveSupplyChainMatchingModel(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error)
	ResolveSupplyChainMatchingPrompt(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error)
}

type SupplyChainAgentRuntimeConfig struct {
	SystemPrompt    string
	Description     string
	ExtractionModel string
	MatchingModel   string
	MatchingPrompt  string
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
		Select("supply_chain_items.id AS item_id", "supply_chain_items.customer_id", "supply_chain_items.role", "supply_chain_items.source_account_id", "supply_chain_items.status", "supply_chain_items.current_revision", "supply_chain_item_revisions.title AS title", "(SELECT e.conversation_id FROM supply_chain_item_evidence e WHERE e.tenant_id = supply_chain_items.tenant_id AND e.item_id = supply_chain_items.id AND e.item_revision = supply_chain_items.current_revision ORDER BY e.created_at DESC, e.id DESC LIMIT 1) AS conversation_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (repository *supplyChainTaskRepository) LoadSupplyChainAgentSystemPrompt(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error) {
	config, err := repository.LoadSupplyChainAgentRuntimeConfig(ctx, tenantID, agentID, agentVersion)
	if err != nil {
		return "", err
	}
	return config.SystemPrompt, nil
}

func (repository *supplyChainTaskRepository) ResolveSupplyChainMatchingModel(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error) {
	config, err := repository.LoadSupplyChainAgentRuntimeConfig(ctx, tenantID, agentID, agentVersion)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(config.MatchingModel), nil
}

func (repository *supplyChainTaskRepository) ResolveSupplyChainMatchingPrompt(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error) {
	config, err := repository.LoadSupplyChainAgentRuntimeConfig(ctx, tenantID, agentID, agentVersion)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(config.MatchingPrompt), nil
}

func (repository *supplyChainTaskRepository) LoadSupplyChainAgentRuntimeConfig(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (SupplyChainAgentRuntimeConfig, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) || agentID == 0 || agentVersion == 0 {
		return SupplyChainAgentRuntimeConfig{}, nil
	}
	database := repository.db.WithContext(ctx)
	if database.Migrator().HasTable(&model.SupplyChainAgentRevision{}) {
		var revision model.SupplyChainAgentRevision
		err := database.Where("tenant_id = ? AND agent_id = ? AND version = ?", tenantID, agentID, agentVersion).Take(&revision).Error
		if err == nil {
			return SupplyChainAgentRuntimeConfig{
				SystemPrompt:    strings.TrimSpace(revision.BusinessPrompt),
				Description:     strings.TrimSpace(revision.Description),
				ExtractionModel: strings.TrimSpace(revision.ExtractionModel),
				MatchingModel:   strings.TrimSpace(revision.MatchingModel),
				MatchingPrompt:  strings.TrimSpace(revision.MatchingPrompt),
			}, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return SupplyChainAgentRuntimeConfig{}, err
		}
	}
	var agent model.SupplyChainAgent
	err := database.Where("tenant_id = ? AND id = ? AND version = ?", tenantID, agentID, agentVersion).Take(&agent).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return SupplyChainAgentRuntimeConfig{}, nil
	}
	if err != nil {
		return SupplyChainAgentRuntimeConfig{}, err
	}
	return SupplyChainAgentRuntimeConfig{
		SystemPrompt:   strings.TrimSpace(agent.SystemPrompt),
		MatchingPrompt: strings.TrimSpace(agent.MatchingPrompt),
	}, nil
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

func (repository *supplyChainTaskRepository) SaveSupplyChainExtractionResult(ctx context.Context, tenantID uint, taskID, leaseToken, modelVersion, resultJSON string, trace model.SupplyChainExtractionTrace, now time.Time) (*model.SupplyChainExtractionResult, error) {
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
		row := model.SupplyChainExtractionResult{
			TenantID: tenantID, TaskID: taskID, ModelVersion: modelVersion,
			Provider: strings.TrimSpace(trace.Provider), ActualModel: strings.TrimSpace(trace.ActualModel),
			RequestedModel: strings.TrimSpace(trace.RequestedModel), ModelFallbackReason: strings.TrimSpace(trace.ModelFallbackReason),
			ResultJSON: resultJSON,
		}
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

func (repository *supplyChainTaskRepository) ListRecentSupplyChainContextMessages(ctx context.Context, origin *model.MessageHub, limit int) ([]model.MessageHub, error) {
	if repository == nil || repository.db == nil || origin == nil {
		return nil, ErrSupplyChainContextUnavailable
	}
	queryOrigin := *origin
	queryOrigin.AccountID = supplyChainMessageQueryAccountID(origin)
	messages, err := NewMessageHubRepositoryWithDB(repository.db).ListRecentCustomerInboundMessages(ctx, &queryOrigin, limit)
	if err != nil {
		return nil, err
	}
	return repository.canonicalizeMessages(ctx, origin.TenantID, messages)
}

func (repository *supplyChainTaskRepository) FreezeSupplyChainTaskContext(ctx context.Context, tenantID uint, taskID, leaseToken string, snapshot model.SupplyChainContextSnapshot, now time.Time) (*model.SupplyChainTask, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) || strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseToken) == "" {
		return nil, ErrSupplyChainTaskUnavailable
	}
	if len(snapshot.Messages) == 0 || strings.TrimSpace(snapshot.Coverage) == "" || snapshot.StartAt.IsZero() || snapshot.EndAt.IsZero() || snapshot.EndAt.Before(snapshot.StartAt) {
		return nil, ErrSupplyChainTaskUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrSupplyChainTaskUnavailable
	}
	digest := sha256.Sum256(encoded)
	var saved model.SupplyChainTask
	err = repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).
			First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainTaskUnavailable
			}
			return err
		}
		if strings.TrimSpace(task.ContextSnapshotJSON) != "" && task.ContextSnapshotJSON != "{}" {
			saved = task
			return nil
		}
		updates := map[string]any{
			"context_snapshot_json": string(encoded),
			"context_snapshot_hash": hex.EncodeToString(digest[:]),
			"context_message_count": len(snapshot.Messages),
			"context_coverage":      snapshot.Coverage,
			"context_truncated":     snapshot.Truncated,
			"context_unprocessed":   snapshot.Unprocessed,
			"context_start_at":      snapshot.StartAt,
			"context_end_at":        snapshot.EndAt,
		}
		if err := transaction.Model(&model.SupplyChainTask{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ? AND (context_snapshot_json IS NULL OR context_snapshot_json = '{}'::jsonb)", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).
			Updates(updates).Error; err != nil {
			return err
		}
		return transaction.Where("tenant_id = ? AND id = ?", tenantID, taskID).First(&saved).Error
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (repository *supplyChainTaskRepository) LoadFrozenSupplyChainContext(ctx context.Context, tenantID uint, taskID, leaseToken string, now time.Time) ([]model.MessageHub, error) {
	if repository == nil || repository.db == nil || !supplyChainTaskWorkerTenantValid(ctx, tenantID) || strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseToken) == "" {
		return nil, ErrSupplyChainContextUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	var task model.SupplyChainTask
	if err := repository.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).
		First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSupplyChainContextUnavailable
		}
		return nil, err
	}
	if strings.TrimSpace(task.ContextSnapshotJSON) == "" || task.ContextSnapshotJSON == "{}" || task.ContextSnapshotHash == "" {
		return nil, ErrSupplyChainContextUnavailable
	}
	var snapshot model.SupplyChainContextSnapshot
	if err := json.Unmarshal([]byte(task.ContextSnapshotJSON), &snapshot); err != nil {
		return nil, ErrSupplyChainContextUnavailable
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrSupplyChainContextUnavailable
	}
	digest := sha256.Sum256(encoded)
	if !strings.EqualFold(task.ContextSnapshotHash, hex.EncodeToString(digest[:])) || task.ContextMessageCount != uint(len(snapshot.Messages)) || len(snapshot.Messages) == 0 || strings.TrimSpace(snapshot.Coverage) == "" || snapshot.StartAt.IsZero() || snapshot.EndAt.IsZero() || snapshot.EndAt.Before(snapshot.StartAt) || snapshot.Messages[len(snapshot.Messages)-1].ID != task.SystemMessageID {
		return nil, ErrSupplyChainContextUnavailable
	}
	messageIDs := make([]uint64, 0, len(snapshot.Messages))
	seenIDs := make(map[uint64]struct{}, len(snapshot.Messages))
	for _, reference := range snapshot.Messages {
		if reference.ID == 0 || reference.Ref != fmt.Sprintf("hub:%d", reference.ID) || strings.TrimSpace(reference.ContentHash) == "" || strings.TrimSpace(reference.GroupCode) == "" || strings.TrimSpace(reference.AccountID) == "" || strings.TrimSpace(reference.ConversationID) == "" || strings.TrimSpace(reference.SenderID) == "" || strings.TrimSpace(reference.Direction) == "" || reference.OccurredAt.IsZero() {
			return nil, ErrSupplyChainContextUnavailable
		}
		if _, exists := seenIDs[reference.ID]; exists {
			return nil, ErrSupplyChainContextUnavailable
		}
		seenIDs[reference.ID] = struct{}{}
		messageIDs = append(messageIDs, reference.ID)
	}
	var storedMessages []model.MessageHub
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, messageIDs).Find(&storedMessages).Error; err != nil {
		return nil, err
	}
	storedByID := make(map[uint64]model.MessageHub, len(storedMessages))
	for _, message := range storedMessages {
		storedByID[uint64(message.ID)] = message
	}
	orderedMessages := make([]model.MessageHub, 0, len(snapshot.Messages))
	for _, reference := range snapshot.Messages {
		message, exists := storedByID[reference.ID]
		if !exists {
			return nil, ErrSupplyChainContextUnavailable
		}
		canonical, valid, err := canonicalizeSupplyChainMessageHub(ctx, repository.db, tenantID, &message)
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, ErrSupplyChainContextUnavailable
		}
		message = *canonical
		if message.TenantID != tenantID || message.ID == 0 || message.GroupCode != reference.GroupCode || message.AccountID != reference.AccountID || message.ConversationID != reference.ConversationID || message.SenderID != reference.SenderID || message.Direction != reference.Direction || message.RecalledAt != nil || strings.TrimSpace(message.Content) == "" {
			return nil, ErrSupplyChainContextUnavailable
		}
		occurredAt := message.OccurredAt
		if occurredAt == nil {
			occurredAt = &message.SentAt
		}
		if occurredAt == nil || !occurredAt.UTC().Equal(reference.OccurredAt.UTC()) {
			return nil, ErrSupplyChainContextUnavailable
		}
		contentDigest := sha256.Sum256([]byte(message.Content))
		if !strings.EqualFold(reference.ContentHash, hex.EncodeToString(contentDigest[:])) {
			return nil, ErrSupplyChainContextUnavailable
		}
		orderedMessages = append(orderedMessages, message)
	}
	return orderedMessages, nil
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
		Where("tenant_id = ? AND id = ? AND direction = ?", tenantID, systemMessageID, "inbound").
		First(&hub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	if err != nil {
		return nil, err
	}
	canonical, valid, err := canonicalizeSupplyChainMessageHub(ctx, store.database, tenantID, &hub)
	if err != nil {
		return nil, err
	}
	if !valid || canonical.AccountID != accountID {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	hub = *canonical
	if hub.TenantID != tenantID || hub.ID == 0 || uint64(hub.ID) != systemMessageID ||
		hub.Direction != "inbound" || hub.RecalledAt != nil ||
		strings.TrimSpace(hub.GroupCode) == "" || strings.TrimSpace(hub.ConversationID) == "" ||
		strings.TrimSpace(hub.SenderID) == "" || strings.TrimSpace(hub.Content) == "" {
		return nil, ErrSupplyChainExtractionSourceUnavailable
	}
	return &hub, nil
}
