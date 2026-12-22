package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainAgentMatchingPromptMigration struct {
	db *gorm.DB
}

func NewSupplyChainAgentMatchingPromptMigration(db *gorm.DB) *SupplyChainAgentMatchingPromptMigration {
	return &SupplyChainAgentMatchingPromptMigration{db: db}
}

var _ migration.Migration = (*SupplyChainAgentMatchingPromptMigration)(nil)

func (*SupplyChainAgentMatchingPromptMigration) Version() string { return "v3.192.0" }

func (*SupplyChainAgentMatchingPromptMigration) Name() string {
	return "供应链智能体匹配提示词"
}

func (*SupplyChainAgentMatchingPromptMigration) Description() string {
	return "为供应链智能体及修订记录增加管理员配置的匹配提示词字段"
}

func (migration *SupplyChainAgentMatchingPromptMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply chain agent matching prompt migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		for _, table := range []string{"supply_chain_agents", "supply_chain_agent_revisions"} {
			statement := fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS matching_prompt text NOT NULL DEFAULT ''", table)
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("add matching_prompt to %s: %w", table, err)
			}
		}
		return nil
	})
}

func (*SupplyChainAgentMatchingPromptMigration) Down(context.Context) error {
	return nil
}
