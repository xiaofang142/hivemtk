package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainExtractionModelTraceMigration struct {
	db *gorm.DB
}

func NewSupplyChainExtractionModelTraceMigration(db *gorm.DB) *SupplyChainExtractionModelTraceMigration {
	return &SupplyChainExtractionModelTraceMigration{db: db}
}

var _ migration.Migration = (*SupplyChainExtractionModelTraceMigration)(nil)

func (*SupplyChainExtractionModelTraceMigration) Version() string { return "v3.193.0" }

func (*SupplyChainExtractionModelTraceMigration) Name() string {
	return "供应链抽取模型执行追踪字段"
}

func (*SupplyChainExtractionModelTraceMigration) Description() string {
	return "为供应链抽取结果增加实际 provider、模型、请求模型与模型回退原因字段"
}

func (migration *SupplyChainExtractionModelTraceMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply chain extraction model trace migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		columns := []struct {
			name       string
			definition string
		}{
			{"provider", "varchar(128) NOT NULL DEFAULT ''"},
			{"model", "varchar(128) NOT NULL DEFAULT ''"},
			{"requested_model", "varchar(128) NOT NULL DEFAULT ''"},
			{"model_fallback_reason", "varchar(64) NOT NULL DEFAULT ''"},
		}
		for _, column := range columns {
			statement := fmt.Sprintf("ALTER TABLE supply_chain_extraction_results ADD COLUMN IF NOT EXISTS %s %s", column.name, strings.TrimSpace(column.definition))
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("add %s to supply_chain_extraction_results: %w", column.name, err)
			}
		}
		return nil
	})
}

func (*SupplyChainExtractionModelTraceMigration) Down(context.Context) error {
	return nil
}
