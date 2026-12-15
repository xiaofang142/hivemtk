package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type AgentQualityPolicyMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*AgentQualityPolicyMigration)(nil)

func NewAgentQualityPolicyMigration(db *gorm.DB) *AgentQualityPolicyMigration {
	return &AgentQualityPolicyMigration{db: db}
}

func (*AgentQualityPolicyMigration) Version() string { return "v3.140.0" }

func (*AgentQualityPolicyMigration) Name() string { return "agent_quality_policy" }

func (*AgentQualityPolicyMigration) Description() string {
	return "智能体账号策略版本与入站资格收据"
}

func (m *AgentQualityPolicyMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("agent quality migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.AgentQualityPolicy{}, &model.AgentQualityReceipt{})
}

func (m *AgentQualityPolicyMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("agent quality migration: db is nil")
	}
	declineTableDrop(m.Version(), "agent_quality_policies")
	declineTableDrop(m.Version(), "agent_quality_receipts")
	return nil
}
