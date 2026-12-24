package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

type CustomerProfileAgentMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*CustomerProfileAgentMigration)(nil)

func NewCustomerProfileAgentMigration(db *gorm.DB) *CustomerProfileAgentMigration {
	return &CustomerProfileAgentMigration{db: db}
}

func (*CustomerProfileAgentMigration) Version() string { return "v3.138.0" }

func (*CustomerProfileAgentMigration) Name() string { return "customer_profile_agent" }

func (*CustomerProfileAgentMigration) Description() string {
	return "客户画像智能体：channel_accounts 增加绑定与 4 个触发策略列（群聊 500/单聊 50），新建 customer_profile_rules 与 customer_profile_runs"
}

func (m *CustomerProfileAgentMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}
	db := m.db.WithContext(ctx)
	if db.Migrator().HasTable("channel_accounts") {
		columnDDL := []struct {
			name string
			sql  string
		}{
			{"customer_profile_agent_id", "ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS customer_profile_agent_id BIGINT"},
			{"group_profile_enabled", "ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS group_profile_enabled BOOLEAN NOT NULL DEFAULT false"},
			{"group_profile_message_threshold", "ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS group_profile_message_threshold INTEGER NOT NULL DEFAULT 100"},
			{"private_profile_enabled", "ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS private_profile_enabled BOOLEAN NOT NULL DEFAULT false"},
			{"private_profile_message_threshold", "ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS private_profile_message_threshold INTEGER NOT NULL DEFAULT 1"},
		}
		for _, column := range columnDDL {
			if db.Migrator().HasColumn(channelAccountProfileColumnProbe{}, column.name) {
				continue
			}
			if err := db.Exec(column.sql).Error; err != nil {
				return fmt.Errorf("加 channel_accounts.%s 列失败: %w", column.name, err)
			}
		}
		if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_channel_accounts_customer_profile_agent ON channel_accounts(customer_profile_agent_id)`).Error; err != nil {
			return fmt.Errorf("建 channel_accounts.customer_profile_agent_id 索引失败: %w", err)
		}
	}

	if err := db.Exec(`CREATE TABLE IF NOT EXISTS customer_profile_rules (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 1,
		scope VARCHAR(16) NOT NULL DEFAULT 'global',
		scope_id BIGINT NOT NULL DEFAULT 0,
		tag_pool JSONB,
		keywords JSONB,
		semantic_keywords JSONB,
		system_description TEXT,
		enabled BOOLEAN NOT NULL DEFAULT true,
		created_at TIMESTAMPTZ,
		updated_at TIMESTAMPTZ
	)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_rules 表失败: %w", err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uni_customer_profile_rules_scope ON customer_profile_rules(tenant_id, scope, scope_id)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_rules 唯一索引失败: %w", err)
	}
	if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_customer_profile_rules_tenant ON customer_profile_rules(tenant_id)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_rules 租户索引失败: %w", err)
	}

	if err := db.Exec(`CREATE TABLE IF NOT EXISTS customer_profile_runs (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 1,
		channel_account_id BIGINT NOT NULL DEFAULT 0,
		conversation_id VARCHAR(100) NOT NULL DEFAULT '',
		group_code VARCHAR(64) NOT NULL DEFAULT '',
		is_group BOOLEAN NOT NULL DEFAULT false,
		customer_id VARCHAR(128) DEFAULT '',
		agent_id BIGINT NOT NULL DEFAULT 0,
		last_message_id BIGINT NOT NULL DEFAULT 0,
		message_count INTEGER NOT NULL DEFAULT 0,
		status VARCHAR(20) DEFAULT '',
		tags TEXT,
		summary TEXT,
		error TEXT,
		last_run_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ,
		updated_at TIMESTAMPTZ
	)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_runs 表失败: %w", err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uni_customer_profile_run_conversation ON customer_profile_runs(tenant_id, channel_account_id, conversation_id)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_runs 唯一索引失败: %w", err)
	}
	if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_customer_profile_runs_tenant ON customer_profile_runs(tenant_id)`).Error; err != nil {
		return fmt.Errorf("建 customer_profile_runs 租户索引失败: %w", err)
	}
	return nil
}

func (m *CustomerProfileAgentMigration) Down(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}
	declineColumnDrop(m.Version(),
		"channel_accounts.customer_profile_agent_id",
		"channel_accounts.group_profile_enabled",
		"channel_accounts.group_profile_message_threshold",
		"channel_accounts.private_profile_enabled",
		"channel_accounts.private_profile_message_threshold",
	)
	declineTableDrop(m.Version(), "customer_profile_rules", "customer_profile_runs")
	return nil
}

type channelAccountProfileColumnProbe struct{}

func (channelAccountProfileColumnProbe) TableName() string { return "channel_accounts" }
