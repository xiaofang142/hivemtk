package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

type RetentionReceiptsIndexesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*RetentionReceiptsIndexesMigration)(nil)

func NewRetentionReceiptsIndexesMigration(db *gorm.DB) *RetentionReceiptsIndexesMigration {
	return &RetentionReceiptsIndexesMigration{db: db}
}

func (*RetentionReceiptsIndexesMigration) Version() string { return "v3.227.0" }

func (*RetentionReceiptsIndexesMigration) Name() string {
	return "retention_receipts_tenant_time_index"
}

func (*RetentionReceiptsIndexesMigration) Description() string {
	return "为资格收据与线索分析收据增加 (tenant_id, created_at) 复合索引，并清理 message_trace 遗留重复索引"
}

func (m *RetentionReceiptsIndexesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("retention receipts indexes migration: db is nil")
	}
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_agent_quality_receipts_tenant_created_at ON agent_quality_receipts (tenant_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_lead_analysis_receipts_tenant_created_at ON lead_analysis_receipts (tenant_id, created_at)`,
		`DROP INDEX IF EXISTS idx_mt_channel`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("retention receipts indexes migration: %w", err)
		}
	}
	return nil
}

func (m *RetentionReceiptsIndexesMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("retention receipts indexes migration: db is nil")
	}
	statements := []string{
		`DROP INDEX IF EXISTS idx_agent_quality_receipts_tenant_created_at`,
		`DROP INDEX IF EXISTS idx_lead_analysis_receipts_tenant_created_at`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("retention receipts indexes migration: %w", err)
		}
	}
	return nil
}
