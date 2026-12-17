package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ModelDispatchEvidenceMigration struct{ db *gorm.DB }

var _ migration.Migration = (*ModelDispatchEvidenceMigration)(nil)

func NewModelDispatchEvidenceMigration(db *gorm.DB) *ModelDispatchEvidenceMigration {
	return &ModelDispatchEvidenceMigration{db: db}
}

func (*ModelDispatchEvidenceMigration) Version() string { return "v3.164.0" }
func (*ModelDispatchEvidenceMigration) Name() string    { return "model_dispatch_evidence" }
func (*ModelDispatchEvidenceMigration) Description() string {
	return "模型选择时路由授权与失败分类证据"
}

func (migration *ModelDispatchEvidenceMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("model dispatch evidence migration: db is nil")
	}
	schema := migration.db.WithContext(tenant.WithSystemScope(ctx)).Migrator()
	if schema.HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON") {
		return nil
	}
	return schema.AddColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON")
}

func (*ModelDispatchEvidenceMigration) Down(context.Context) error { return nil }
