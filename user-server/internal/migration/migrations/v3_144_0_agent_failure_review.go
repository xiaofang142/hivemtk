package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type AgentFailureReviewMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*AgentFailureReviewMigration)(nil)

func NewAgentFailureReviewMigration(db *gorm.DB) *AgentFailureReviewMigration {
	return &AgentFailureReviewMigration{db: db}
}

func (*AgentFailureReviewMigration) Version() string { return "v3.144.0" }

func (*AgentFailureReviewMigration) Name() string { return "agent_failure_review" }

func (*AgentFailureReviewMigration) Description() string {
	return "智能体工作失败隔离记录与质量复核"
}

func (m *AgentFailureReviewMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("agent failure review migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, field := range []string{"Generation", "FirstFailureAt", "BlockDeadline", "FailureReason", "IsolatedAt"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisCycle{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadAnalysisCycle{}, field); err != nil {
				return fmt.Errorf("add lead analysis cycle %s: %w", field, err)
			}
		}
		if !database.Migrator().HasColumn(&model.CustomerProfileTask{}, field) {
			if err := database.Migrator().AddColumn(&model.CustomerProfileTask{}, field); err != nil {
				return fmt.Errorf("add customer profile task %s: %w", field, err)
			}
		}
	}
	if err := database.AutoMigrate(&model.AgentWorkFailure{}, &model.AgentQualityReview{}); err != nil {
		return fmt.Errorf("migrate agent work failures and reviews: %w", err)
	}
	return nil
}

func (m *AgentFailureReviewMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("agent failure review migration: db is nil")
	}
	declineTableDrop(m.Version(), "agent_work_failures", "agent_quality_reviews")
	return nil
}
