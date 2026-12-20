package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainMatchTaskStatesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainMatchTaskStatesMigration)(nil)

func NewSupplyChainMatchTaskStatesMigration(database *gorm.DB) *SupplyChainMatchTaskStatesMigration {
	return &SupplyChainMatchTaskStatesMigration{db: database}
}

func (*SupplyChainMatchTaskStatesMigration) Version() string { return "v3.173.0" }

func (*SupplyChainMatchTaskStatesMigration) Name() string { return "供应链撮合任务持久状态" }

func (*SupplyChainMatchTaskStatesMigration) Description() string {
	return "持久记录已完成提取任务的撮合处理状态与重试原因，避免内存态重复匹配和遗漏"
}

func (migration *SupplyChainMatchTaskStatesMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain match task states migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(&model.SupplyChainMatchTaskState{}); err != nil {
		return fmt.Errorf("migrate supply-chain match task states: %w", err)
	}
	for _, statement := range []string{
		`DROP INDEX IF EXISTS uq_supply_chain_match_task_state_tenant_id`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_match_task_state ON supply_chain_match_task_states (tenant_id, task_id)`,
		`DROP INDEX IF EXISTS idx_supply_chain_match_task_state_due`,
		`CREATE INDEX IF NOT EXISTS idx_supply_chain_match_task_state_due ON supply_chain_match_task_states (tenant_id, status, next_retry_at)`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_match_task_state_task_tenant') THEN ALTER TABLE supply_chain_match_task_states ADD CONSTRAINT fk_supply_chain_match_task_state_task_tenant FOREIGN KEY (tenant_id, task_id) REFERENCES supply_chain_tasks (tenant_id, id); END IF; END $$`,
		`ALTER TABLE supply_chain_match_task_states DROP CONSTRAINT IF EXISTS ck_supply_chain_match_task_state_status`,
		`ALTER TABLE supply_chain_match_task_states ADD CONSTRAINT ck_supply_chain_match_task_state_status CHECK (status IN ('completed', 'retryable', 'exhausted'))`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain match task state statement: %w", err)
		}
	}
	return nil
}

func (*SupplyChainMatchTaskStatesMigration) Down(context.Context) error {
	return nil
}
