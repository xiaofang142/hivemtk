package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type BusinessGroupCodeMigration struct {
	db *gorm.DB
}

func NewBusinessGroupCodeMigration(db *gorm.DB) *BusinessGroupCodeMigration {
	return &BusinessGroupCodeMigration{db: db}
}

var _ migration.Migration = (*BusinessGroupCodeMigration)(nil)

func (*BusinessGroupCodeMigration) Version() string { return "v3.200.0" }

func (*BusinessGroupCodeMigration) Name() string {
	return "业务表分组编码列"
}

func (*BusinessGroupCodeMigration) Description() string {
	return "为授权、客户渠道、通知、集成、触达、会话、平台账号、售后、同意、黑名单与供应链通知表增加 group_code 并按旧渠道列回填"
}

type businessGroupCodeTarget struct {
	table        string
	legacyColumn string
}

var businessGroupCodeTargets = []businessGroupCodeTarget{
	{"reply_group_grants", "platform"},
	{"customer_channels", "channel"},
	{"lead_notice_events", "channel"},
	{"lead_notify_outbox", "channel"},
	{"lead_notify_deliveries", "channel"},
	{"integration_templates", "platform"},
	{"reach_pipelines", "channel"},
	{"reach_jobs", "channel"},
	{"llm_session_states", "platform"},
	{"llm_usage_daily", "channel"},
	{"platform_accounts", "platform"},
	{"after_sales", "platform"},
	{"channel_route_rules", "channel"},
	{"contact_consent_events", "channel_scope"},
	{"contact_preferences", "channel"},
	{"customer_do_not_contact", "channel"},
	{"customer_profile_tasks", "platform"},
	{"user_blacklist", "platform"},
	{"bridge_selector_health", "channel"},
	{"supply_chain_notification_events", "channel"},
	{"business_account_authorizations", "channel"},
}

func (m *BusinessGroupCodeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("business group code migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, target := range businessGroupCodeTargets {
			if !tx.Migrator().HasTable(target.table) {
				continue
			}
			if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''", target.table)).Error; err != nil {
				return fmt.Errorf("add group_code to %s: %w", target.table, err)
			}
			if err := tx.Exec(fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_group_code ON %s (group_code)", target.table, target.table)).Error; err != nil {
				return fmt.Errorf("index group_code on %s: %w", target.table, err)
			}
			if !tx.Migrator().HasColumn(target.table, target.legacyColumn) {
				continue
			}
			var legacyCodes []string
			if err := tx.Table(target.table).
				Where("group_code = '' AND "+target.legacyColumn+" IS NOT NULL AND "+target.legacyColumn+" <> ''").
				Distinct().Pluck(target.legacyColumn, &legacyCodes).Error; err != nil {
				return fmt.Errorf("list legacy codes on %s: %w", target.table, err)
			}
			for _, legacyCode := range legacyCodes {
				groupCode := channelgroup.LegacyChannelGroupCode(legacyCode)
				if err := tx.Table(target.table).
					Where("group_code = '' AND "+target.legacyColumn+" = ?", legacyCode).
					Update("group_code", groupCode).Error; err != nil {
					return fmt.Errorf("backfill group_code on %s for %s: %w", target.table, legacyCode, err)
				}
			}
		}
		return nil
	})
}

func (*BusinessGroupCodeMigration) Down(context.Context) error { return nil }
