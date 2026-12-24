package repository

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
)

var (
	ErrProfileBatchClaimLost     = errors.New("profile batch claim lost")
	ErrProfileBatchPolicyChanged = errors.New("profile batch policy changed")
)

const (
	profileBatchSource            = "ai_profile"
	defaultProfileBatchTotalLimit = 8
	defaultProfileBatchGroupLimit = 2
	profileBatchGroupWindow       = 30 * time.Second
	profileBatchGroupMemberLimit  = 20
)

type ProfileBatchRepository struct {
	database   *gorm.DB
	commitHook func(*gorm.DB) error
}

func NewProfileBatchRepository() *ProfileBatchRepository {
	return &ProfileBatchRepository{database: dbutil.GetDB()}
}

func NewProfileBatchRepositoryWithDB(database *gorm.DB) *ProfileBatchRepository {
	return &ProfileBatchRepository{database: database}
}

func (r *ProfileBatchRepository) ready() error {
	if r == nil || r.database == nil {
		return ErrCustomerProfileTaskStoreUnavailable
	}
	return nil
}

func NewProfileSubjectProgressRepositoryForBatch(batchRepository *ProfileBatchRepository) *ProfileSubjectProgressRepository {
	if batchRepository == nil {
		return NewProfileSubjectProgressRepository()
	}
	return NewProfileSubjectProgressRepositoryWithDB(batchRepository.database)
}

func profileBatchAdvisoryKey(tenantID uint) int64 {
	digest := sha256.Sum256([]byte(fmt.Sprintf("profile-batch-claim:%d", tenantID)))
	key := int64(binary.BigEndian.Uint64(digest[:8]) & 0x7fffffffffffffff)
	if key == 0 {
		return 1
	}
	return key
}

func normalizedProfileBatchLimits(limits model.ProfileBatchLimits) model.ProfileBatchLimits {
	if limits.Total <= 0 {
		limits.Total = defaultProfileBatchTotalLimit
	}
	if limits.PerGroup <= 0 {
		limits.PerGroup = defaultProfileBatchGroupLimit
	}
	return limits
}

func profileBatchEffectiveReceivedAt(task *model.CustomerProfileTask) time.Time {
	if task == nil {
		return time.Time{}
	}
	if task.ReceivedAt != nil && !task.ReceivedAt.IsZero() {
		return *task.ReceivedAt
	}
	return task.CreatedAt
}

func profileBatchSubjectCondition(subjectKey string) string {
	return "((subject_key <> '' AND subject_key = ?) OR (subject_key = '' AND session_key = ?))"
}

func countActiveProfileBatches(tx *gorm.DB, tenantID uint, now time.Time) (int64, error) {
	var count int64
	err := tx.Model(&model.ProfileBatch{}).
		Where("tenant_id = ? AND status = ? AND claim_token <> '' AND lease_until > ?", tenantID, model.ProfileBatchStatusProcessing, now).
		Count(&count).Error
	return count, err
}

func countActiveProfileGroupBatches(tx *gorm.DB, tenantID uint, platform, accountRef, groupID string, now time.Time) (int64, error) {
	var count int64
	err := tx.Model(&model.ProfileBatch{}).Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_ref = ? AND is_group = ? AND group_id = ? AND status = ? AND claim_token <> '' AND lease_until > ?", tenantID, accountRef, true, groupID, model.ProfileBatchStatusProcessing, now).
		Count(&count).Error
	return count, err
}

func activeProfileBatchForSubject(tx *gorm.DB, tenantID uint, subjectKey string, excludeID uint) (int64, error) {
	var count int64
	query := tx.Model(&model.ProfileBatch{}).
		Where("tenant_id = ? AND subject_key = ? AND status IN ?", tenantID, subjectKey, []string{model.ProfileBatchStatusProcessing, model.ProfileBatchStatusRetry})
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count, err
}

func loadProfileBatchClaim(tx *gorm.DB, tenantID uint, batchID uint) (*model.ProfileBatchClaim, error) {
	var batch model.ProfileBatch
	if err := tx.Where("tenant_id = ? AND id = ?", tenantID, batchID).First(&batch).Error; err != nil {
		return nil, err
	}
	var members []model.ProfileBatchMember
	if err := tx.Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).Order("position ASC, id ASC").Find(&members).Error; err != nil {
		return nil, err
	}
	hubIDs := make([]uint, 0, len(members))
	for _, member := range members {
		hubIDs = append(hubIDs, member.HubID)
	}
	var tasks []model.CustomerProfileTask
	if len(hubIDs) > 0 {
		if err := tx.Where("tenant_id = ? AND batch_id = ? AND hub_id IN ?", tenantID, batch.ID, hubIDs).Order("hub_id ASC").Find(&tasks).Error; err != nil {
			return nil, err
		}
	}
	taskByHub := make(map[uint]model.CustomerProfileTask, len(tasks))
	for _, task := range tasks {
		taskByHub[task.HubID] = task
	}
	orderedTasks := make([]model.CustomerProfileTask, 0, len(members))
	for _, member := range members {
		if task, exists := taskByHub[member.HubID]; exists {
			orderedTasks = append(orderedTasks, task)
		}
	}
	return &model.ProfileBatchClaim{Batch: &batch, Members: members, Tasks: orderedTasks}, nil
}

func (r *ProfileBatchRepository) ClaimBatchHub(ctx context.Context, hubID uint, now time.Time, lease time.Duration, limits model.ProfileBatchLimits) (*model.ProfileBatchClaim, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if hubID == 0 || lease <= 0 {
		return nil, errors.New("profile batch claim requires hub and lease")
	}
	if now.IsZero() {
		now = time.Now()
	}
	limits = normalizedProfileBatchLimits(limits)
	var claimed *model.ProfileBatchClaim
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dbutil.AcquireAdvisoryXactLock(ctx, tx, profileBatchAdvisoryKey(tenantID), 5*time.Second); err != nil {
			return err
		}
		var task model.CustomerProfileTask
		result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).First(&task)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil
		}
		if result.Error != nil {
			return result.Error
		}
		if task.BatchID != nil && *task.BatchID != 0 {
			batchClaim, err := claimExistingProfileBatchTx(tx, tenantID, *task.BatchID, now, lease, limits, hubID)
			if err != nil {
				return err
			}
			claimed = batchClaim
			return nil
		}
		if task.Status != model.CustomerProfileTaskPending && task.Status != model.CustomerProfileTaskRetry {
			return nil
		}
		if task.NextAttemptAt.After(now) {
			return nil
		}
		subjectKey := task.SubjectKey
		if subjectKey == "" {
			subjectKey = task.SessionKey
		}
		batchClaim, err := claimNewProfileBatchTx(tx, tenantID, subjectKey, now, lease, limits, hubID)
		if err != nil {
			return err
		}
		claimed = batchClaim
		return nil
	})
	return claimed, err
}

func (r *ProfileBatchRepository) ClaimBatchDue(ctx context.Context, now time.Time, lease time.Duration, limits model.ProfileBatchLimits, maxTasks int) ([]*model.ProfileBatchClaim, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if lease <= 0 {
		return nil, errors.New("profile batch claim requires lease")
	}
	if now.IsZero() {
		now = time.Now()
	}
	limits = normalizedProfileBatchLimits(limits)
	claims := make([]*model.ProfileBatchClaim, 0)
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dbutil.AcquireAdvisoryXactLock(ctx, tx, profileBatchAdvisoryKey(tenantID), 5*time.Second); err != nil {
			return err
		}
		claimedTasks := 0
		newTaskLimit := maxTasks
		if maxTasks > 1 {
			var dueBatchCount int64
			if err := tx.Model(&model.ProfileBatch{}).
				Where("tenant_id = ? AND ((status = ? AND next_attempt_at <= ?) OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?))",
					tenantID, model.ProfileBatchStatusRetry, now, model.ProfileBatchStatusProcessing, now).
				Count(&dueBatchCount).Error; err != nil {
				return err
			}
			if dueBatchCount > 0 {
				newTaskLimit = maxTasks / 2
				if halfSlots := limits.Total / 2; halfSlots > 0 && newTaskLimit > halfSlots {
					newTaskLimit = halfSlots
				}
				if newTaskLimit < 1 {
					newTaskLimit = 1
				}
			}
		}
		var pendingRows []model.CustomerProfileTask
		if err := tx.Select("subject_key, session_key, hub_id, is_group").
			Where("tenant_id = ? AND status IN ? AND batch_id IS NULL AND next_attempt_at <= ?",
				tenantID, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry}, now).
			Order("is_group ASC, hub_id DESC").Find(&pendingRows).Error; err != nil {
			return err
		}
		candidateKeys := make([]string, 0, len(pendingRows))
		seenCandidates := make(map[string]struct{}, len(pendingRows))
		for _, row := range pendingRows {
			key := row.SubjectKey
			if key == "" {
				key = row.SessionKey
			}
			if key == "" {
				continue
			}
			if _, seen := seenCandidates[key]; seen {
				continue
			}
			seenCandidates[key] = struct{}{}
			candidateKeys = append(candidateKeys, key)
		}
		for _, candidateKey := range candidateKeys {
			if maxTasks > 0 && claimedTasks >= newTaskLimit {
				break
			}
			claim, err := claimNewProfileBatchTx(tx, tenantID, candidateKey, now, lease, limits, 0)
			if err != nil {
				return err
			}
			if claim == nil {
				continue
			}
			claims = append(claims, claim)
			claimedTasks += len(claim.Tasks)
		}
		if maxTasks > 0 && claimedTasks >= maxTasks {
			return nil
		}
		var dueBatches []model.ProfileBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("tenant_id = ? AND ((status = ? AND next_attempt_at <= ?) OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?))",
				tenantID, model.ProfileBatchStatusRetry, now, model.ProfileBatchStatusProcessing, now).
			Order("COALESCE(next_attempt_at, lease_until) ASC, id ASC").
			Find(&dueBatches).Error; err != nil {
			return err
		}
		for index := range dueBatches {
			if maxTasks > 0 && claimedTasks >= maxTasks {
				break
			}
			claim, err := claimExistingProfileBatchTx(tx, tenantID, dueBatches[index].ID, now, lease, limits, 0)
			if err != nil {
				return err
			}
			if claim == nil {
				continue
			}
			claims = append(claims, claim)
			claimedTasks += len(claim.Tasks)
		}
		return nil
	})
	return claims, err
}

func claimExistingProfileBatchTx(tx *gorm.DB, tenantID, batchID uint, now time.Time, lease time.Duration, limits model.ProfileBatchLimits, requestedHubID uint) (*model.ProfileBatchClaim, error) {
	var batch model.ProfileBatch
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenantID, batchID).First(&batch)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if result.Error != nil {
		return nil, result.Error
	}
	if batch.Status == model.ProfileBatchStatusProcessing && batch.LeaseUntil != nil && batch.LeaseUntil.After(now) {
		return nil, nil
	}
	if batch.Status == model.ProfileBatchStatusRetry && batch.NextAttemptAt.After(now) {
		return nil, nil
	}
	if batch.Status != model.ProfileBatchStatusProcessing && batch.Status != model.ProfileBatchStatusRetry {
		return nil, nil
	}
	var memberCount int64
	if err := tx.Model(&model.ProfileBatchMember{}).Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).Count(&memberCount).Error; err != nil {
		return nil, err
	}
	if requestedHubID != 0 {
		var found int64
		if err := tx.Model(&model.ProfileBatchMember{}).Where("tenant_id = ? AND batch_id = ? AND hub_id = ?", tenantID, batch.ID, requestedHubID).Count(&found).Error; err != nil {
			return nil, err
		}
		if found == 0 {
			return nil, nil
		}
	}
	activeSubject, err := activeProfileBatchForSubject(tx, tenantID, batch.SubjectKey, batch.ID)
	if err != nil {
		return nil, err
	}
	if activeSubject > 0 {
		return nil, nil
	}
	activeTotal, err := countActiveProfileBatches(tx, tenantID, now)
	if err != nil {
		return nil, err
	}
	if activeTotal >= int64(limits.Total) {
		return nil, nil
	}
	if batch.IsGroup {
		activeGroup, err := countActiveProfileGroupBatches(tx, tenantID, batch.Platform, batch.AccountRef, batch.GroupID, now)
		if err != nil {
			return nil, err
		}
		if activeGroup >= int64(limits.PerGroup) {
			return nil, nil
		}
	}
	token := uuid.NewString()
	leaseUntil := now.Add(lease)
	generation := batch.Generation + 1
	if err := tx.Model(&model.ProfileBatch{}).
		Where("tenant_id = ? AND id = ?", tenantID, batch.ID).
		Updates(map[string]any{
			"status":          model.ProfileBatchStatusProcessing,
			"claim_token":     token,
			"generation":      generation,
			"lease_until":     leaseUntil,
			"next_attempt_at": now,
			"updated_at":      now,
		}).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).
		Updates(map[string]any{
			"status":      model.CustomerProfileTaskProcessing,
			"claim_token": token,
			"lease_until": leaseUntil,
			"attempts":    gorm.Expr("attempts + 1"),
			"updated_at":  now,
		}).Error; err != nil {
		return nil, err
	}
	return loadProfileBatchClaim(tx, tenantID, batch.ID)
}

func claimNewProfileBatchTx(tx *gorm.DB, tenantID uint, subjectKey string, now time.Time, lease time.Duration, limits model.ProfileBatchLimits, requestedHubID uint) (*model.ProfileBatchClaim, error) {
	if strings.TrimSpace(subjectKey) == "" {
		return nil, nil
	}
	activeSubject, err := activeProfileBatchForSubject(tx, tenantID, subjectKey, 0)
	if err != nil {
		return nil, err
	}
	if activeSubject > 0 {
		return nil, nil
	}
	var first model.CustomerProfileTask
	condition := profileBatchSubjectCondition(subjectKey)
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND status IN ? AND batch_id IS NULL AND next_attempt_at <= ? AND "+condition,
			tenantID, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry}, now, subjectKey, subjectKey).
		Order("hub_id ASC").First(&first)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if result.Error != nil {
		return nil, result.Error
	}
	firstReceived := profileBatchEffectiveReceivedAt(&first)
	windowEnd := firstReceived.Add(profileBatchGroupWindow)
	selected := []model.CustomerProfileTask{first}
	if first.IsGroup {
		var members []model.CustomerProfileTask
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Scopes(messageHubGroupScope(first.Platform)).
			Where("tenant_id = ? AND "+condition+" AND status IN ? AND batch_id IS NULL AND next_attempt_at <= ? AND partition = ? AND policy_version = ? AND account_ref = ? AND is_group = ? AND group_id = ? AND conversation_id = ? AND sender_id = ? AND hub_id >= ? AND COALESCE(received_at, created_at) <= ?",
				tenantID, subjectKey, subjectKey, []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry}, now, first.Partition, first.PolicyVersion, first.AccountRef, first.IsGroup, first.GroupID, first.ConversationID, first.SenderID, first.HubID, windowEnd).
			Order("hub_id ASC").Limit(profileBatchGroupMemberLimit).Find(&members).Error; err != nil {
			return nil, err
		}
		if len(members) == 0 {
			members = []model.CustomerProfileTask{first}
		}
		contained := false
		for _, member := range members {
			if member.HubID == first.HubID {
				contained = true
				break
			}
		}
		if !contained {
			members = append([]model.CustomerProfileTask{first}, members...)
			if len(members) > profileBatchGroupMemberLimit {
				members = members[:profileBatchGroupMemberLimit]
			}
		}
		selected = members
		if len(selected) < profileBatchGroupMemberLimit && now.Before(windowEnd) {
			return nil, nil
		}
	}
	if requestedHubID != 0 {
		included := false
		for _, task := range selected {
			if task.HubID == requestedHubID {
				included = true
				break
			}
		}
		if !included {
			return nil, nil
		}
	}
	activeTotal, err := countActiveProfileBatches(tx, tenantID, now)
	if err != nil {
		return nil, err
	}
	if activeTotal >= int64(limits.Total) {
		return nil, nil
	}
	if first.IsGroup {
		activeGroup, err := countActiveProfileGroupBatches(tx, tenantID, first.Platform, first.AccountRef, first.GroupID, now)
		if err != nil {
			return nil, err
		}
		if activeGroup >= int64(limits.PerGroup) {
			return nil, nil
		}
	}
	token := uuid.NewString()
	leaseUntil := now.Add(lease)
	batch := model.ProfileBatch{
		TenantID: tenantID, Status: model.ProfileBatchStatusProcessing, ClaimToken: token,
		Generation: 1, LeaseUntil: &leaseUntil, NextAttemptAt: now, SubjectKey: subjectKey,
		Platform: first.Platform, AccountRef: first.AccountRef, IsGroup: first.IsGroup,
		GroupID: first.GroupID, ConversationID: first.ConversationID, SenderID: first.SenderID,
		Partition: first.Partition, PolicyVersion: first.PolicyVersion, FirstHubID: first.HubID,
		WindowStart: firstReceived, WindowEnd: windowEnd, MemberCount: len(selected),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Create(&batch).Error; err != nil {
		return nil, err
	}
	memberRows := make([]model.ProfileBatchMember, 0, len(selected))
	for position, task := range selected {
		memberRows = append(memberRows, model.ProfileBatchMember{
			TenantID: tenantID, BatchID: batch.ID, TaskID: task.ID, HubID: task.HubID,
			Position: position, State: model.ProfileBatchMemberPending, CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := tx.Create(&memberRows).Error; err != nil {
		return nil, err
	}
	hubIDs := make([]uint, 0, len(selected))
	for _, task := range selected {
		hubIDs = append(hubIDs, task.HubID)
	}
	update := tx.Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND id IN ? AND batch_id IS NULL AND status IN ?", tenantID, taskIDs(selected), []string{model.CustomerProfileTaskPending, model.CustomerProfileTaskRetry}).
		Updates(map[string]any{
			"status":      model.CustomerProfileTaskProcessing,
			"batch_id":    batch.ID,
			"claim_token": token,
			"lease_until": leaseUntil,
			"attempts":    gorm.Expr("attempts + 1"),
			"updated_at":  now,
		})
	if update.Error != nil {
		return nil, update.Error
	}
	if update.RowsAffected != int64(len(selected)) {
		return nil, ErrProfileBatchClaimLost
	}
	_ = hubIDs
	return loadProfileBatchClaim(tx, tenantID, batch.ID)
}

func taskIDs(tasks []model.CustomerProfileTask) []uint64 {
	ids := make([]uint64, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

func (r *ProfileBatchRepository) SaveBatchRetry(ctx context.Context, batch *model.ProfileBatch, members []model.ProfileBatchMember, nextAttemptAt, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if batch == nil || batch.ID == 0 || batch.ClaimToken == "" || batch.TenantID != tenantID {
		return ErrProfileBatchClaimLost
	}
	if now.IsZero() {
		now = time.Now()
	}
	if nextAttemptAt.IsZero() {
		nextAttemptAt = now.Add(30 * time.Second)
	}
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.ProfileBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, batch.ID).First(&current).Error; err != nil {
			return err
		}
		if current.Status != model.ProfileBatchStatusProcessing || current.ClaimToken != batch.ClaimToken ||
			current.Generation != batch.Generation || current.LeaseUntil == nil || !current.LeaseUntil.After(now) {
			return ErrProfileBatchClaimLost
		}
		for _, member := range members {
			updates := map[string]any{
				"state":           member.State,
				"result_code":     member.ResultCode,
				"effect_status":   member.EffectStatus,
				"result_json":     member.ResultJSON,
				"input_digest":    member.InputDigest,
				"attempts":        member.Attempts,
				"next_attempt_at": member.NextAttemptAt,
				"last_error":      member.LastError,
				"processed_at":    member.ProcessedAt,
				"updated_at":      now,
			}
			if err := tx.Model(&model.ProfileBatchMember{}).
				Where("tenant_id = ? AND batch_id = ? AND hub_id = ?", tenantID, batch.ID, member.HubID).
				Updates(updates).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.ProfileBatch{}).
			Where("tenant_id = ? AND id = ?", tenantID, batch.ID).
			Updates(map[string]any{
				"status":          model.ProfileBatchStatusRetry,
				"claim_token":     "",
				"lease_until":     nil,
				"next_attempt_at": nextAttemptAt,
				"updated_at":      now,
			}).Error; err != nil {
			return err
		}
		return tx.Model(&model.CustomerProfileTask{}).
			Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).
			Updates(map[string]any{
				"status":          model.CustomerProfileTaskRetry,
				"next_attempt_at": nextAttemptAt,
				"claim_token":     "",
				"lease_until":     nil,
				"updated_at":      now,
			}).Error
	})
}

func (r *ProfileBatchRepository) CompleteLegacyBatch(ctx context.Context, batch *model.ProfileBatch, members []model.ProfileBatchMember, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if batch == nil || batch.ID == 0 || batch.ClaimToken == "" || batch.TenantID != tenantID {
		return ErrProfileBatchClaimLost
	}
	if now.IsZero() {
		now = time.Now()
	}
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.ProfileBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, batch.ID).First(&current).Error; err != nil {
			return err
		}
		if current.Status != model.ProfileBatchStatusProcessing || current.ClaimToken != batch.ClaimToken ||
			current.Generation != batch.Generation || current.LeaseUntil == nil || !current.LeaseUntil.After(now) {
			return ErrProfileBatchClaimLost
		}
		if _, err := lockProfileSubjectProgress(tx, tenantID, &current, now); err != nil {
			return err
		}
		maxHub := uint(0)
		for _, member := range members {
			state := member.State
			if state != model.ProfileBatchMemberReview {
				state = model.ProfileBatchMemberCommitted
			}
			effect := member.EffectStatus
			if effect == "" {
				effect = "none"
			}
			if err := tx.Model(&model.ProfileBatchMember{}).
				Where("tenant_id = ? AND batch_id = ? AND hub_id = ?", tenantID, current.ID, member.HubID).
				Updates(map[string]any{
					"state": state, "result_code": member.ResultCode, "effect_status": effect,
					"result_json": member.ResultJSON, "input_digest": member.InputDigest,
					"attempts": member.Attempts, "next_attempt_at": member.NextAttemptAt,
					"last_error": member.LastError, "processed_at": member.ProcessedAt, "updated_at": now,
				}).Error; err != nil {
				return err
			}
			status := model.CustomerProfileTaskCompleted
			if state == model.ProfileBatchMemberReview {
				status = model.CustomerProfileTaskReview
			}
			updates := map[string]any{
				"status": status, "disposition": member.ResultCode, "claim_token": "",
				"lease_until": nil, "updated_at": now,
			}
			if status == model.CustomerProfileTaskCompleted {
				updates["completed_at"] = now
			}
			if err := tx.Model(&model.CustomerProfileTask{}).
				Where("tenant_id = ? AND batch_id = ? AND hub_id = ?", tenantID, current.ID, member.HubID).
				Updates(updates).Error; err != nil {
				return err
			}
			if member.HubID > maxHub {
				maxHub = member.HubID
			}
		}
		if err := tx.Model(&model.ProfileBatch{}).
			Where("tenant_id = ? AND id = ?", tenantID, current.ID).
			Updates(map[string]any{
				"status": model.ProfileBatchStatusCompleted, "claim_token": "",
				"lease_until": nil, "completed_at": now, "updated_at": now,
			}).Error; err != nil {
			return err
		}
		return settleProfileSubjectProgress(tx, tenantID, &current, maxHub, now)
	})
}

type ProfileBatchCommitInput struct {
	Batch         *model.ProfileBatch
	AccountID     uint
	AgentID       uint
	EnforcePolicy bool
	Members       []model.ProfileBatchMember
	Customers     map[uint]*model.Customer
}

type profileBatchCommitMember struct {
	member           model.ProfileBatchMember
	task             model.CustomerProfileTask
	hub              *model.MessageHub
	result           model.ProfileBatchMemberResult
	hasResult        bool
	reviewed         bool
	resultCode       string
	effect           string
	thresholdPending bool
	customer         *model.Customer
	words            []model.ProfileTagVocabulary
	canonical        []model.ProfileBatchTagItem
	suggestions      []model.ProfileBatchTagItem
}

func (r *ProfileBatchRepository) CommitProfileBatch(ctx context.Context, input ProfileBatchCommitInput, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return err
	}
	if input.Batch == nil || input.Batch.ID == 0 || input.Batch.ClaimToken == "" || input.Batch.TenantID != tenantID {
		return ErrProfileBatchClaimLost
	}
	if now.IsZero() {
		now = time.Now()
	}
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedPolicy *model.ProfileEvidencePolicy
		policyInvalidCode := ""
		if input.EnforcePolicy && input.AccountID != 0 {
			var policy model.ProfileEvidencePolicy
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Scopes(messageHubGroupScope(input.Batch.Platform)).Where("tenant_id = ? AND account_id = ? AND module = ? AND is_current = ?", tenantID, input.AccountID, "profile", true).
				First(&policy).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				policyInvalidCode = "policy_unavailable"
			} else if err != nil {
				return err
			} else if policy.Version != input.Batch.PolicyVersion || (policy.Mode != "enforce" && policy.Mode != "paused") ||
				(input.AgentID != 0 && policy.AgentID != input.AgentID) {
				policyInvalidCode = "policy_changed"
			} else {
				lockedPolicy = &policy
			}
		}
		var batch model.ProfileBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, input.Batch.ID).First(&batch).Error; err != nil {
			return err
		}
		if batch.Status != model.ProfileBatchStatusProcessing || batch.ClaimToken != input.Batch.ClaimToken ||
			batch.Generation != input.Batch.Generation || batch.LeaseUntil == nil || !batch.LeaseUntil.After(now) {
			return ErrProfileBatchClaimLost
		}
		var dbMembers []model.ProfileBatchMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).
			Order("position ASC, id ASC").Find(&dbMembers).Error; err != nil {
			return err
		}
		inputByHub := make(map[uint]model.ProfileBatchMember, len(input.Members))
		for _, member := range input.Members {
			inputByHub[member.HubID] = member
		}
		if len(dbMembers) == 0 || len(inputByHub) != len(dbMembers) {
			return ErrProfileBatchClaimLost
		}
		var tasks []model.CustomerProfileTask
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).Order("hub_id ASC").Find(&tasks).Error; err != nil {
			return err
		}
		taskByHub := make(map[uint]model.CustomerProfileTask, len(tasks))
		for _, task := range tasks {
			if task.Status != model.CustomerProfileTaskProcessing {
				return ErrProfileBatchClaimLost
			}
			taskByHub[task.HubID] = task
		}
		if len(taskByHub) != len(dbMembers) {
			return ErrProfileBatchClaimLost
		}
		progress, err := lockProfileSubjectProgress(tx, tenantID, &batch, now)
		if err != nil {
			return err
		}
		_ = progress
		hubIDs := make([]uint, 0, len(dbMembers))
		for _, member := range dbMembers {
			hubIDs = append(hubIDs, member.HubID)
		}
		hubByID := make(map[uint]*model.MessageHub, len(hubIDs))
		var hubs []model.MessageHub
		if err := tx.Where("tenant_id = ? AND id IN ?", tenantID, hubIDs).Find(&hubs).Error; err != nil {
			return err
		}
		for index := range hubs {
			hubByID[hubs[index].ID] = &hubs[index]
		}
		commits := make([]*profileBatchCommitMember, 0, len(dbMembers))
		for _, dbMember := range dbMembers {
			incoming, exists := inputByHub[dbMember.HubID]
			if !exists {
				return ErrProfileBatchClaimLost
			}
			task := taskByHub[dbMember.HubID]
			entry := &profileBatchCommitMember{member: incoming, task: task, hub: hubByID[dbMember.HubID]}
			if incoming.ResultCode == "threshold_pending" {
				entry.thresholdPending = true
				entry.resultCode = "threshold_pending"
				entry.effect = "none"
				commits = append(commits, entry)
				continue
			}
			if incoming.State == model.ProfileBatchMemberValidated {
				if entry.hub == nil || json.Unmarshal([]byte(incoming.ResultJSON), &entry.result) != nil {
					entry.reviewed = true
					entry.resultCode = "source_not_preserved"
					entry.effect = "review"
				} else {
					entry.hasResult = true
					switch entry.result.Outcome {
					case "no_evidence":
						entry.resultCode = "no_evidence"
						entry.effect = "none"
					case "supported":
						entry.resultCode = "supported"
						entry.effect = "none"
					default:
						entry.reviewed = true
						entry.resultCode = "invalid_structure"
						entry.effect = "review"
					}
				}
			} else {
				entry.reviewed = true
				entry.resultCode = incoming.ResultCode
				entry.effect = incoming.EffectStatus
				if entry.effect == "" {
					entry.effect = "review"
				}
			}
			if entry.reviewed && entry.resultCode == "" {
				entry.resultCode = "review"
			}
			if policyInvalidCode != "" && entry.hasResult {
				entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, policyInvalidCode, "review"
			}
			if input.EnforcePolicy && entry.hasResult && input.AgentID != 0 {
				var account model.ChannelAccount
				err := tx.Where("tenant_id = ? AND id = ?", tenantID, input.AccountID).First(&account).Error
				if err != nil || account.Status != 1 || account.CustomerProfileAgentID == nil || *account.CustomerProfileAgentID != input.AgentID {
					entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, "agent_binding_changed", "review"
				}
			}
			commits = append(commits, entry)
		}
		if err := validateProfileBatchSourcesRead(tx, tenantID, commits); err != nil {
			return err
		}
		customerCandidates := make([]*model.Customer, 0)
		seenCustomer := make(map[string]struct{})
		for _, entry := range commits {
			if entry.reviewed || !entry.hasResult || entry.result.Outcome != "supported" || len(entry.result.Items) == 0 {
				continue
			}
			candidate := input.Customers[entry.member.HubID]
			if candidate == nil {
				entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, "identity_conflict", "review"
				continue
			}
			entry.customer = candidate
			key := strings.TrimSpace(candidate.UnifiedID)
			if key == "" {
				entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, "identity_conflict", "review"
				continue
			}
			if _, exists := seenCustomer[key]; !exists {
				seenCustomer[key] = struct{}{}
				customerCandidates = append(customerCandidates, candidate)
			}
		}
		sort.Slice(customerCandidates, func(left, right int) bool {
			return customerCandidates[left].UnifiedID < customerCandidates[right].UnifiedID
		})
		lockedCustomers := make(map[string]*model.Customer, len(customerCandidates))
		for _, candidate := range customerCandidates {
			customer, err := lockOrCreateProfileBatchCustomer(tx, tenantID, candidate, now)
			if err != nil {
				return err
			}
			lockedCustomers[strings.TrimSpace(candidate.UnifiedID)] = customer
		}
		for _, entry := range commits {
			if entry.customer != nil {
				if customer, exists := lockedCustomers[strings.TrimSpace(entry.customer.UnifiedID)]; exists {
					entry.customer = customer
				} else {
					entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, "identity_conflict", "review"
				}
			}
		}
		wordsByVersion := make(map[string][]model.ProfileTagVocabulary)
		for _, entry := range commits {
			if !entry.hasResult || entry.reviewed || entry.result.Outcome != "supported" {
				continue
			}
			version := entry.result.VocabularyVersion
			platform := input.Batch.Platform
			if entry.hub != nil {
				platform = entry.hub.Platform
			}
			key := fmt.Sprintf("%s:%d:%d", platform, input.AccountID, version)
			if _, loaded := wordsByVersion[key]; loaded {
				continue
			}
			var words []model.ProfileTagVocabulary
			query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND version = ?", tenantID, input.AccountID, version)
			if version > 0 {
				if err := query.Order("name ASC").Find(&words).Error; err != nil {
					return err
				}
			}
			wordsByVersion[key] = words
		}
		evidenceIDs := make(map[uint]struct{})
		for _, entry := range commits {
			if !entry.hasResult || entry.reviewed {
				continue
			}
			if entry.hub != nil {
				evidenceIDs[entry.hub.ID] = struct{}{}
			}
			for rawID := range entry.result.EvidenceHashes {
				parsed, err := strconv.ParseUint(strings.TrimSpace(rawID), 10, 64)
				if err == nil && parsed > 0 {
					evidenceIDs[uint(parsed)] = struct{}{}
				}
			}
			for _, item := range entry.result.Items {
				for _, id := range item.EvidenceHubIDs {
					evidenceIDs[id] = struct{}{}
				}
			}
		}
		lockedSources := make(map[uint]model.MessageHub)
		if len(evidenceIDs) > 0 {
			ordered := make([]uint, 0, len(evidenceIDs))
			for id := range evidenceIDs {
				ordered = append(ordered, id)
			}
			sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })
			var sources []model.MessageHub
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("tenant_id = ? AND id IN ?", tenantID, ordered).Order("id ASC").Find(&sources).Error; err != nil {
				return err
			}
			for _, source := range sources {
				lockedSources[source.ID] = source
			}
		}
		for _, entry := range commits {
			if !entry.hasResult || entry.reviewed {
				continue
			}
			if err := validateProfileBatchMemberSourcesLocked(entry, lockedSources); err != nil {
				entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, err.Error(), "review"
				continue
			}
			if entry.hub == nil {
				entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, "source_not_preserved", "review"
				continue
			}
			if entry.result.Outcome == "no_evidence" {
				continue
			}
			platform := entry.hub.Platform
			words := wordsByVersion[fmt.Sprintf("%s:%d:%d", platform, input.AccountID, entry.result.VocabularyVersion)]
			entry.words = words
			entry.canonical, entry.suggestions = resolveProfileBatchVocabulary(entry.result.Items, words)
		}
		sourceWritten := false
		for _, entry := range commits {
			hubID := entry.member.HubID
			if entry.thresholdPending {
				if err := markProfileBatchTaskTx(tx, tenantID, batch.ID, hubID, "threshold_pending", model.CustomerProfileTaskCompleted, now); err != nil {
					return err
				}
				if err := updateProfileBatchMemberStateTx(tx, tenantID, batch.ID, entry.member, model.ProfileBatchMemberCommitted, "threshold_pending", "none", now); err != nil {
					return err
				}
				continue
			}
			if entry.hub == nil {
				if err := settleProfileBatchReviewMember(tx, tenantID, input, &batch, entry, hubID, nil, now); err != nil {
					return err
				}
				continue
			}
			if entry.reviewed || !entry.hasResult {
				row := &model.ProfileTagReceipt{
					TenantID: tenantID, HubID: hubID, Module: "profile", AccountID: input.AccountID,
					Platform: entry.hub.Platform, IsGroup: entry.hub.IsGroup, AgentID: input.AgentID,
					PolicyVersion: batch.PolicyVersion, Mode: "enforce", Eligibility: "eligible",
					InitialPartition: batch.Partition, Partition: batch.Partition, ReceivedAt: entry.hub.CreatedAt,
					ResultCode: entry.resultCode, BatchID: &batch.ID, EffectStatus: entry.effect, CreatedAt: now,
				}
				if lockedPolicy != nil {
					row.Mode = lockedPolicy.Mode
				}
				if err := upsertProfileBatchReceiptTx(tx, tenantID, row, now, false); err != nil {
					return err
				}
				if err := markProfileBatchTaskTx(tx, tenantID, batch.ID, hubID, entry.resultCode, taskStatusForProfileEffect(entry.effect), now); err != nil {
					return err
				}
				if err := updateProfileBatchMemberStateTx(tx, tenantID, batch.ID, entry.member, model.ProfileBatchMemberReview, entry.resultCode, entry.effect, now); err != nil {
					return err
				}
				continue
			}
			if entry.result.Outcome == "no_evidence" {
				row := &model.ProfileTagReceipt{
					TenantID: tenantID, HubID: hubID, Module: "profile", AccountID: input.AccountID,
					Platform: entry.hub.Platform, IsGroup: entry.hub.IsGroup, AgentID: input.AgentID,
					PolicyVersion: batch.PolicyVersion, Mode: "enforce", Eligibility: "eligible",
					InitialPartition: batch.Partition, Partition: batch.Partition, ReceivedAt: entry.hub.CreatedAt,
					ResultCode: "no_evidence", BatchID: &batch.ID, EffectStatus: "none", CreatedAt: now,
				}
				if lockedPolicy != nil {
					row.Mode = lockedPolicy.Mode
				}
				if err := upsertProfileBatchReceiptTx(tx, tenantID, row, now, true); err != nil {
					return err
				}
				if err := markProfileBatchTaskTx(tx, tenantID, batch.ID, hubID, "no_evidence", model.CustomerProfileTaskCompleted, now); err != nil {
					return err
				}
				if err := updateProfileBatchMemberStateTx(tx, tenantID, batch.ID, entry.member, model.ProfileBatchMemberCommitted, "no_evidence", "none", now); err != nil {
					return err
				}
				if err := tx.Model(&model.CustomerProfileTask{}).
					Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).
					Updates(map[string]any{
						"requested_model": entry.result.RequestedModel, "model": entry.result.Model,
						"model_fallback_reason": entry.result.ModelFallbackReason, "updated_at": now,
					}).Error; err != nil {
					return err
				}
				continue
			}
			customer := entry.customer
			if customer == nil {
				if err := settleProfileBatchReviewMember(tx, tenantID, input, &batch, entry, hubID, nil, now); err != nil {
					return err
				}
				continue
			}
			assignments := make([]*model.CustomerTagAssignment, 0, len(entry.canonical))
			evidence := make([]*model.ProfileTagEvidence, 0)
			for _, tag := range entry.canonical {
				assignments = append(assignments, &model.CustomerTagAssignment{
					TenantID: tenantID, CustomerID: customer.ID, Tag: tag.Name,
					Category: tag.Category, Source: profileBatchSource, Confidence: tag.Confidence,
				})
				for _, evidenceHubID := range tag.EvidenceHubIDs {
					source, exists := lockedSources[evidenceHubID]
					if !exists || strings.TrimSpace(source.Content) == "" {
						return ErrProfileEvidenceChanged
					}
					checksum := sha256.Sum256([]byte(source.Content))
					evidence = append(evidence, &model.ProfileTagEvidence{
						TenantID: tenantID, CustomerID: customer.ID, Tag: tag.Name, Platform: entry.hub.Platform,
						AccountID: input.AccountID, AgentID: input.AgentID,
						ConversationID: profileEvidenceConversation(entry.hub), TriggerHubID: entry.hub.ID,
						EvidenceHubID: evidenceHubID, PolicyVersion: batch.PolicyVersion,
						EvidenceSHA256: fmt.Sprintf("%x", checksum[:]), ProcessedAt: now,
					})
				}
			}
			suggestions := make([]*model.ProfileTagSuggestion, 0, len(entry.suggestions))
			for _, suggestion := range entry.suggestions {
				row := profileBatchSuggestion(entry.hub, input.AccountID, input.AgentID, batch.PolicyVersion, suggestion, entry.result.EvidenceHashes, now)
				row.TenantID = tenantID
				row.CustomerID = customer.ID
				suggestions = append(suggestions, row)
			}
			assignmentIDs, err := applyProfileBatchAssignmentsTx(tx, tenantID, customer, entry.hub, assignments, now)
			if err != nil {
				return err
			}
			for _, row := range evidence {
				if assignmentID := assignmentIDs[strings.ToLower(strings.TrimSpace(row.Tag))]; assignmentID != "" {
					row.AssignmentID = assignmentID
				}
				created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
				if created.Error != nil {
					return created.Error
				}
				if created.RowsAffected > 0 && !sourceWritten {
					sourceWritten = true
					if r.commitHook != nil {
						if hookErr := r.commitHook(tx); hookErr != nil {
							return hookErr
						}
					}
				}
			}
			for _, row := range suggestions {
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
					return err
				}
			}
			resultCode := "supported"
			if len(entry.canonical) == 0 {
				resultCode = "suggestion"
			}
			receipt := &model.ProfileTagReceipt{
				TenantID: tenantID, HubID: hubID, Module: "profile", AccountID: input.AccountID,
				Platform: entry.hub.Platform, IsGroup: entry.hub.IsGroup, AgentID: input.AgentID,
				PolicyVersion: batch.PolicyVersion, Mode: "enforce", Eligibility: "eligible",
				InitialPartition: batch.Partition, Partition: batch.Partition, ReceivedAt: entry.hub.CreatedAt,
				ResultCode: resultCode, BatchID: &batch.ID, EffectStatus: "none", CreatedAt: now,
			}
			if lockedPolicy != nil {
				receipt.Mode = lockedPolicy.Mode
			}
			if err := upsertProfileBatchReceiptTx(tx, tenantID, receipt, now, true); err != nil {
				return err
			}
			if err := markProfileBatchTaskTx(tx, tenantID, batch.ID, hubID, resultCode, model.CustomerProfileTaskCompleted, now); err != nil {
				return err
			}
			if err := tx.Model(&model.CustomerProfileTask{}).
				Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).
				Updates(map[string]any{
					"requested_model": entry.result.RequestedModel, "model": entry.result.Model,
					"model_fallback_reason": entry.result.ModelFallbackReason, "updated_at": now,
				}).Error; err != nil {
				return err
			}
			if err := updateProfileBatchMemberStateTx(tx, tenantID, batch.ID, entry.member, model.ProfileBatchMemberCommitted, resultCode, "none", now); err != nil {
				return err
			}
		}
		maxHub := uint(0)
		for _, entry := range commits {
			if entry.thresholdPending {
				continue
			}
			if entry.member.HubID > maxHub {
				maxHub = entry.member.HubID
			}
		}
		if err := tx.Model(&model.ProfileBatch{}).
			Where("tenant_id = ? AND id = ?", tenantID, batch.ID).
			Updates(map[string]any{
				"status":       model.ProfileBatchStatusCompleted,
				"claim_token":  "",
				"lease_until":  nil,
				"completed_at": now,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		return settleProfileSubjectProgress(tx, tenantID, &batch, maxHub, now)
	})
}

func settleProfileBatchReviewMember(tx *gorm.DB, tenantID uint, input ProfileBatchCommitInput, batch *model.ProfileBatch, entry *profileBatchCommitMember, hubID uint, hub *model.MessageHub, now time.Time) error {
	row := &model.ProfileTagReceipt{
		TenantID: tenantID, HubID: hubID, Module: "profile", AccountID: input.AccountID,
		Platform: batch.Platform, IsGroup: batch.IsGroup, AgentID: input.AgentID,
		PolicyVersion: batch.PolicyVersion, Mode: "enforce", Eligibility: "eligible",
		InitialPartition: batch.Partition, Partition: batch.Partition,
		ResultCode: entry.resultCode, BatchID: &batch.ID, EffectStatus: entry.effect, CreatedAt: now,
	}
	if hub != nil {
		row.Platform, row.IsGroup, row.ReceivedAt = hub.Platform, hub.IsGroup, hub.CreatedAt
	}
	if err := upsertProfileBatchReceiptTx(tx, tenantID, row, now, false); err != nil {
		return err
	}
	if err := markProfileBatchTaskTx(tx, tenantID, batch.ID, hubID, entry.resultCode, taskStatusForProfileEffect(entry.effect), now); err != nil {
		return err
	}
	return updateProfileBatchMemberStateTx(tx, tenantID, batch.ID, entry.member, model.ProfileBatchMemberReview, entry.resultCode, entry.effect, now)
}

func taskStatusForProfileEffect(effect string) string {
	if effect == "review" {
		return model.CustomerProfileTaskReview
	}
	return model.CustomerProfileTaskCompleted
}

func markProfileBatchTaskTx(tx *gorm.DB, tenantID, batchID uint, hubID uint, disposition, status string, now time.Time) error {
	updates := map[string]any{
		"status": status, "disposition": disposition, "claim_token": "", "lease_until": nil, "updated_at": now,
	}
	if status == model.CustomerProfileTaskCompleted {
		updates["completed_at"] = now
	}
	return tx.Model(&model.CustomerProfileTask{}).
		Where("tenant_id = ? AND batch_id = ? AND hub_id = ? AND status = ?", tenantID, batchID, hubID, model.CustomerProfileTaskProcessing).
		Updates(updates).Error
}

func updateProfileBatchMemberStateTx(tx *gorm.DB, tenantID, batchID uint, member model.ProfileBatchMember, state, resultCode, effect string, now time.Time) error {
	return tx.Model(&model.ProfileBatchMember{}).
		Where("tenant_id = ? AND batch_id = ? AND hub_id = ?", tenantID, batchID, member.HubID).
		Updates(map[string]any{
			"state":         state,
			"result_code":   resultCode,
			"effect_status": effect,
			"result_json":   member.ResultJSON,
			"input_digest":  member.InputDigest,
			"attempts":      member.Attempts,
			"last_error":    member.LastError,
			"processed_at":  member.ProcessedAt,
			"updated_at":    now,
		}).Error
}

func upsertProfileBatchReceiptTx(tx *gorm.DB, tenantID uint, receipt *model.ProfileTagReceipt, now time.Time, completed bool) error {
	var existing model.ProfileTagReceipt
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND hub_id = ? AND module = ?", tenantID, receipt.HubID, "profile").First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(receipt).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	updates := map[string]any{
		"result_code":    receipt.ResultCode,
		"effect_status":  receipt.EffectStatus,
		"batch_id":       receipt.BatchID,
		"account_id":     receipt.AccountID,
		"agent_id":       receipt.AgentID,
		"policy_version": receipt.PolicyVersion,
		"eligibility":    receipt.Eligibility,
		"partition":      receipt.Partition,
	}
	if completed {
		if err := tx.Model(&model.ProfileTagReceipt{}).
			Where("tenant_id = ? AND hub_id = ? AND module = ? AND first_completed_at IS NULL", tenantID, receipt.HubID, "profile").
			Update("first_completed_at", now).Error; err != nil {
			return err
		}
	}
	return tx.Model(&model.ProfileTagReceipt{}).
		Where("tenant_id = ? AND hub_id = ? AND module = ?", tenantID, receipt.HubID, "profile").
		Updates(updates).Error
}

func lockOrCreateProfileBatchCustomer(tx *gorm.DB, tenantID uint, candidate *model.Customer, now time.Time) (*model.Customer, error) {
	var existing model.Customer
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND unified_id = ?", tenantID, candidate.UnifiedID).First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	created := *candidate
	created.TenantID = tenantID
	if strings.TrimSpace(created.Name) == "" {
		created.Name = created.UnifiedID
	}
	_ = now
	insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&created)
	if insert.Error != nil {
		return nil, insert.Error
	}
	if insert.RowsAffected == 0 {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND unified_id = ?", tenantID, candidate.UnifiedID).First(&existing).Error; err != nil {
			return nil, err
		}
		return &existing, nil
	}
	return &created, nil
}

func applyProfileBatchAssignmentsTx(tx *gorm.DB, tenantID uint, customer *model.Customer, trigger *model.MessageHub, assignments []*model.CustomerTagAssignment, now time.Time) (map[string]string, error) {
	assignmentIDs := make(map[string]string, len(assignments))
	if customer == nil || len(assignments) == 0 {
		return assignmentIDs, nil
	}
	tags := model.GetCustomerTags(customer)
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		seen[strings.ToLower(strings.TrimSpace(tag))] = struct{}{}
	}
	incomingNatural := profileNaturalTime(trigger)
	for _, assignment := range assignments {
		if assignment == nil || strings.TrimSpace(assignment.Tag) == "" {
			continue
		}
		assignment.TenantID = tenantID
		assignment.CustomerID = customer.ID
		var existing model.CustomerTagAssignment
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND customer_id = ? AND tag = ?", tenantID, customer.ID, assignment.Tag).First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		manual := err == nil && (existing.Source == "user" || existing.Source == "manual" || hasManualProfileTagSource(existing.Sources))
		if err == nil && !manual {
			newer, compareErr := existingProfileTagFactNotOlder(tx, tenantID, customer.ID, existing.Tag, trigger.ID, incomingNatural)
			if compareErr != nil {
				return nil, compareErr
			}
			if newer {
				assignmentIDs[strings.ToLower(strings.TrimSpace(assignment.Tag))] = existing.ID
				key := strings.ToLower(strings.TrimSpace(assignment.Tag))
				if _, exists := seen[key]; !exists {
					tags = append(tags, assignment.Tag)
					seen[key] = struct{}{}
				}
				continue
			}
		}
		if err == nil && manual {
			assignmentIDs[strings.ToLower(strings.TrimSpace(assignment.Tag))] = existing.ID
			key := strings.ToLower(strings.TrimSpace(assignment.Tag))
			if _, exists := seen[key]; !exists {
				tags = append(tags, existing.Tag)
				seen[key] = struct{}{}
			}
			continue
		}
		if err == nil {
			existing.Category = assignment.Category
			existing.Confidence = assignment.Confidence
			if existing.Sources == nil {
				existing.Sources = map[string]model.CRMTagSource{}
			}
			existing.Sources = CRMTagSources(&existing)
			existing.Sources[profileBatchSource] = model.CRMTagSource{Category: assignment.Category, Confidence: assignment.Confidence}
			if existing.Source == "" || existing.Source == profileBatchSource {
				existing.Source = profileBatchSource
			}
			if err := tx.Model(&model.CustomerTagAssignment{}).
				Where("tenant_id = ? AND id = ?", tenantID, existing.ID).
				Updates(map[string]any{
					"category": existing.Category, "confidence": existing.Confidence,
					"source": existing.Source, "sources": existing.Sources,
				}).Error; err != nil {
				return nil, err
			}
			assignmentIDs[strings.ToLower(strings.TrimSpace(assignment.Tag))] = existing.ID
		} else {
			assignment.Sources = map[string]model.CRMTagSource{profileBatchSource: {Category: assignment.Category, Confidence: assignment.Confidence}}
			if err := tx.Create(assignment).Error; err != nil {
				return nil, err
			}
			assignmentIDs[strings.ToLower(strings.TrimSpace(assignment.Tag))] = assignment.ID
		}
		key := strings.ToLower(strings.TrimSpace(assignment.Tag))
		if _, exists := seen[key]; !exists {
			tags = append(tags, assignment.Tag)
			seen[key] = struct{}{}
		}
	}
	if err := model.SetCustomerTags(customer, tags); err != nil {
		return nil, err
	}
	if err := tx.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", tenantID, customer.ID).Update("tags", customer.Tags).Error; err != nil {
		return nil, err
	}
	return assignmentIDs, nil
}

func hasManualProfileTagSource(sources map[string]model.CRMTagSource) bool {
	if len(sources) == 0 {
		return false
	}
	_, user := sources["user"]
	_, manual := sources["manual"]
	return user || manual
}

func existingProfileTagFactNotOlder(tx *gorm.DB, tenantID uint, customerID, tag string, incomingHubID uint, incomingNatural time.Time) (bool, error) {
	type factRow struct {
		TriggerHubID uint
		OccurredAt   *time.Time
		SentAt       time.Time
		CreatedAt    time.Time
	}
	var rows []factRow
	err := tx.Table("profile_tag_evidence AS e").
		Select("e.trigger_hub_id, m.occurred_at, m.sent_at, m.created_at").
		Joins("JOIN message_hub AS m ON m.id = e.trigger_hub_id AND m.tenant_id = e.tenant_id").
		Where("e.tenant_id = ? AND e.customer_id = ? AND lower(e.tag) = lower(?)", tenantID, customerID, tag).
		Order("COALESCE(NULLIF(m.occurred_at, TIMESTAMP '0001-01-01 00:00:00'), NULLIF(m.sent_at, TIMESTAMP '0001-01-01 00:00:00'), m.created_at) DESC, e.trigger_hub_id DESC").
		Limit(1).Scan(&rows).Error
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	row := rows[0]
	existingNatural := row.CreatedAt
	if row.OccurredAt != nil && !row.OccurredAt.IsZero() {
		existingNatural = *row.OccurredAt
	} else if !row.SentAt.IsZero() {
		existingNatural = row.SentAt
	}
	if existingNatural.After(incomingNatural) {
		return true, nil
	}
	if existingNatural.Equal(incomingNatural) && row.TriggerHubID > incomingHubID {
		return true, nil
	}
	return false, nil
}

func resolveProfileBatchVocabulary(items []model.ProfileBatchTagItem, words []model.ProfileTagVocabulary) ([]model.ProfileBatchTagItem, []model.ProfileBatchTagItem) {
	byName := make(map[string]model.ProfileTagVocabulary, len(words)*2)
	for _, word := range words {
		byName[strings.ToLower(strings.TrimSpace(word.Name))] = word
		for _, synonym := range word.Synonyms {
			byName[strings.ToLower(strings.TrimSpace(synonym))] = word
		}
	}
	canonical := make([]model.ProfileBatchTagItem, 0, len(items))
	indexes := make(map[string]int, len(items))
	suggestions := make([]model.ProfileBatchTagItem, 0, len(items))
	for _, item := range items {
		if word, found := byName[strings.ToLower(strings.TrimSpace(item.Name))]; found {
			item.Name = word.Name
			item.Category = word.Category
			key := strings.ToLower(strings.TrimSpace(word.Name))
			if index, exists := indexes[key]; exists {
				merged := &canonical[index]
				if item.Confidence > merged.Confidence {
					merged.Confidence = item.Confidence
				}
				for _, evidenceID := range item.EvidenceHubIDs {
					foundID := false
					for _, existing := range merged.EvidenceHubIDs {
						if existing == evidenceID {
							foundID = true
							break
						}
					}
					if !foundID {
						merged.EvidenceHubIDs = append(merged.EvidenceHubIDs, evidenceID)
					}
				}
			} else {
				indexes[key] = len(canonical)
				canonical = append(canonical, item)
			}
			continue
		}
		suggestions = append(suggestions, item)
	}
	return canonical, suggestions
}

func profileBatchSuggestion(hub *model.MessageHub, accountID, agentID, policyVersion uint, item model.ProfileBatchTagItem, hashes map[string]string, now time.Time) *model.ProfileTagSuggestion {
	ids, _ := json.Marshal(item.EvidenceHubIDs)
	key := fmt.Sprintf("%d:%d:%s:%s", hub.TenantID, hub.ID, item.Name, string(ids))
	hash := sha256.Sum256([]byte(key))
	evidenceHashes := model.JSONMap{}
	for _, id := range item.EvidenceHubIDs {
		if value, exists := hashes[strconv.FormatUint(uint64(id), 10)]; exists {
			evidenceHashes[strconv.FormatUint(uint64(id), 10)] = value
		}
	}
	return &model.ProfileTagSuggestion{
		RequestID: fmt.Sprintf("%x", hash[:]), Platform: hub.Platform, AccountID: accountID,
		AgentID: agentID, ConversationID: profileEvidenceConversation(hub), TriggerHubID: hub.ID,
		Name: item.Name, Category: item.Category, Confidence: item.Confidence,
		EvidenceHubIDs: model.JSONInts(item.EvidenceHubIDs), EvidenceHashes: evidenceHashes,
		PolicyVersion: policyVersion, Status: "pending", CreatedAt: now,
	}
}

func validateProfileBatchSourcesRead(tx *gorm.DB, tenantID uint, commits []*profileBatchCommitMember) error {
	ids := make(map[uint]struct{})
	for _, entry := range commits {
		if entry.reviewed || !entry.hasResult {
			continue
		}
		if entry.hub != nil {
			ids[entry.hub.ID] = struct{}{}
		}
		for rawID := range entry.result.EvidenceHashes {
			parsed, err := strconv.ParseUint(strings.TrimSpace(rawID), 10, 64)
			if err == nil && parsed > 0 {
				ids[uint(parsed)] = struct{}{}
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ordered := make([]uint, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	var sources []model.MessageHub
	if err := tx.Where("tenant_id = ? AND id IN ?", tenantID, ordered).Find(&sources).Error; err != nil {
		return err
	}
	locked := make(map[uint]model.MessageHub, len(sources))
	for _, source := range sources {
		locked[source.ID] = source
	}
	for _, entry := range commits {
		if entry.reviewed || !entry.hasResult {
			continue
		}
		if err := validateProfileBatchMemberSourcesLocked(entry, locked); err != nil {
			entry.reviewed, entry.hasResult, entry.resultCode, entry.effect = true, false, err.Error(), "review"
		}
	}
	return nil
}

var errProfileBatchSourceInvalid = errors.New("invalid_evidence")

func validateProfileBatchMemberSourcesLocked(entry *profileBatchCommitMember, sources map[uint]model.MessageHub) error {
	if entry == nil || entry.hub == nil {
		return errProfileBatchSourceInvalid
	}
	trigger, exists := sources[entry.hub.ID]
	if !exists {
		return errProfileBatchSourceInvalid
	}
	if !validPersistedProfileEvidenceSource(&trigger, &trigger) {
		return errProfileBatchSourceInvalid
	}
	triggerHash := sha256.Sum256([]byte(trigger.Content))
	if expected := entry.result.EvidenceHashes[strconv.FormatUint(uint64(trigger.ID), 10)]; expected != fmt.Sprintf("%x", triggerHash[:]) {
		return errProfileBatchSourceInvalid
	}
	if entry.result.Outcome == "no_evidence" {
		if len(entry.result.Items) != 0 {
			return errProfileBatchSourceInvalid
		}
		return nil
	}
	if entry.result.Outcome != "supported" || len(entry.result.Items) == 0 {
		return errProfileBatchSourceInvalid
	}
	seenNames := make(map[string]struct{}, len(entry.result.Items))
	for _, item := range entry.result.Items {
		name := cleanProfileBatchTagName(item.Name)
		if name == "" || item.Confidence <= 0 || item.Confidence > 1 || len(item.EvidenceHubIDs) == 0 {
			return errProfileBatchSourceInvalid
		}
		if _, duplicate := seenNames[strings.ToLower(name)]; duplicate {
			return errProfileBatchSourceInvalid
		}
		seenNames[strings.ToLower(name)] = struct{}{}
		triggerIncluded := false
		for _, id := range item.EvidenceHubIDs {
			if id == trigger.ID {
				triggerIncluded = true
			}
			source, exists := sources[id]
			if !exists || !validPersistedProfileEvidenceSource(&trigger, &source) {
				return errProfileBatchSourceInvalid
			}
			checksum := sha256.Sum256([]byte(source.Content))
			if expected := entry.result.EvidenceHashes[strconv.FormatUint(uint64(id), 10)]; expected != fmt.Sprintf("%x", checksum[:]) {
				return errProfileBatchSourceInvalid
			}
		}
		if !triggerIncluded {
			return errProfileBatchSourceInvalid
		}
	}
	return nil
}

func cleanProfileBatchTagName(raw string) string {
	return strings.TrimSpace(raw)
}

func profileEvidenceConversation(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	if hub.IsGroup {
		return strings.TrimSpace(hub.GroupID)
	}
	return strings.TrimSpace(hub.ConversationID)
}
