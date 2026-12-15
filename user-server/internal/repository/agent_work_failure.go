package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAgentWorkFailureInvalid = errors.New("agent work failure is invalid")

type AgentWorkFailureEvent struct {
	TenantID         uint
	WorkType         string
	WorkID           string
	MemberID         string
	Stage            string
	InputDigest      string
	StructureVersion string
	FailureClass     string
	ReasonCode       string
	Reason           string
	SettlementID     string
	CheckpointJSON   string
	BlockBudget      time.Duration
	Now              time.Time
}

type AgentWorkFailureRepository interface {
	Get(ctx context.Context, workType, workID, memberID, stage string) (*model.AgentWorkFailure, error)
	ListByWork(ctx context.Context, workType, workID string) ([]model.AgentWorkFailure, error)
	Record(ctx context.Context, event AgentWorkFailureEvent) (*model.AgentWorkFailure, error)
	UpdateSchedule(ctx context.Context, tenantID uint, id uint64, nextAttemptAt *time.Time, now time.Time) error
	Resolve(ctx context.Context, workType, workID, memberID, stage string, now time.Time) error
	ResolveWork(ctx context.Context, workType, workID string, now time.Time) error
	ListDueForIsolation(ctx context.Context, workType string, now time.Time, horizon time.Duration, limit int) ([]model.AgentWorkFailure, error)
}

type agentWorkFailureRepo struct {
	db *gorm.DB
}

func NewAgentWorkFailureRepository() AgentWorkFailureRepository {
	return &agentWorkFailureRepo{db: dbutil.GetDB()}
}

func NewAgentWorkFailureRepositoryWithDB(db *gorm.DB) AgentWorkFailureRepository {
	return &agentWorkFailureRepo{db: db}
}

func agentWorkFailureTenant(ctx context.Context, explicit uint) (uint, error) {
	if tenant.IsSystemScope(ctx) {
		if explicit == 0 {
			return 0, ErrAgentWorkFailureInvalid
		}
		return explicit, nil
	}
	id, ok := tenant.FromContext(ctx)
	if !ok || id == 0 {
		return 0, ErrAgentWorkFailureInvalid
	}
	if explicit != 0 && explicit != id {
		return 0, ErrAgentWorkFailureInvalid
	}
	return id, nil
}

func normalizeAgentWorkFailureEvent(event *AgentWorkFailureEvent) error {
	if event == nil || event.TenantID == 0 || strings.TrimSpace(event.WorkType) == "" || strings.TrimSpace(event.WorkID) == "" {
		return ErrAgentWorkFailureInvalid
	}
	if event.Stage == "" {
		event.Stage = model.AgentWorkStageAnalyse
	}
	if event.Now.IsZero() {
		return ErrAgentWorkFailureInvalid
	}
	if event.BlockBudget <= 0 {
		return ErrAgentWorkFailureInvalid
	}
	if event.CheckpointJSON != "" && !json.Valid([]byte(event.CheckpointJSON)) {
		return ErrAgentWorkFailureInvalid
	}
	return nil
}

func findAgentWorkFailureTx(tx *gorm.DB, tenantID uint, event AgentWorkFailureEvent) (*model.AgentWorkFailure, error) {
	var row model.AgentWorkFailure
	err := tx.Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ?",
		tenantID, event.WorkType, event.WorkID, event.MemberID, event.Stage).
		Clauses(clause.Locking{Strength: "UPDATE"}).First(&row).Error
	if err == nil {
		return &row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row = model.AgentWorkFailure{TenantID: tenantID, WorkType: event.WorkType, WorkID: event.WorkID,
		MemberID: event.MemberID, Stage: event.Stage, InputDigest: event.InputDigest,
		StructureVersion: event.StructureVersion, Status: model.AgentWorkFailureStatusActive,
		FailureClass: event.FailureClass, ReasonCode: event.ReasonCode, Reason: event.Reason,
		CheckpointJSON: "{}"}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "work_type"}, {Name: "work_id"}, {Name: "member_id"}, {Name: "stage"}},
		DoNothing: true,
	}).Create(&row).Error; err != nil {
		return nil, err
	}
	if err := tx.Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ?",
		tenantID, event.WorkType, event.WorkID, event.MemberID, event.Stage).
		Clauses(clause.Locking{Strength: "UPDATE"}).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func recordAgentWorkFailureTx(tx *gorm.DB, event AgentWorkFailureEvent) (*model.AgentWorkFailure, error) {
	if err := normalizeAgentWorkFailureEvent(&event); err != nil {
		return nil, err
	}
	row, err := findAgentWorkFailureTx(tx, event.TenantID, event)
	if err != nil {
		return nil, err
	}
	if row.Status != model.AgentWorkFailureStatusActive {
		return row, nil
	}
	if event.SettlementID != "" && row.LastSettlementID == event.SettlementID {
		return row, nil
	}
	if strings.TrimSpace(row.InputDigest) != event.InputDigest || row.StructureVersion != event.StructureVersion {
		row.ParseFailures = 0
		row.ToolFailures = 0
		row.InputDigest = event.InputDigest
		row.StructureVersion = event.StructureVersion
	}
	if row.Stage == "" {
		row.Stage = event.Stage
	}
	if row.FirstFailureAt == nil {
		row.FirstFailureAt = timePointer(event.Now)
	}
	if row.BlockDeadline == nil && row.FirstFailureAt != nil {
		deadline := row.FirstFailureAt.Add(event.BlockBudget)
		row.BlockDeadline = &deadline
	}
	row.FailureClass = event.FailureClass
	if event.ReasonCode != "" {
		row.ReasonCode = event.ReasonCode
	}
	row.Reason = event.Reason
	row.FailureCount++
	switch event.FailureClass {
	case model.AgentFailureClassParse:
		row.ParseFailures++
	case model.AgentFailureClassToolUnavailable, model.AgentFailureClassRateLimited, model.AgentFailureClassTimeout, model.AgentFailureClassEffectFailed:
		row.ToolFailures++
	}
	row.LastFailureAt = timePointer(event.Now)
	if event.SettlementID != "" {
		row.LastSettlementID = event.SettlementID
	}
	if event.CheckpointJSON != "" {
		row.CheckpointJSON = event.CheckpointJSON
	}
	updates := map[string]any{
		"input_digest": row.InputDigest, "structure_version": row.StructureVersion,
		"failure_class": row.FailureClass, "reason_code": row.ReasonCode, "reason": row.Reason,
		"parse_failures": row.ParseFailures, "tool_failures": row.ToolFailures, "failure_count": row.FailureCount,
		"first_failure_at": row.FirstFailureAt, "last_failure_at": row.LastFailureAt,
		"block_deadline": row.BlockDeadline, "last_settlement_id": row.LastSettlementID,
		"checkpoint_json": row.CheckpointJSON, "updated_at": event.Now,
	}
	if err := tx.Model(&model.AgentWorkFailure{}).Where("id = ? AND tenant_id = ?", row.ID, event.TenantID).Updates(updates).Error; err != nil {
		return nil, err
	}
	row.UpdatedAt = event.Now
	return row, nil
}

func isolateAgentWorkFailureTx(tx *gorm.DB, tenantID uint, workType, workID, memberID, stage, reasonCode, checkpointJSON string,
	event *AgentWorkFailureEvent, review *model.AgentQualityReview, now time.Time) (*model.AgentQualityReview, *model.AgentWorkFailure, error) {
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	if review == nil {
		review = &model.AgentQualityReview{TenantID: tenantID, WorkType: workType, WorkID: workID, MemberID: memberID,
			Stage: stage, ReasonCode: reasonCode, Source: model.AgentQualityReviewSourceFailureIsolation,
			Status: model.AgentQualityReviewStatusPending, CheckpointJSON: checkpointJSON}
	}
	if review.TenantID == 0 {
		review.TenantID = tenantID
	}
	if review.TenantID != tenantID || review.WorkType != workType || review.WorkID != workID || review.MemberID != memberID || review.Stage != stage {
		return nil, nil, ErrAgentWorkFailureInvalid
	}
	if review.ReasonCode == "" {
		review.ReasonCode = reasonCode
	}
	if review.ReasonCode == "" {
		return nil, nil, ErrAgentWorkFailureInvalid
	}
	if checkpointJSON != "" {
		if !json.Valid([]byte(checkpointJSON)) {
			return nil, nil, ErrAgentWorkFailureInvalid
		}
		review.CheckpointJSON = checkpointJSON
	}
	storedReview, err := registerAgentQualityReviewTx(tx, review)
	if err != nil {
		return nil, nil, err
	}
	row, err := findAgentWorkFailureTx(tx, tenantID, AgentWorkFailureEvent{TenantID: tenantID, WorkType: workType,
		WorkID: workID, MemberID: memberID, Stage: stage, Now: now})
	if err != nil {
		return nil, nil, err
	}
	if event != nil {
		prepared := *event
		prepared.TenantID = tenantID
		prepared.WorkType = workType
		prepared.WorkID = workID
		prepared.MemberID = memberID
		prepared.Stage = stage
		if prepared.Now.IsZero() {
			prepared.Now = now
		}
		if prepared.BlockBudget <= 0 {
			prepared.BlockBudget = 14 * time.Minute
		}
		row, err = recordAgentWorkFailureTx(tx, prepared)
		if err != nil {
			return nil, nil, err
		}
	}
	if row.Status == model.AgentWorkFailureStatusIsolated {
		if row.ReviewID != 0 && storedReview.ID != 0 && row.ReviewID != storedReview.ID {
			var existing model.AgentQualityReview
			if findErr := tx.Where("id = ? AND tenant_id = ?", row.ReviewID, tenantID).First(&existing).Error; findErr == nil {
				storedReview = &existing
			}
		}
		return storedReview, row, nil
	}
	overdue := 0
	if row.BlockDeadline != nil && now.After(*row.BlockDeadline) {
		overdue = int(now.Sub(*row.BlockDeadline).Seconds())
		if overdue < 1 {
			overdue = 1
		}
	}
	if checkpointJSON != "" {
		row.CheckpointJSON = checkpointJSON
	}
	if strings.TrimSpace(row.InputDigest) == "" && review.InputDigest != "" {
		row.InputDigest = review.InputDigest
	}
	if row.StructureVersion == "" && review.StructureVersion != "" {
		row.StructureVersion = review.StructureVersion
	}
	if row.FirstFailureAt == nil {
		row.FirstFailureAt = timePointer(now)
		deadline := now.Add(14 * time.Minute)
		row.BlockDeadline = &deadline
	}
	if row.FailureClass == "" && review.ReasonCode != "" {
		row.FailureClass = review.ReasonCode
	}
	if row.Reason == "" {
		row.Reason = review.Reason
	}
	if review.FailureID == 0 {
		review.FailureID = row.ID
	}
	updates := map[string]any{
		"status": model.AgentWorkFailureStatusIsolated, "isolated_at": now, "next_attempt_at": nil,
		"isolated_overdue_seconds": overdue, "review_id": storedReview.ID, "reason_code": storedReview.ReasonCode,
		"checkpoint_json": row.CheckpointJSON, "input_digest": row.InputDigest, "structure_version": row.StructureVersion,
		"first_failure_at": row.FirstFailureAt, "block_deadline": row.BlockDeadline,
		"failure_class": row.FailureClass, "reason": row.Reason, "updated_at": now,
	}
	if err := tx.Model(&model.AgentWorkFailure{}).Where("id = ? AND tenant_id = ?", row.ID, tenantID).Updates(updates).Error; err != nil {
		return nil, nil, err
	}
	if storedReview.FailureID != row.ID {
		_ = tx.Model(&model.AgentQualityReview{}).Where("id = ? AND tenant_id = ?", storedReview.ID, tenantID).Update("failure_id", row.ID).Error
	}
	row.Status = model.AgentWorkFailureStatusIsolated
	row.IsolatedAt = timePointer(now)
	row.NextAttemptAt = nil
	row.ReviewID = storedReview.ID
	row.IsolatedOverdueSeconds = overdue
	row.UpdatedAt = now
	return storedReview, row, nil
}

func (r *agentWorkFailureRepo) Get(ctx context.Context, workType, workID, memberID, stage string) (*model.AgentWorkFailure, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	tenantID, err := agentWorkFailureTenant(ctx, 0)
	if err != nil {
		return nil, err
	}
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	var row model.AgentWorkFailure
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ?",
		tenantID, workType, workID, memberID, stage).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *agentWorkFailureRepo) ListByWork(ctx context.Context, workType, workID string) ([]model.AgentWorkFailure, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	tenantID, err := agentWorkFailureTenant(ctx, 0)
	if err != nil {
		return nil, err
	}
	var rows []model.AgentWorkFailure
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND work_type = ? AND work_id = ?", tenantID, workType, workID).
		Order("stage ASC, member_id ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *agentWorkFailureRepo) Record(ctx context.Context, event AgentWorkFailureEvent) (*model.AgentWorkFailure, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	tenantID, err := agentWorkFailureTenant(ctx, event.TenantID)
	if err != nil {
		return nil, err
	}
	event.TenantID = tenantID
	var stored *model.AgentWorkFailure
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var recordErr error
		stored, recordErr = recordAgentWorkFailureTx(tx, event)
		return recordErr
	})
	return stored, err
}

func (r *agentWorkFailureRepo) UpdateSchedule(ctx context.Context, tenantID uint, id uint64, nextAttemptAt *time.Time, now time.Time) error {
	if r == nil || r.db == nil || id == 0 {
		return gorm.ErrInvalidDB
	}
	scopedTenant, err := agentWorkFailureTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now()
	}
	result := r.db.WithContext(ctx).Model(&model.AgentWorkFailure{}).
		Where("tenant_id = ? AND id = ? AND status = ?", scopedTenant, id, model.AgentWorkFailureStatusActive).
		Updates(map[string]any{"next_attempt_at": nextAttemptAt, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrAgentWorkFailureInvalid
	}
	return nil
}

func (r *agentWorkFailureRepo) Resolve(ctx context.Context, workType, workID, memberID, stage string, now time.Time) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	tenantID, err := agentWorkFailureTenant(ctx, 0)
	if err != nil {
		return err
	}
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	if now.IsZero() {
		now = time.Now()
	}
	return r.db.WithContext(ctx).Model(&model.AgentWorkFailure{}).
		Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ? AND status = ?",
			tenantID, workType, workID, memberID, stage, model.AgentWorkFailureStatusActive).
		Updates(map[string]any{"status": model.AgentWorkFailureStatusResolved, "parse_failures": 0,
			"tool_failures": 0, "next_attempt_at": nil, "updated_at": now}).Error
}

func (r *agentWorkFailureRepo) ResolveWork(ctx context.Context, workType, workID string, now time.Time) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	tenantID, err := agentWorkFailureTenant(ctx, 0)
	if err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now()
	}
	return r.db.WithContext(ctx).Model(&model.AgentWorkFailure{}).
		Where("tenant_id = ? AND work_type = ? AND work_id = ? AND status = ?", tenantID, workType, workID, model.AgentWorkFailureStatusActive).
		Updates(map[string]any{"status": model.AgentWorkFailureStatusResolved, "parse_failures": 0,
			"tool_failures": 0, "next_attempt_at": nil, "updated_at": now}).Error
}

func (r *agentWorkFailureRepo) ListDueForIsolation(ctx context.Context, workType string, now time.Time, horizon time.Duration, limit int) ([]model.AgentWorkFailure, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	if !tenant.IsSystemScope(ctx) || now.IsZero() || horizon < 0 || strings.TrimSpace(workType) == "" {
		return nil, ErrAgentWorkFailureInvalid
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []model.AgentWorkFailure
	err := r.db.WithContext(ctx).Where("status = ? AND work_type = ? AND block_deadline IS NOT NULL AND block_deadline <= ?",
		model.AgentWorkFailureStatusActive, workType, now.Add(horizon)).
		Order("block_deadline ASC, id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func timePointer(value time.Time) *time.Time {
	return &value
}
