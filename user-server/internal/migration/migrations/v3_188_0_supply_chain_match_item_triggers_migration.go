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

type SupplyChainMatchItemTriggersMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainMatchItemTriggersMigration)(nil)

func NewSupplyChainMatchItemTriggersMigration(database *gorm.DB) *SupplyChainMatchItemTriggersMigration {
	return &SupplyChainMatchItemTriggersMigration{db: database}
}

func (*SupplyChainMatchItemTriggersMigration) Version() string { return "v3.188.0" }

func (*SupplyChainMatchItemTriggersMigration) Name() string {
	return "供应链手工条目撮合触发队列"
}

func (*SupplyChainMatchItemTriggersMigration) Description() string {
	return "创建手工供应链条目撮合触发队列表、唯一约束、到期索引与状态约束"
}

func (migration *SupplyChainMatchItemTriggersMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("supply-chain match item triggers migration unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.AutoMigrate(&model.SupplyChainMatchItemTrigger{}); err != nil {
			return fmt.Errorf("migrate supply-chain match item triggers: %w", err)
		}
		for _, statement := range []string{
			`DROP INDEX IF EXISTS uq_supply_chain_match_item_trigger`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_match_item_trigger ON supply_chain_match_item_triggers (tenant_id, item_id)`,
			`DROP INDEX IF EXISTS idx_supply_chain_match_item_trigger_due`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_match_item_trigger_due ON supply_chain_match_item_triggers (tenant_id, status, next_retry_at, id)`,
			`ALTER TABLE supply_chain_match_item_triggers DROP CONSTRAINT IF EXISTS ck_supply_chain_match_item_trigger_status`,
			`ALTER TABLE supply_chain_match_item_triggers ADD CONSTRAINT ck_supply_chain_match_item_trigger_status CHECK (status IN ('pending', 'retryable', 'completed', 'exhausted'))`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("apply supply-chain match item trigger statement: %w", err)
			}
		}
		return nil
	})
}

func (*SupplyChainMatchItemTriggersMigration) Down(context.Context) error {
	return nil
}
