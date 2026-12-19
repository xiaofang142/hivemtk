package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainManualDeliveryReconciliationMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainManualDeliveryReconciliationMigration)(nil)

func NewSupplyChainManualDeliveryReconciliationMigration(database *gorm.DB) *SupplyChainManualDeliveryReconciliationMigration {
	return &SupplyChainManualDeliveryReconciliationMigration{db: database}
}

func (*SupplyChainManualDeliveryReconciliationMigration) Version() string { return "v3.180.0" }

func (*SupplyChainManualDeliveryReconciliationMigration) Name() string {
	return "供应链未知投递人工核验"
}

func (*SupplyChainManualDeliveryReconciliationMigration) Description() string {
	return "记录供应链未知投递的人工核验凭据并允许原子终态处置"
}

func (migration *SupplyChainManualDeliveryReconciliationMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain manual delivery reconciliation migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	for _, statement := range []string{
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'supply_chain_outbox_delivery_history' AND column_name = 'verification_reference') THEN ALTER TABLE supply_chain_outbox_delivery_history ADD COLUMN verification_reference varchar(512) NOT NULL DEFAULT ''; END IF; END $$`,
		`ALTER TABLE supply_chain_outbox_delivery_history DROP CONSTRAINT IF EXISTS ck_supply_chain_delivery_history_outcome`,
		`ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT ck_supply_chain_delivery_history_outcome CHECK (outcome IN ('accepted', 'confirmed', 'sent', 'delivered', 'failed-retryable', 'permanent', 'unknown', 'timeout', 'manual-delivered', 'manual-failed'))`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain manual delivery reconciliation statement: %w", err)
		}
	}
	return nil
}

func (*SupplyChainManualDeliveryReconciliationMigration) Down(context.Context) error {
	return nil
}
