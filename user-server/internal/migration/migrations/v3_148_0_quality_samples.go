package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type QualitySamplesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*QualitySamplesMigration)(nil)

func NewQualitySamplesMigration(db *gorm.DB) *QualitySamplesMigration {
	return &QualitySamplesMigration{db: db}
}

func (*QualitySamplesMigration) Version() string { return "v3.148.0" }

func (*QualitySamplesMigration) Name() string { return "quality_samples" }

func (*QualitySamplesMigration) Description() string {
	return "质量抽检总体、样本与人工复核结论"
}

func (m *QualitySamplesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("quality samples migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.AgentQualitySample{}, &model.AgentReviewVerdict{})
}

func (m *QualitySamplesMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("quality samples migration: db is nil")
	}
	declineTableDrop(m.Version(), "agent_quality_samples", "agent_review_verdicts")
	return nil
}
