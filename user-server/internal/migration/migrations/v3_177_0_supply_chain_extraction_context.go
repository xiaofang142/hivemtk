package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainExtractionContextMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainExtractionContextMigration)(nil)

func NewSupplyChainExtractionContextMigration(database *gorm.DB) *SupplyChainExtractionContextMigration {
	return &SupplyChainExtractionContextMigration{db: database}
}

func (*SupplyChainExtractionContextMigration) Version() string { return "v3.177.0" }

func (*SupplyChainExtractionContextMigration) Name() string { return "供应链提取上下文快照" }

func (*SupplyChainExtractionContextMigration) Description() string {
	return "为供应链提取任务保存不可变消息上下文快照及覆盖范围"
}

func (migration *SupplyChainExtractionContextMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain extraction context migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	for _, statement := range []string{
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_snapshot_json jsonb NOT NULL DEFAULT '{}'::jsonb`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_snapshot_hash character(64) NOT NULL DEFAULT ''`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_message_count bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_coverage character varying(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_truncated boolean NOT NULL DEFAULT false`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_unprocessed text NOT NULL DEFAULT ''`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_start_at timestamp with time zone`,
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_end_at timestamp with time zone`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain extraction context statement: %w", err)
		}
	}
	return nil
}

func (*SupplyChainExtractionContextMigration) Down(context.Context) error {
	return nil
}
