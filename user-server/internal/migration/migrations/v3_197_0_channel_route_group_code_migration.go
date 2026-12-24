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

type ChannelRouteGroupCodeMigration struct {
	db *gorm.DB
}

func NewChannelRouteGroupCodeMigration(db *gorm.DB) *ChannelRouteGroupCodeMigration {
	return &ChannelRouteGroupCodeMigration{db: db}
}

func (*ChannelRouteGroupCodeMigration) Version() string { return "v3.197.0" }

func (*ChannelRouteGroupCodeMigration) Name() string { return "渠道路由分组列" }

func (*ChannelRouteGroupCodeMigration) Description() string {
	return "为核心消息、会话、事件、绑定与队列表增加 group_code 列并回填旧渠道归属"
}

type channelRouteGroupTarget struct {
	table        string
	legacyColumn string
}

var channelRouteGroupTargets = []channelRouteGroupTarget{
	{table: "message_hub", legacyColumn: "platform"},
	{table: "inbox_conversations", legacyColumn: "platform"},
	{table: "webhook_events", legacyColumn: "platform"},
	{table: "channel_agent_bindings", legacyColumn: "channel_type"},
	{table: "bridge_accounts", legacyColumn: "channel"},
	{table: "platform_channel_accounts", legacyColumn: "platform"},
	{table: "reach_delayed_outbound", legacyColumn: "platform"},
}

func (m *ChannelRouteGroupCodeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel route group code migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, target := range channelRouteGroupTargets {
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
			legacyColumnSQL := fmt.Sprintf("CAST(%s AS text)", quoteIdent(target.legacyColumn))
			distinctSQL := fmt.Sprintf("SELECT DISTINCT %s FROM %s WHERE group_code = '' AND %s IS NOT NULL AND %s <> ''",
				legacyColumnSQL, quoteIdent(target.table), legacyColumnSQL, legacyColumnSQL)
			if err := tx.Raw(distinctSQL).Scan(&legacyCodes).Error; err != nil {
				return fmt.Errorf("list legacy values for %s: %w", target.table, err)
			}
			for _, legacyCode := range legacyCodes {
				groupCode := channelgroup.LegacyChannelGroupCode(legacyCode)
				if err := tx.Table(target.table).
					Where("group_code = '' AND "+legacyColumnSQL+" = ?", legacyCode).
					Update("group_code", groupCode).Error; err != nil {
					return fmt.Errorf("backfill group_code on %s for %s: %w", target.table, legacyCode, err)
				}
			}
		}
		return nil
	})
}

func (*ChannelRouteGroupCodeMigration) Down(context.Context) error { return nil }

var _ migration.Migration = (*ChannelRouteGroupCodeMigration)(nil)
