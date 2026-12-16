package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
)

type LLMRoutingLogBillingSourceMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LLMRoutingLogBillingSourceMigration)(nil)

func NewLLMRoutingLogBillingSourceMigration(db *gorm.DB) *LLMRoutingLogBillingSourceMigration {
	return &LLMRoutingLogBillingSourceMigration{db: db}
}

func (*LLMRoutingLogBillingSourceMigration) Version() string { return "v3.161.0" }

func (*LLMRoutingLogBillingSourceMigration) Name() string { return "llm_routing_log_billing_source" }

func (*LLMRoutingLogBillingSourceMigration) Description() string {
	return "路由日志增加计费来源字段并按模型供应商配置回填历史数据"
}

func (m *LLMRoutingLogBillingSourceMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("llm routing log billing source migration: db is nil")
	}
	statements := []string{
		`ALTER TABLE llm_routing_logs ADD COLUMN IF NOT EXISTS billing_source VARCHAR(16) NOT NULL DEFAULT ''`,
		`UPDATE llm_routing_logs l SET billing_source = COALESCE(
			(SELECT CASE WHEN p.source = 'platform' THEN 'platform' ELSE 'self' END
			 FROM llm_providers p WHERE p.name = l.provider AND p.tenant_id = l.tenant_id LIMIT 1),
			CASE WHEN l.source IN ('self', 'platform') THEN l.source WHEN l.provider LIKE 'platform-%' THEN 'platform' ELSE 'self' END
		) WHERE l.billing_source = ''`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("llm routing log billing source migration: %w", err)
		}
	}
	return nil
}

func (*LLMRoutingLogBillingSourceMigration) Down(context.Context) error { return nil }
