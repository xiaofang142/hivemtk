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

type ChannelExtendedGroupCodeMigration struct {
	db *gorm.DB
}

func NewChannelExtendedGroupCodeMigration(db *gorm.DB) *ChannelExtendedGroupCodeMigration {
	return &ChannelExtendedGroupCodeMigration{db: db}
}

var _ migration.Migration = (*ChannelExtendedGroupCodeMigration)(nil)

func (*ChannelExtendedGroupCodeMigration) Version() string { return "v3.199.0" }

func (*ChannelExtendedGroupCodeMigration) Name() string {
	return "扩展业务表分组列"
}

func (*ChannelExtendedGroupCodeMigration) Description() string {
	return "为画像、集成、会话、通知与线索表增加 group_code 并按旧渠道列回填"
}

type channelExtendedGroupCodeTarget struct {
	table        string
	legacyColumn string
}

var channelExtendedGroupCodeTargets = []channelExtendedGroupCodeTarget{
	{"profile_batches", "platform"},
	{"channel_interactions", "channel"},
	{"integration_accounts", "platform"},
	{"sync_logs", "platform"},
	{"external_customers", "platform"},
	{"external_orders", "platform"},
	{"external_products", "platform"},
	{"reach_deferred_outbound", "channel"},
	{"tenant_notify_senders", "channel"},
	{"customer_sessions", "platform"},
	{"lead_mining_judgements", "platform"},
	{"lead_mining_notify_routes", "channel"},
	{"agent_quality_policies", "platform"},
	{"agent_quality_receipts", "platform"},
	{"profile_tag_evidence", "platform"},
	{"profile_tag_suggestions", "platform"},
	{"profile_tag_vocabulary", "platform"},
}

func (migration *ChannelExtendedGroupCodeMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("channel extended group code migration unavailable")
	}
	db := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, target := range channelExtendedGroupCodeTargets {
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

func (*ChannelExtendedGroupCodeMigration) Down(context.Context) error { return nil }
