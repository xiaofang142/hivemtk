package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ModelDispatchOutcomesMigration struct{ db *gorm.DB }

var _ migration.Migration = (*ModelDispatchOutcomesMigration)(nil)

func NewModelDispatchOutcomesMigration(db *gorm.DB) *ModelDispatchOutcomesMigration {
	return &ModelDispatchOutcomesMigration{db: db}
}

func (*ModelDispatchOutcomesMigration) Version() string { return "v3.145.0" }
func (*ModelDispatchOutcomesMigration) Name() string    { return "model_dispatch_outcomes" }
func (*ModelDispatchOutcomesMigration) Description() string {
	return "模型逻辑请求、选择结果和提供者尝试"
}

func (m *ModelDispatchOutcomesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("model dispatch migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
}

func (m *ModelDispatchOutcomesMigration) Down(context.Context) error {
	declineTableDrop(m.Version(), "model_dispatch_outcomes", "model_dispatch_attempts")
	return nil
}
