package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadTwoLayerRubricMigration struct{ db *gorm.DB }

func NewLeadTwoLayerRubricMigration(database *gorm.DB) *LeadTwoLayerRubricMigration {
	return &LeadTwoLayerRubricMigration{db: database}
}
func (*LeadTwoLayerRubricMigration) Version() string { return "v3.137.0" }
func (*LeadTwoLayerRubricMigration) Name() string    { return "线索两层管线 rubric 版本字段" }
func (*LeadTwoLayerRubricMigration) Description() string {
	return "lead_mining_judgements 增加 score_rubric_version，区分历史自由分与新 rubric 分"
}
func (m *LeadTwoLayerRubricMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead two-layer rubric migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.LeadMiningJudgement{})
}
func (*LeadTwoLayerRubricMigration) Down(context.Context) error { return nil }
