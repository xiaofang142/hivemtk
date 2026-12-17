package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
)

type RetentionFiveTablesIndexMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*RetentionFiveTablesIndexMigration)(nil)

func NewRetentionFiveTablesIndexMigration(db *gorm.DB) *RetentionFiveTablesIndexMigration {
	return &RetentionFiveTablesIndexMigration{db: db}
}

func (*RetentionFiveTablesIndexMigration) Version() string { return "v3.163.0" }

func (*RetentionFiveTablesIndexMigration) Name() string {
	return "retention_five_tables_tenant_time_index"
}

func (*RetentionFiveTablesIndexMigration) Description() string {
	return "为五张七天保留表增加 (tenant_id, 时间列) 复合索引，加速按租户保留窗口分批清理"
}

func (m *RetentionFiveTablesIndexMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("retention five tables index migration: db is nil")
	}
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_trace_events_tenant_timestamp ON trace_events (tenant_id, timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_geo_crawler_visits_tenant_created_at ON geo_crawler_visits (tenant_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_lead_analysis_cycles_tenant_created_at ON lead_analysis_cycles (tenant_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_mt_tenant_created ON message_trace (tenant_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_lmj_tenant_created ON lead_mining_judgements (tenant_id, created_at)`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("retention five tables index migration: %w", err)
		}
	}
	return nil
}

func (*RetentionFiveTablesIndexMigration) Down(context.Context) error { return nil }
