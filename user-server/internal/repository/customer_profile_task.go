package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrCustomerProfileTaskStoreUnavailable = errors.New("customer profile task repository not initialized")
	ErrCustomerProfileTaskClaimLost        = errors.New("customer profile task claim lost")
)

type CustomerProfileTaskRepository struct {
	database *gorm.DB
}

func NewCustomerProfileTaskRepository() *CustomerProfileTaskRepository {
	return NewCustomerProfileTaskRepositoryWithDB(_db.GetDB())
}

func NewCustomerProfileTaskRepositoryWithDB(database *gorm.DB) *CustomerProfileTaskRepository {
	return &CustomerProfileTaskRepository{database: database}
}

func (r *CustomerProfileTaskRepository) ready() error {
	if r == nil || r.database == nil {
		return ErrCustomerProfileTaskStoreUnavailable
	}
	return nil
}

func customerProfileTaskTenantID(ctx context.Context) (uint, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrCustomerProfileTenantRequired
	}
	return tenantID, nil
}

func (r *CustomerProfileTaskRepository) Accept(ctx context.Context, hubID uint, sessionKey string, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if hubID == 0 || sessionKey == "" {
		return errors.New("customer profile task requires hub and session")
	}
	if now.IsZero() {
		now = time.Now()
	}
	task := &model.CustomerProfileTask{
		TenantID:      tenantID,
		HubID:         hubID,
		SessionKey:    sessionKey,
		Status:        model.CustomerProfileTaskPending,
		NextAttemptAt: now,
	}
	return r.database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}},
		DoNothing: true,
	}).Create(task).Error
}

func (r *CustomerProfileTaskRepository) ClaimHub(ctx context.Context, hubID uint, now time.Time, lease time.Duration) (*model.CustomerProfileTask, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if hubID == 0 || lease <= 0 {
		return nil, errors.New("customer profile task claim requires hub and lease")
	}
	if now.IsZero() {
		now = time.Now()
	}
	var claimed *model.CustomerProfileTask
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var task model.CustomerProfileTask
		result := runnableCustomerProfileTasks(tx, tenantID, now).
			Where("hub_id = ?", hubID).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			First(&task)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil
		}
		if result.Error != nil {
			return result.Error
		}
		if err := claimCustomerProfileTask(tx, tenantID, &task, now, lease); err != nil {
			return err
		}
		claimed = &task
		return nil
	})
	return claimed, err
}

func (r *CustomerProfileTaskRepository) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.CustomerProfileTask, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if lease <= 0 {
		return nil, errors.New("customer profile task claim requires lease")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	claimed := make([]model.CustomerProfileTask, 0, limit)
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var due []model.CustomerProfileTask
		if err := runnableCustomerProfileTasks(tx, tenantID, now).
			Order("next_attempt_at ASC, hub_id ASC").
			Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Find(&due).Error; err != nil {
			return err
		}
		for i := range due {
			if err := claimCustomerProfileTask(tx, tenantID, &due[i], now, lease); err != nil {
				return err
			}
			claimed = append(claimed, due[i])
		}
		return nil
	})
	return claimed, err
}

func (r *CustomerProfileTaskRepository) Complete(ctx context.Context, task *model.CustomerProfileTask, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if task == nil || task.ID == 0 || task.ClaimToken == "" || task.TenantID != tenantID {
		return errors.New("customer profile task completion requires a tenant claim")
	}
	if now.IsZero() {
		now = time.Now()
	}
	result := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ?", tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now).
		Updates(map[string]any{
			"status":       model.CustomerProfileTaskCompleted,
			"completed_at": now,
			"last_error":   "",
			"claim_token":  "",
			"lease_until":  nil,
		})
	return ensureCustomerProfileTaskClaim(result)
}

func (r *CustomerProfileTaskRepository) RecordModelSelectionAndRenewClaim(ctx context.Context, task *model.CustomerProfileTask, now time.Time, lease time.Duration) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if task == nil || task.ID == 0 || task.ClaimToken == "" || task.TenantID != tenantID || lease <= 0 {
		return errors.New("customer profile task renewal requires a tenant claim")
	}
	if now.IsZero() {
		now = time.Now()
	}
	leaseUntil := now.Add(lease)
	result := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ?", tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now).
		Updates(map[string]any{
			"lease_until":           leaseUntil,
			"requested_model":       task.RequestedModel,
			"model":                 task.Model,
			"model_fallback_reason": task.ModelFallbackReason,
		})
	if err := ensureCustomerProfileTaskClaim(result); err != nil {
		return err
	}
	task.LeaseUntil = &leaseUntil
	return nil
}

func (r *CustomerProfileTaskRepository) GetByHub(ctx context.Context, hubID uint) (*model.CustomerProfileTask, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var task model.CustomerProfileTask
	err = r.database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *CustomerProfileTaskRepository) ScheduleRetry(ctx context.Context, task *model.CustomerProfileTask, nextAttemptAt time.Time, lastError string) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if task == nil || task.ID == 0 || task.ClaimToken == "" || task.TenantID != tenantID {
		return errors.New("customer profile task retry requires a tenant claim")
	}
	if nextAttemptAt.IsZero() {
		nextAttemptAt = time.Now().Add(time.Minute)
	}
	result := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ?", tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, time.Now()).
		Updates(map[string]any{
			"status":          model.CustomerProfileTaskRetry,
			"next_attempt_at": nextAttemptAt,
			"last_error":      truncateForColumn(lastError, 4096),
			"claim_token":     "",
			"lease_until":     nil,
		})
	return ensureCustomerProfileTaskClaim(result)
}

func ensureCustomerProfileTaskClaim(result *gorm.DB) error {
	if result == nil {
		return gorm.ErrInvalidDB
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrCustomerProfileTaskClaimLost
	}
	return nil
}

func dueCustomerProfileTasks(database *gorm.DB, tenantID uint, now time.Time) *gorm.DB {
	return database.Where(
		"tenant_id = ? AND ((status IN ? AND next_attempt_at <= ?) OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?))",
		tenantID,
		[]string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry},
		now,
		model.CustomerProfileTaskProcessing,
		now,
	)
}

func runnableCustomerProfileTasks(database *gorm.DB, tenantID uint, now time.Time) *gorm.DB {
	return dueCustomerProfileTasks(database, tenantID, now).Where(`NOT EXISTS (
		SELECT 1
		FROM customer_profile_tasks earlier
		WHERE earlier.tenant_id = customer_profile_tasks.tenant_id
		AND earlier.session_key = customer_profile_tasks.session_key
		AND earlier.hub_id < customer_profile_tasks.hub_id
		AND earlier.status <> ?
	)`, model.CustomerProfileTaskCompleted)
}

func claimCustomerProfileTask(database *gorm.DB, tenantID uint, task *model.CustomerProfileTask, now time.Time, lease time.Duration) error {
	token := uuid.NewString()
	leaseUntil := now.Add(lease)
	result := database.Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ?", tenantID, task.ID).
		Updates(map[string]any{
			"status":      model.CustomerProfileTaskProcessing,
			"claim_token": token,
			"lease_until": leaseUntil,
			"attempts":    gorm.Expr("attempts + 1"),
		})
	if err := _db.EnsureAffected(result); err != nil {
		return err
	}
	task.Status = model.CustomerProfileTaskProcessing
	task.ClaimToken = token
	task.LeaseUntil = &leaseUntil
	task.Attempts++
	return nil
}
