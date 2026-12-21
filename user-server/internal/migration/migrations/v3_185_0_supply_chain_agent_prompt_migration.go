package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainAgentSystemPromptMigration struct {
	db *gorm.DB
}

func NewSupplyChainAgentSystemPromptMigration(db *gorm.DB) *SupplyChainAgentSystemPromptMigration {
	return &SupplyChainAgentSystemPromptMigration{db: db}
}

var _ migration.Migration = (*SupplyChainAgentSystemPromptMigration)(nil)

func (migration *SupplyChainAgentSystemPromptMigration) Version() string { return "v3.185.0" }

func (migration *SupplyChainAgentSystemPromptMigration) Name() string {
	return "供应链智能体用户提示词"
}

func (migration *SupplyChainAgentSystemPromptMigration) Description() string {
	return "为供应链智能体增加管理员配置的用户提示词字段"
}

func (migration *SupplyChainAgentSystemPromptMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply chain agent prompt migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		return transaction.Exec("ALTER TABLE supply_chain_agents ADD COLUMN IF NOT EXISTS system_prompt text NOT NULL DEFAULT ''").Error
	})
}

func (migration *SupplyChainAgentSystemPromptMigration) Down(context.Context) error {
	return nil
}
