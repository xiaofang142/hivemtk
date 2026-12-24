package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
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
	if strings.TrimSpace(hub.GroupCode) == "" || strings.TrimSpace(hub.AccountID) == "" {
		return errors.New("customer profile task requires platform and account identity")
	}
	if strings.TrimSpace(hub.ConversationID) == "" && strings.TrimSpace(hub.SenderID) == "" && (!hub.IsGroup || strings.TrimSpace(hub.GroupID) == "") {
		return errors.New("customer profile task requires conversation identity")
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
		GroupCode: hub.GroupCode, AccountRef: strings.TrimSpace(hub.AccountID), IsGroup: hub.IsGroup,
		GroupID: groupID, ConversationID: strings.TrimSpace(hub.ConversationID), SenderID: strings.TrimSpace(hub.SenderID),
		Partition: partition, PolicyVersion: policyVersion, ReceivedAt: &receivedAt,
		Status: model.CustomerProfileTaskPending, NextAttemptAt: now,
	}
	return r.database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}},
		DoNothing: true,
	}).Create(task).Error
}

func (r *CustomerProfileTaskRepository) HasActiveTaskForSubject(ctx context.Context, subjectKey, sessionKey string) (bool, error) {
	if err := r.ready(); err != nil {
		return false, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(subjectKey) == "" && strings.TrimSpace(sessionKey) == "" {
		return false, nil
	}
	var count int64
	query := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND status IN ?", tenantID, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry, model.CustomerProfileTaskProcessing})
	if strings.TrimSpace(subjectKey) != "" {
		query = query.Where("subject_key = ?", subjectKey)
	} else {
		query = query.Where("session_key = ?", sessionKey)
	}
	err = query.Limit(1).Count(&count).Error
	return count > 0, err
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
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.CustomerProfileTask{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ? AND (block_deadline IS NULL OR block_deadline > ?)", tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now, now).
			Updates(map[string]any{
				"status":         model.CustomerProfileTaskCompleted,
				"completed_at":   now,
				"last_error":     "",
				"claim_token":    "",
				"lease_until":    nil,
				"failure_reason": "",
				"block_deadline": nil,
				"updated_at":     now,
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
	if task.BlockDeadline != nil {
		if !task.BlockDeadline.After(now) {
			return ErrCustomerProfileTaskClaimLost
		}
		if leaseUntil.After(*task.BlockDeadline) {
			leaseUntil = *task.BlockDeadline
		}
	}
	result := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ? AND (block_deadline IS NULL OR block_deadline > ?)",
			tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now, now).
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
	return r.scheduleRetryAt(ctx, task, time.Now(), nextAttemptAt, lastError, nil, nil, "")
}

func (r *CustomerProfileTaskRepository) ScheduleFailureRetryAt(ctx context.Context, task *model.CustomerProfileTask, now, nextAttemptAt time.Time, lastError string, firstFailureAt, blockDeadline *time.Time, failureReason string) error {
	return r.scheduleRetryAt(ctx, task, now, nextAttemptAt, lastError, firstFailureAt, blockDeadline, failureReason)
}

func (r *CustomerProfileTaskRepository) scheduleRetryAt(ctx context.Context, task *model.CustomerProfileTask, now, nextAttemptAt time.Time, lastError string, firstFailureAt, blockDeadline *time.Time, failureReason string) error {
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
	if now.IsZero() {
		now = time.Now()
	}
	if nextAttemptAt.IsZero() {
		nextAttemptAt = now.Add(time.Minute)
	}
	updates := map[string]any{
		"status":          model.CustomerProfileTaskRetry,
		"next_attempt_at": nextAttemptAt,
		"last_error":      truncateForColumn(lastError, 4096),
		"claim_token":     "",
		"lease_until":     nil,
	}
	if firstFailureAt != nil {
		updates["first_failure_at"] = firstFailureAt
	}
	if blockDeadline != nil {
		updates["block_deadline"] = blockDeadline
	}
	if failureReason != "" {
		updates["failure_reason"] = failureReason
	}
	result := r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ? AND (block_deadline IS NULL OR block_deadline > ?)",
			tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now, now).
		Updates(updates)
	if err := ensureCustomerProfileTaskClaim(result); err != nil {
		return err
	}
	task.Status = model.CustomerProfileTaskRetry
	task.NextAttemptAt = nextAttemptAt
	task.LastError = truncateForColumn(lastError, 4096)
	task.ClaimToken = ""
	task.LeaseUntil = nil
	if firstFailureAt != nil {
		task.FirstFailureAt = firstFailureAt
	}
	if blockDeadline != nil {
		task.BlockDeadline = blockDeadline
	}
	if failureReason != "" {
		task.FailureReason = failureReason
	}
	return nil
}

func (r *CustomerProfileTaskRepository) CheckClaim(ctx context.Context, task *model.CustomerProfileTask, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if task == nil || task.ID == 0 || task.ClaimToken == "" || task.TenantID != tenantID {
		return ErrCustomerProfileTaskClaimLost
	}
	if now.IsZero() {
		now = time.Now()
	}
	var count int64
	err = r.database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > ? AND (block_deadline IS NULL OR block_deadline > ?)",
			tenantID, task.ID, model.CustomerProfileTaskProcessing, task.ClaimToken, now, now).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrCustomerProfileTaskClaimLost
	}
	return nil
}

func (r *CustomerProfileTaskRepository) IsolateTask(ctx context.Context, tenantID uint, hubID uint, expectedToken, memberID, reasonCode, stage, checkpointJSON string, failureEvent *AgentWorkFailureEvent, receiptResultCode string, now time.Time) (*model.AgentQualityReview, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	if tenantID == 0 || hubID == 0 || now.IsZero() {
		return nil, ErrCustomerProfileTenantRequired
	}
	if !tenant.IsSystemScope(ctx) {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid != tenantID {
			return nil, ErrCustomerProfileTenantRequired
		}
	}
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	if checkpointJSON != "" && !json.Valid([]byte(checkpointJSON)) {
		return nil, ErrCustomerProfileTaskClaimLost
	}
	if reasonCode == "" {
		reasonCode = "isolated"
	}
	workID := strconv.FormatUint(uint64(hubID), 10)
	var isolatedReview *model.AgentQualityReview
	err := r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var task model.CustomerProfileTask
		if err := tx.Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&task).Error; err != nil {
			return err
		}
		switch task.Status {
		case model.CustomerProfileTaskReview, model.CustomerProfileTaskCompleted:
			return nil
		}
		if expectedToken != "" {
			if task.Status != model.CustomerProfileTaskProcessing || task.ClaimToken != expectedToken {
				return ErrCustomerProfileTaskClaimLost
			}
		}
		review := &model.AgentQualityReview{TenantID: tenantID, WorkType: model.AgentWorkTypeProfileTask,
			WorkID: workID, MemberID: memberID, Stage: stage, ReasonCode: reasonCode,
			Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending,
			CheckpointJSON: checkpointJSON, Reason: reasonCode}
		if review.CheckpointJSON == "" {
			review.CheckpointJSON = "{}"
		}
		var preparedEvent *AgentWorkFailureEvent
		if failureEvent != nil {
			copied := *failureEvent
			copied.TenantID, copied.WorkType, copied.WorkID = tenantID, model.AgentWorkTypeProfileTask, workID
			if copied.MemberID == "" {
				copied.MemberID = memberID
			}
			if copied.Stage == "" {
				copied.Stage = stage
			}
			if copied.Now.IsZero() {
				copied.Now = now
			}
			if copied.BlockBudget <= 0 {
				copied.BlockBudget = 14 * time.Minute
			}
			if copied.ReasonCode == "" {
				copied.ReasonCode = reasonCode
			}
			preparedEvent = &copied
		}
		if existingFailure, findErr := findAgentWorkFailureTx(tx, tenantID, AgentWorkFailureEvent{TenantID: tenantID,
			WorkType: model.AgentWorkTypeProfileTask, WorkID: workID, MemberID: memberID, Stage: stage, Now: now}); findErr == nil && existingFailure != nil {
			if existingFailure.InputDigest != "" {
				review.InputDigest = strings.TrimSpace(existingFailure.InputDigest)
				if preparedEvent != nil && preparedEvent.InputDigest == "" {
					preparedEvent.InputDigest = strings.TrimSpace(existingFailure.InputDigest)
				}
			}
			if existingFailure.StructureVersion != "" {
				review.StructureVersion = existingFailure.StructureVersion
				if preparedEvent != nil && preparedEvent.StructureVersion == "" {
					preparedEvent.StructureVersion = existingFailure.StructureVersion
				}
			}
		}
		_, failure, isolateErr := isolateAgentWorkFailureTx(tx, tenantID, model.AgentWorkTypeProfileTask,
			workID, memberID, stage, reasonCode, review.CheckpointJSON, preparedEvent, review, now)
		if isolateErr != nil {
			return isolateErr
		}
		storedReview := review
		if failure.ReviewID != 0 {
			var loaded model.AgentQualityReview
			if findReviewErr := tx.Where("tenant_id = ? AND id = ?", tenantID, failure.ReviewID).First(&loaded).Error; findReviewErr == nil {
				storedReview = &loaded
			}
		}
		updates := map[string]any{
			"status": model.CustomerProfileTaskReview, "claim_token": "", "lease_until": nil,
			"next_attempt_at": now, "failure_reason": reasonCode, "isolated_at": now,
			"generation": gorm.Expr("CASE WHEN generation < 1 THEN 2 ELSE generation + 1 END"),
		}
		if failure.FirstFailureAt != nil {
			updates["first_failure_at"] = failure.FirstFailureAt
		}
		if failure.BlockDeadline != nil {
			updates["block_deadline"] = failure.BlockDeadline
		}
		if err := tx.Model(&model.CustomerProfileTask{}).Where("tenant_id = ? AND id = ?", tenantID, task.ID).Updates(updates).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&model.ProfileTagReceipt{}) {
			receiptUpdates := map[string]any{"effect_status": "review"}
			if receiptResultCode != "" {
				receiptUpdates["result_code"] = receiptResultCode
			}
			if err := tx.Model(&model.ProfileTagReceipt{}).
				Where("tenant_id = ? AND hub_id = ? AND module = ? AND first_completed_at IS NULL", tenantID, hubID, "profile").
				Updates(receiptUpdates).Error; err != nil {
				return err
			}
		}
		isolatedReview = storedReview
		return nil
	})
	return isolatedReview, err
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
		"tenant_id = ? AND (block_deadline IS NULL OR block_deadline > ?) AND ((status IN ? AND next_attempt_at <= ?) OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?))",
		tenantID,
		now,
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
		AND earlier.status IN ?
	)`, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry, model.CustomerProfileTaskProcessing})
}

func claimCustomerProfileTask(database *gorm.DB, tenantID uint, task *model.CustomerProfileTask, now time.Time, lease time.Duration) error {
	token := uuid.NewString()
	leaseUntil := now.Add(lease)
	if task.BlockDeadline != nil {
		if !task.BlockDeadline.After(now) {
			return ErrCustomerProfileTaskClaimLost
		}
		if leaseUntil.After(*task.BlockDeadline) {
			leaseUntil = *task.BlockDeadline
		}
	}
	result := database.Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id = ?", tenantID, task.ID).
		Updates(map[string]any{
			"status":      model.CustomerProfileTaskProcessing,
			"claim_token": token,
			"lease_until": leaseUntil,
			"attempts":    gorm.Expr("attempts + 1"),
			"generation":  gorm.Expr("CASE WHEN generation < 1 THEN 2 ELSE generation + 1 END"),
		})
	if err := _db.EnsureAffected(result); err != nil {
		return err
	}
	task.Status = model.CustomerProfileTaskProcessing
	task.ClaimToken = token
	task.LeaseUntil = &leaseUntil
	task.Attempts++
	if task.Generation < 1 {
		task.Generation = 1
	}
	task.Generation++
	return nil
}
