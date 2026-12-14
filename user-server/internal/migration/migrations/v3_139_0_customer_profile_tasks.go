package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type CustomerProfileTasksMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*CustomerProfileTasksMigration)(nil)

func NewCustomerProfileTasksMigration(database *gorm.DB) *CustomerProfileTasksMigration {
	return &CustomerProfileTasksMigration{db: database}
}

func (*CustomerProfileTasksMigration) Version() string { return "v3.139.0" }

func (*CustomerProfileTasksMigration) Name() string { return "customer_profile_tasks" }

func (*CustomerProfileTasksMigration) Description() string {
	return "客户画像受理任务持久化、恢复和模型选择记录"
}

func (m *CustomerProfileTasksMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("customer profile tasks migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	var usesAgentEnum bool
	if err := database.Raw(`SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'ai_agents' AND column_name = 'agent_type'
		AND udt_schema = 'public' AND udt_name = 'agent_type_enum'
	)`).Scan(&usesAgentEnum).Error; err != nil {
		return fmt.Errorf("inspect ai_agents.agent_type: %w", err)
	}
	if usesAgentEnum {
		if err := database.Exec(`ALTER TYPE public.agent_type_enum ADD VALUE IF NOT EXISTS 'customer_profile'`).Error; err != nil {
			return fmt.Errorf("add customer_profile to agent_type_enum: %w", err)
		}
	}
	if err := database.AutoMigrate(&model.CustomerProfileTask{}); err != nil {
		return fmt.Errorf("migrate customer_profile_tasks: %w", err)
	}
	return nil
}

func (m *CustomerProfileTasksMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("customer profile tasks migration: db is nil")
	}
	declineTableDrop(m.Version(), "customer_profile_tasks")
	return nil
}
