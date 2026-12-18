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

type SupplyChainExtractionResultsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainExtractionResultsMigration)(nil)

func NewSupplyChainExtractionResultsMigration(database *gorm.DB) *SupplyChainExtractionResultsMigration {
	return &SupplyChainExtractionResultsMigration{db: database}
}

func (*SupplyChainExtractionResultsMigration) Version() string { return "v3.168.0" }

func (*SupplyChainExtractionResultsMigration) Name() string { return "供应链提取结果快照" }

func (*SupplyChainExtractionResultsMigration) Description() string {
	return "供应链提取任务冻结结果与租户引用约束"
}

func (migration *SupplyChainExtractionResultsMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain extraction results migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(&model.SupplyChainExtractionResult{}); err != nil {
		return fmt.Errorf("migrate supply-chain extraction results: %w", err)
	}
	for _, statement := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_extraction_result_task ON supply_chain_extraction_results (tenant_id, task_id)`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_extraction_result_task_tenant') THEN ALTER TABLE supply_chain_extraction_results ADD CONSTRAINT fk_supply_chain_extraction_result_task_tenant FOREIGN KEY (tenant_id, task_id) REFERENCES supply_chain_tasks (tenant_id, id); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_extraction_result_model_version') THEN ALTER TABLE supply_chain_extraction_results ADD CONSTRAINT ck_supply_chain_extraction_result_model_version CHECK (length(btrim(model_version)) > 0); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_extraction_result_payload') THEN ALTER TABLE supply_chain_extraction_results ADD CONSTRAINT ck_supply_chain_extraction_result_payload CHECK (jsonb_typeof(result_json) = 'object'); END IF; END $$`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain extraction-result constraint: %w", err)
		}
	}
	return nil
}

func (*SupplyChainExtractionResultsMigration) Down(context.Context) error {
	return nil
}
