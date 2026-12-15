package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAgentQualityReviewInvalid = errors.New("agent quality review is invalid")

type AgentQualityReviewRepository interface {
	Register(ctx context.Context, review *model.AgentQualityReview) (*model.AgentQualityReview, error)
	GetByIdentity(ctx context.Context, workType, workID, memberID, stage, reasonCode string) (*model.AgentQualityReview, error)
}

type agentQualityReviewRepo struct {
	db *gorm.DB
}

func NewAgentQualityReviewRepository() AgentQualityReviewRepository {
	return &agentQualityReviewRepo{db: dbutil.GetDB()}
}

func NewAgentQualityReviewRepositoryWithDB(db *gorm.DB) AgentQualityReviewRepository {
	return &agentQualityReviewRepo{db: db}
}

func agentQualityReviewTenant(ctx context.Context) (uint, error) {
	id, ok := tenant.FromContext(ctx)
	if !ok || id == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrAgentQualityReviewInvalid
	}
	return id, nil
}

func registerAgentQualityReviewTx(tx *gorm.DB, review *model.AgentQualityReview) (*model.AgentQualityReview, error) {
	if tx == nil || review == nil || review.TenantID == 0 || strings.TrimSpace(review.WorkType) == "" ||
		strings.TrimSpace(review.WorkID) == "" || strings.TrimSpace(review.ReasonCode) == "" {
		return nil, ErrAgentQualityReviewInvalid
	}
	if review.Stage == "" {
		review.Stage = model.AgentWorkStageAnalyse
	}
	if review.Source == "" {
		review.Source = model.AgentQualityReviewSourceFailureIsolation
	}
	if review.Status == "" {
		review.Status = model.AgentQualityReviewStatusPending
	}
	if review.CheckpointJSON == "" {
		review.CheckpointJSON = "{}"
	}
	result := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "work_type"}, {Name: "work_id"},
			{Name: "member_id"}, {Name: "stage"}, {Name: "reason_code"}},
		DoNothing: true,
	}).Create(review)
	if result.Error != nil {
		return nil, result.Error
	}
	var stored model.AgentQualityReview
	if err := tx.Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ? AND reason_code = ?",
		review.TenantID, review.WorkType, review.WorkID, review.MemberID, review.Stage, review.ReasonCode).Take(&stored).Error; err != nil {
		return nil, err
	}
	return &stored, nil
}

func (r *agentQualityReviewRepo) Register(ctx context.Context, review *model.AgentQualityReview) (*model.AgentQualityReview, error) {
	if r == nil || r.db == nil || review == nil {
		return nil, gorm.ErrInvalidDB
	}
	tenantID, err := agentQualityReviewTenant(ctx)
	if err != nil {
		return nil, err
	}
	if review.TenantID == 0 {
		review.TenantID = tenantID
	}
	if review.TenantID != tenantID {
		return nil, ErrAgentQualityReviewInvalid
	}
	var stored *model.AgentQualityReview
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var registerErr error
		stored, registerErr = registerAgentQualityReviewTx(tx, review)
		return registerErr
	})
	return stored, err
}

func (r *agentQualityReviewRepo) GetByIdentity(ctx context.Context, workType, workID, memberID, stage, reasonCode string) (*model.AgentQualityReview, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	tenantID, err := agentQualityReviewTenant(ctx)
	if err != nil {
		return nil, err
	}
	var review model.AgentQualityReview
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND work_type = ? AND work_id = ? AND member_id = ? AND stage = ? AND reason_code = ?",
		tenantID, workType, workID, memberID, stage, reasonCode).First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &review, nil
}
