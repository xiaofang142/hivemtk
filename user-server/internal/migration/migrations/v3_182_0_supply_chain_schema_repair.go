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

type SupplyChainSchemaRepairMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainSchemaRepairMigration)(nil)

func NewSupplyChainSchemaRepairMigration(database *gorm.DB) *SupplyChainSchemaRepairMigration {
	return &SupplyChainSchemaRepairMigration{db: database}
}

func (*SupplyChainSchemaRepairMigration) Version() string { return "v3.182.0" }

func (*SupplyChainSchemaRepairMigration) Name() string { return "供应链结构补齐" }

func (*SupplyChainSchemaRepairMigration) Description() string {
	return "补齐已执行迁移文件中后续新增的供应链投影表、任务上下文列、通知渠道列及约束索引"
}

func (migration *SupplyChainSchemaRepairMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain schema repair migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.AutoMigrate(&model.SupplyChainItemProjection{}, &model.SupplyChainCustomerProfileProjection{}); err != nil {
			return fmt.Errorf("migrate supply-chain projection tables: %w", err)
		}
		for _, statement := range []string{
			`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_item_projection_item_tenant') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT fk_supply_chain_item_projection_item_tenant FOREIGN KEY (tenant_id, item_id) REFERENCES supply_chain_items (tenant_id, id); END IF; END $$`,
			`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_item_projection_revision_tenant') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT fk_supply_chain_item_projection_revision_tenant FOREIGN KEY (tenant_id, item_id, revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
			`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_item_projection_evidence_count') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT ck_supply_chain_item_projection_evidence_count CHECK (evidence_count >= 0); END IF; END $$`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_snapshot_json jsonb NOT NULL DEFAULT '{}'::jsonb`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_snapshot_hash character(64) NOT NULL DEFAULT ''`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_message_count bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_coverage character varying(16) NOT NULL DEFAULT ''`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_truncated boolean NOT NULL DEFAULT false`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_unprocessed text NOT NULL DEFAULT ''`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_start_at timestamp with time zone`,
			`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS context_end_at timestamp with time zone`,
			`ALTER TABLE supply_chain_notification_events ADD COLUMN IF NOT EXISTS channel character varying(16) NOT NULL DEFAULT ''`,
			`DROP INDEX IF EXISTS uq_supply_chain_notification_event`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_notification_event ON supply_chain_notification_events (tenant_id, pair_id, channel_account_id, group_code)`,
			`ALTER TABLE supply_chain_match_task_states ADD COLUMN IF NOT EXISTS next_retry_at timestamp with time zone`,
			`ALTER TABLE supply_chain_match_task_states DROP CONSTRAINT IF EXISTS ck_supply_chain_match_task_state_status`,
			`ALTER TABLE supply_chain_match_task_states ADD CONSTRAINT ck_supply_chain_match_task_state_status CHECK (status IN ('completed', 'retryable', 'exhausted'))`,
			`DROP INDEX IF EXISTS idx_supply_chain_match_task_state_due`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_match_task_state_due ON supply_chain_match_task_states (tenant_id, status, next_retry_at)`,
			`ALTER TABLE supply_chain_projection_events DROP CONSTRAINT IF EXISTS ck_supply_chain_projection_event_status`,
			`ALTER TABLE supply_chain_projection_events ADD CONSTRAINT ck_supply_chain_projection_event_status CHECK (status IN ('pending', 'running', 'succeeded', 'retryable_failed', 'failed', 'cancelled', 'processed'))`,
			`DROP INDEX IF EXISTS idx_supply_chain_group_snapshot_current`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_group_snapshot_current ON supply_chain_account_group_snapshots (tenant_id, channel_account_id, group_version, identity_source)`,
			`DROP INDEX IF EXISTS uq_supply_chain_task_item_identity`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_task_item_item ON supply_chain_task_items (tenant_id, item_id)`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("repair supply-chain schema statement: %w", err)
			}
		}
		return nil
	})
}

func (*SupplyChainSchemaRepairMigration) Down(context.Context) error {
	return nil
}
