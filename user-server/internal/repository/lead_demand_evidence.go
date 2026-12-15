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

type LeadDemandEvidenceRepository interface {
	CreateMany(context.Context, []model.LeadDemandEvidence) error
	FindDemandsByEvidence(context.Context, uint, []uint) ([]model.LeadDemandEvidence, error)
}

type leadDemandEvidenceRepo struct{ db *gorm.DB }

func NewLeadDemandEvidenceRepository() LeadDemandEvidenceRepository {
	return NewLeadDemandEvidenceRepositoryWithDB(_db.GetDB())
}

func NewLeadDemandEvidenceRepositoryWithDB(db *gorm.DB) LeadDemandEvidenceRepository {
	return &leadDemandEvidenceRepo{db: db}
}

func (r *leadDemandEvidenceRepo) CreateMany(ctx context.Context, rows []model.LeadDemandEvidence) error {
	tenantID := tenant.WriteTenantID(ctx)
	if r == nil || r.db == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return ErrLeadTenantRequired
	}
	for index := range rows {
		if rows[index].TenantID != tenantID || rows[index].DemandID == "" || rows[index].HubID == 0 || rows[index].SenderID == "" {
			return ErrLeadAnalysisIdentity
		}
	}
	if len(rows) == 0 {
		return nil
	}
	if !r.db.Migrator().HasTable(&model.LeadDemandEvidence{}) {
		return nil
	}
	return dbFromCtx(ctx).WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

func (r *leadDemandEvidenceRepo) FindDemandsByEvidence(ctx context.Context, tenantID uint, hubIDs []uint) ([]model.LeadDemandEvidence, error) {
	if r == nil || r.db == nil || tenantID == 0 || tenant.WriteTenantID(ctx) != tenantID || tenant.IsSystemScope(ctx) {
		return nil, ErrLeadTenantRequired
	}
	if len(hubIDs) == 0 {
		return nil, nil
	}
	if !r.db.Migrator().HasTable(&model.LeadDemandEvidence{}) {
		return nil, nil
	}
	var rows []model.LeadDemandEvidence
	err := dbFromCtx(ctx).WithContext(ctx).Where("tenant_id = ? AND hub_id IN ?", tenantID, hubIDs).Order("evidence_at ASC, hub_id ASC").Find(&rows).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return rows, err
}
