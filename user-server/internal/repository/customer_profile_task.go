package repository

import (
	"context"
	"errors"
	"strings"
	"time"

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
		SubjectKey:    sessionKey,
		Partition:     "fresh",
		ReceivedAt:    &now,
		Status:        model.CustomerProfileTaskPending,
		NextAttemptAt: now,
	}
	return r.database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}},
		DoNothing: true,
	}).Create(task).Error
}

func (r *CustomerProfileTaskRepository) AcceptProfileHub(ctx context.Context, hub *model.MessageHub, sessionKey, subjectKey, partition string, policyVersion uint, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if hub == nil || hub.ID == 0 || hub.TenantID != tenantID || strings.TrimSpace(sessionKey) == "" || strings.TrimSpace(subjectKey) == "" {
		return errors.New("customer profile task requires hub, session and subject")
	}
	if partition == "" {
		partition = "fresh"
	}
	if now.IsZero() {
		now = time.Now()
	}
	receivedAt := hub.CreatedAt
	if receivedAt.IsZero() {
		receivedAt = now
	}
	groupID := ""
	if hub.IsGroup {
		groupID = strings.TrimSpace(hub.GroupID)
		if groupID == "" {
			groupID = strings.TrimSpace(hub.ConversationID)
		}
	}
	task := &model.CustomerProfileTask{
		TenantID: tenantID, HubID: hub.ID, SessionKey: sessionKey, SubjectKey: subjectKey,
		Platform: hub.Platform, AccountRef: strings.TrimSpace(hub.AccountID), IsGroup: hub.IsGroup,
		GroupID: groupID, ConversationID: strings.TrimSpace(hub.ConversationID), SenderID: strings.TrimSpace(hub.SenderID),
		Partition: partition, PolicyVersion: policyVersion, ReceivedAt: &receivedAt,
		Status: model.CustomerProfileTaskPending, NextAttemptAt: now,
	}
	return r.database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}},
		DoNothing: true,
	}).Create(task).Error
}

func (r *CustomerProfileTaskRepository) ClaimHub(ctx context.Context, hubID uint, now time.Time, lease time.Duration) (*model.CustomerProfileTask, error) {
	batchRepo := NewProfileBatchRepositoryWithDB(r.database)
	claim, err := batchRepo.ClaimBatchHub(ctx, hubID, now, lease, model.ProfileBatchLimits{})
	if err != nil || claim == nil {
		return nil, err
	}
	for index := range claim.Tasks {
		if claim.Tasks[index].HubID == hubID {
			task := claim.Tasks[index]
			return &task, nil
		}
	}
	return nil, nil
}

func (r *CustomerProfileTaskRepository) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.CustomerProfileTask, error) {
	if r == nil || r.database == nil {
		return nil, ErrCustomerProfileTaskStoreUnavailable
	}
	if lease <= 0 {
		return nil, errors.New("customer profile task claim requires lease")
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	batchRepo := NewProfileBatchRepositoryWithDB(r.database)
	claims, err := batchRepo.ClaimBatchDue(ctx, now, lease, model.ProfileBatchLimits{}, limit)
	if err != nil {
		return nil, err
	}
	claimed := make([]model.CustomerProfileTask, 0, limit)
	for _, claim := range claims {
		claimed = append(claimed, claim.Tasks...)
	}
	return claimed, nil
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
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.CustomerProfileTask{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ?", tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now).
			Updates(map[string]any{
				"status":       model.CustomerProfileTaskCompleted,
				"completed_at": now,
				"last_error":   "",
				"claim_token":  "",
				"lease_until":  nil,
				"updated_at":   now,
			})
		if err := ensureCustomerProfileTaskClaim(result); err != nil {
			return err
		}
		task.Status = model.CustomerProfileTaskCompleted
		task.CompletedAt = &now
		if task.BatchID == nil || *task.BatchID == 0 {
			return nil
		}
		var batch model.ProfileBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, *task.BatchID).First(&batch).Error; err != nil {
			return err
		}
		if batch.Status != model.ProfileBatchStatusProcessing || batch.ClaimToken != task.ClaimToken {
			return nil
		}
		var remaining int64
		if err := tx.Model(&model.CustomerProfileTask{}).
			Where("tenant_id = ? AND batch_id = ? AND status IN ?", tenantID, batch.ID, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry, model.CustomerProfileTaskProcessing}).
			Count(&remaining).Error; err != nil {
			return err
		}
		if remaining > 0 {
			return nil
		}
		if err := tx.Model(&model.ProfileBatch{}).
			Where("tenant_id = ? AND id = ?", tenantID, batch.ID).
			Updates(map[string]any{
				"status": model.ProfileBatchStatusCompleted, "claim_token": "",
				"lease_until": nil, "completed_at": now, "updated_at": now,
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.ProfileBatchMember{}).
			Where("tenant_id = ? AND batch_id = ? AND hub_id = ? AND state = ?", tenantID, batch.ID, task.HubID, model.ProfileBatchMemberPending).
			Updates(map[string]any{"state": model.ProfileBatchMemberCommitted, "result_code": "completed", "effect_status": "none", "updated_at": now}).Error; err != nil {
			return err
		}
		maxHub := batch.FirstHubID
		var tasks []model.CustomerProfileTask
		if err := tx.Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).Find(&tasks).Error; err != nil {
			return err
		}
		for _, row := range tasks {
			if row.HubID > maxHub {
				maxHub = row.HubID
			}
		}
		return settleProfileSubjectProgress(tx, tenantID, &batch, maxHub, now)
	})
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
