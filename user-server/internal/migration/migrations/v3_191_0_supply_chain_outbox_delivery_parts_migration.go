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

type SupplyChainOutboxDeliveryPartsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainOutboxDeliveryPartsMigration)(nil)

func NewSupplyChainOutboxDeliveryPartsMigration(database *gorm.DB) *SupplyChainOutboxDeliveryPartsMigration {
	return &SupplyChainOutboxDeliveryPartsMigration{db: database}
}

func (*SupplyChainOutboxDeliveryPartsMigration) Version() string { return "v3.191.0" }

func (*SupplyChainOutboxDeliveryPartsMigration) Name() string {
	return "供应链通知完整内容分条投递"
}

func (*SupplyChainOutboxDeliveryPartsMigration) Description() string {
	return "为通知模板增加渲染模式，为投递历史增加分条序号，并创建长内容分条投递元数据表"
}

func (migration *SupplyChainOutboxDeliveryPartsMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("supply-chain outbox delivery parts migration unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.AutoMigrate(&model.SupplyChainOutboxDeliveryPart{}); err != nil {
			return fmt.Errorf("create supply-chain outbox delivery parts table: %w", err)
		}
		for _, statement := range []string{
			`ALTER TABLE supply_chain_notification_template_revisions ADD COLUMN IF NOT EXISTS render_mode varchar(16) NOT NULL DEFAULT 'single'`,
			`ALTER TABLE supply_chain_notification_template_revisions DROP CONSTRAINT IF EXISTS ck_supply_chain_template_render_mode`,
			`ALTER TABLE supply_chain_notification_template_revisions ADD CONSTRAINT ck_supply_chain_template_render_mode CHECK (render_mode IN ('single', 'multipart'))`,
			`ALTER TABLE supply_chain_outbox_delivery_history ADD COLUMN IF NOT EXISTS part_index integer NOT NULL DEFAULT 0`,
			`ALTER TABLE supply_chain_outbox_delivery_history DROP CONSTRAINT IF EXISTS ck_supply_chain_delivery_history_part_index`,
			`ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT ck_supply_chain_delivery_history_part_index CHECK (part_index >= 0)`,
			`ALTER TABLE supply_chain_outbox_delivery_history DROP CONSTRAINT IF EXISTS ck_supply_chain_delivery_history_outcome`,
			`ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT ck_supply_chain_delivery_history_outcome CHECK (outcome IN ('accepted', 'confirmed', 'sent', 'delivered', 'failed-retryable', 'permanent', 'unknown', 'timeout', 'manual-delivered', 'manual-failed'))`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_outbox_part ON supply_chain_outbox_delivery_parts (tenant_id, delivery_id, part_index)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_outbox_part_idempotency ON supply_chain_outbox_delivery_parts (tenant_id, idempotency_key)`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_outbox_part_due ON supply_chain_outbox_delivery_parts (tenant_id, delivery_id, part_index, status)`,
			`ALTER TABLE supply_chain_outbox_delivery_parts DROP CONSTRAINT IF EXISTS ck_supply_chain_outbox_part_index`,
			`ALTER TABLE supply_chain_outbox_delivery_parts ADD CONSTRAINT ck_supply_chain_outbox_part_index CHECK (part_index > 0 AND part_count >= part_index)`,
			`ALTER TABLE supply_chain_outbox_delivery_parts DROP CONSTRAINT IF EXISTS ck_supply_chain_outbox_part_status`,
			`ALTER TABLE supply_chain_outbox_delivery_parts ADD CONSTRAINT ck_supply_chain_outbox_part_status CHECK (status IN ('pending', 'sent', 'delivered', 'failed', 'unknown'))`,
			`ALTER TABLE supply_chain_outbox_delivery_parts DROP CONSTRAINT IF EXISTS ck_supply_chain_outbox_part_lengths`,
			`ALTER TABLE supply_chain_outbox_delivery_parts ADD CONSTRAINT ck_supply_chain_outbox_part_lengths CHECK (content_rune_length >= 0 AND content_byte_length >= 0 AND attempt_count >= 0)`,
			`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_outbox_part_delivery_tenant') THEN ALTER TABLE supply_chain_outbox_delivery_parts ADD CONSTRAINT fk_supply_chain_outbox_part_delivery_tenant FOREIGN KEY (tenant_id, delivery_id) REFERENCES supply_chain_outbox_deliveries (tenant_id, id); END IF; END $$`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("apply supply-chain outbox delivery parts migration: %w", err)
			}
		}
		return nil
	})
}

func (*SupplyChainOutboxDeliveryPartsMigration) Down(context.Context) error {
	return nil
}
