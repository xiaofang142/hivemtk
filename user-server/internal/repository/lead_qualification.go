package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LeadQualificationRepository interface {
	CurrentPolicy(context.Context, uint, string, uint, uint) (*model.AgentQualityPolicy, error)
	SaveReceipts(context.Context, []model.AgentQualityReceipt) error
}

type leadQualificationRepo struct{ db *gorm.DB }

func NewLeadQualificationRepository() LeadQualificationRepository {
	return NewLeadQualificationRepositoryWithDB(_db.GetDB())
}

func NewLeadQualificationRepositoryWithDB(db *gorm.DB) LeadQualificationRepository {
	return &leadQualificationRepo{db: db}
}

func (r *leadQualificationRepo) CurrentPolicy(ctx context.Context, tenantID uint, platform string, accountID, agentID uint) (*model.AgentQualityPolicy, error) {
	if r == nil || r.db == nil || tenantID == 0 || tenant.WriteTenantID(ctx) != tenantID || platform == "" || accountID == 0 || agentID == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrLeadTenantRequired
	}
	if !r.db.Migrator().HasTable(&model.AgentQualityPolicy{}) {
		return nil, nil
	}
	var policy model.AgentQualityPolicy
	err := r.db.WithContext(ctx).Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND agent_id = ? AND module = ? AND is_current = ?", tenantID, accountID, agentID, "lead", true).Order("version DESC").Take(&policy).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &policy, nil
}

func (r *leadQualificationRepo) SaveReceipts(ctx context.Context, receipts []model.AgentQualityReceipt) error {
	if r == nil || r.db == nil || len(receipts) == 0 {
		return nil
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || tenant.IsSystemScope(ctx) {
		return ErrLeadTenantRequired
	}
	for index := range receipts {
		if receipts[index].TenantID != tenantID || receipts[index].HubID == 0 || receipts[index].Module != "lead" || receipts[index].AccountID == 0 || receipts[index].AgentID == 0 {
			return ErrLeadAnalysisIdentity
		}
	}
	db := dbFromCtx(ctx).WithContext(ctx)
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}},
		DoUpdates: clause.AssignmentColumns([]string{"policy_version", "eligibility", "partition", "result_code", "first_completed_at", "effect_status"}),
	}).Create(&receipts).Error
}
