package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainMatchStateUnavailable = errors.New("supply-chain match state unavailable")
	ErrSupplyChainMatchStateInvalid     = errors.New("supply-chain match state invalid")
)

type SupplyChainMatchTaskStateRepository interface {
	ListDueSupplyChainMatchTaskIDs(context.Context, uint, int) ([]string, error)
	RecordSupplyChainMatchTaskState(context.Context, uint, string, string, string) error
	QueueSupplyChainMatchRecompute(context.Context, uint, []string) error
}

type supplyChainMatchTaskStateRepository struct {
	database *gorm.DB
}

func NewSupplyChainMatchTaskStateRepositoryWithDB(database *gorm.DB) SupplyChainMatchTaskStateRepository {
	return &supplyChainMatchTaskStateRepository{database: database}
}

func supplyChainMatchStateTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID
}

func supplyChainMatchTaskStateRetryDeadline(status string, attempts uint, now time.Time) *time.Time {
	if status != model.SupplyChainMatchTaskStateRetryable {
		return nil
	}
	deadline := now.Add(supplyChainMatchTaskStateRetryDelay(attempts))
	return &deadline
}

func supplyChainMatchTaskStateRetryDelay(attempts uint) time.Duration {
	switch {
	case attempts <= 1:
		return time.Minute
	case attempts == 2:
		return 5 * time.Minute
	case attempts == 3:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

func validSupplyChainMatchTaskStateStatus(status string) bool {
	switch status {
	case model.SupplyChainMatchTaskStateCompleted, model.SupplyChainMatchTaskStateRetryable, model.SupplyChainMatchTaskStateExhausted:
		return true
	default:
		return false
	}
}

func (repository *supplyChainMatchTaskStateRepository) ListDueSupplyChainMatchTaskIDs(ctx context.Context, tenantID uint, limit int) ([]string, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchStateTenantAllowed(ctx, tenantID) || limit <= 0 {
		return nil, ErrSupplyChainMatchStateInvalid
	}
	var taskIDs []string
	err := repository.database.WithContext(ctx).
		Model(&model.SupplyChainTask{}).
		Joins("LEFT JOIN supply_chain_match_task_states ON supply_chain_match_task_states.tenant_id = supply_chain_tasks.tenant_id AND supply_chain_match_task_states.task_id = supply_chain_tasks.id").
		Where("supply_chain_tasks.tenant_id = ? AND supply_chain_tasks.status = ? AND (supply_chain_match_task_states.id IS NULL OR (supply_chain_match_task_states.status = ? AND supply_chain_match_task_states.attempts < ? AND (supply_chain_match_task_states.next_retry_at IS NULL OR supply_chain_match_task_states.next_retry_at <= ?)))", tenantID, model.SupplyChainStatusComplete, model.SupplyChainMatchTaskStateRetryable, model.SupplyChainMatchTaskStateMaxAttempts, time.Now().UTC()).
		Order("COALESCE(supply_chain_match_task_states.next_retry_at, supply_chain_tasks.updated_at) ASC").
		Order("supply_chain_tasks.id ASC").
		Limit(limit).
		Pluck("supply_chain_tasks.id", &taskIDs).Error
	if err != nil {
		return nil, ErrSupplyChainMatchStateUnavailable
	}
	return taskIDs, nil
}

func (repository *supplyChainMatchTaskStateRepository) QueueSupplyChainMatchRecompute(ctx context.Context, tenantID uint, itemIDs []string) error {
	if repository == nil || repository.database == nil || !supplyChainMatchStateTenantAllowed(ctx, tenantID) {
		return ErrSupplyChainMatchStateInvalid
	}
	normalized := make([]string, 0, len(itemIDs))
	seen := make(map[string]struct{}, len(itemIDs))
	for _, itemID := range itemIDs {
		itemID = strings.TrimSpace(itemID)
		if itemID == "" || len(itemID) > 64 {
			continue
		}
		if _, exists := seen[itemID]; exists {
			continue
		}
		seen[itemID] = struct{}{}
		normalized = append(normalized, itemID)
		if len(normalized) >= 500 {
			break
		}
	}
	if len(normalized) == 0 {
		return nil
	}
	err := repository.database.WithContext(ctx).
		Where("tenant_id = ? AND task_id IN (?)", tenantID,
			repository.database.Model(&model.SupplyChainTaskItem{}).
				Select("task_id").
				Where("tenant_id = ? AND item_id IN ?", tenantID, normalized)).
		Delete(&model.SupplyChainMatchTaskState{}).Error
	if err != nil {
		return ErrSupplyChainMatchStateUnavailable
	}
	return nil
}

func (repository *supplyChainMatchTaskStateRepository) RecordSupplyChainMatchTaskState(ctx context.Context, tenantID uint, taskID, status, failureCode string) error {
	if repository == nil || repository.database == nil || !supplyChainMatchStateTenantAllowed(ctx, tenantID) {
		return ErrSupplyChainMatchStateInvalid
	}
	taskID = strings.TrimSpace(taskID)
	failureCode = strings.TrimSpace(failureCode)
	if taskID == "" || len(taskID) > 64 || len(failureCode) > 64 || !validSupplyChainMatchTaskStateStatus(status) {
		return ErrSupplyChainMatchStateInvalid
	}
	if status == model.SupplyChainMatchTaskStateCompleted {
		failureCode = ""
	}
	return repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Where("tenant_id = ? AND id = ? AND status = ?", tenantID, taskID, model.SupplyChainStatusComplete).First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainMatchStateInvalid
			}
			return ErrSupplyChainMatchStateUnavailable
		}
		now := time.Now()
		attempts := uint(1)
		var existing model.SupplyChainMatchTaskState
		if err := transaction.Where("tenant_id = ? AND task_id = ?", tenantID, taskID).First(&existing).Error; err == nil {
			attempts = existing.Attempts + 1
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainMatchStateUnavailable
		}
		if status == model.SupplyChainMatchTaskStateRetryable && attempts >= model.SupplyChainMatchTaskStateMaxAttempts {
			status = model.SupplyChainMatchTaskStateExhausted
		}
		nextRetryAt := supplyChainMatchTaskStateRetryDeadline(status, attempts, now)
		state := model.SupplyChainMatchTaskState{
			TenantID: tenantID, TaskID: taskID, Status: status, FailureCode: failureCode,
			Attempts: attempts, NextRetryAt: nextRetryAt, CreatedAt: now, UpdatedAt: now,
		}
		if err := transaction.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "tenant_id"}, {Name: "task_id"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"status":        status,
				"failure_code":  failureCode,
				"attempts":      attempts,
				"next_retry_at": nextRetryAt,
				"updated_at":    now,
			}),
		}).Create(&state).Error; err != nil {
			return ErrSupplyChainMatchStateUnavailable
		}
		return nil
	})
}
