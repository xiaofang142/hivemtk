package migrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const channelGroupLegacyCleanupVersion = "v3.221.0"

type ChannelGroupLegacyCleanupMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelGroupLegacyCleanupMigration)(nil)

func NewChannelGroupLegacyCleanupMigration(db *gorm.DB) *ChannelGroupLegacyCleanupMigration {
	return &ChannelGroupLegacyCleanupMigration{db: db}
}

func (*ChannelGroupLegacyCleanupMigration) Version() string {
	return channelGroupLegacyCleanupVersion
}

func (*ChannelGroupLegacyCleanupMigration) Name() string {
	return "清理渠道分组遗留表、索引与小时汇总旧维度"
}

func (*ChannelGroupLegacyCleanupMigration) Description() string {
	return "将 msg_hourly_summary 的 platform 维度迁移为 canonical group_code 并合并重复桶，删除遗留备份/废弃表，重命名指向 group_code 的旧命名索引"
}

var channelGroupLegacyCleanupTables = []string{
	"message_hub_account_fix_bak",
	"tenant_edition_settings",
	"tenant_modules_bak_20261030",
	"_zombie_backup_1207",
	"unified_messages",
	"unified_replies",
	"platform_accounts",
}

type channelGroupLegacyIndexRename struct {
	table      string
	legacyName string
	canonical  string
	columns    string
	unique     bool
}

var channelGroupLegacyIndexRenames = []channelGroupLegacyIndexRename{
	{"after_sales", "idx_after_sales_platform", "idx_after_sales_group_code", `"group_code"`, false},
	{"channel_accounts", "idx_channel_accounts_channel_id", "idx_channel_accounts_group_code", `"group_code"`, false},
	{"external_customers", "idx_extcust_platform_external", "idx_external_customers_group_code_external_id", `"group_code", "external_id"`, false},
	{"external_orders", "idx_external_orders_platform", "idx_external_orders_group_code", `"group_code"`, false},
	{"external_orders", "uq_external_orders_platform_order_id", "uq_external_orders_group_code_order_id", `"tenant_id", "group_code", "order_id"`, true},
	{"external_products", "idx_external_products_platform", "idx_external_products_group_code", `"group_code"`, false},
	{"inbox_conversations", "idx_inbox_conversations_platform", "idx_inbox_conversations_group_code", `"group_code"`, false},
	{"integration_accounts", "idx_integration_accounts_platform", "idx_integration_accounts_group_code", `"group_code"`, false},
	{"integration_templates", "idx_integration_templates_platform", "idx_integration_templates_group_code", `"group_code"`, false},
	{"message_hub", "idx_message_hub_platform", "idx_message_hub_group_code", `"group_code"`, false},
	{"reach_delayed_outbound", "idx_reach_delayed_outbound_platform", "idx_reach_delayed_outbound_group_code", `"group_code"`, false},
	{"sync_logs", "idx_sync_logs_platform", "idx_sync_logs_group_code", `"group_code"`, false},
	{"user_blacklist", "idx_user_blacklist_platform", "idx_user_blacklist_group_code", `"group_code"`, false},
	{"webhook_events", "idx_webhook_events_platform", "idx_webhook_events_group_code", `"group_code"`, false},
}

func (m *ChannelGroupLegacyCleanupMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel group legacy cleanup migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := migrateMsgHourlySummaryGroupCode(tx); err != nil {
			return err
		}
		if err := migrateInboxAssignmentsGroupCode(tx); err != nil {
			return err
		}
		for _, table := range channelGroupLegacyCleanupTables {
			if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(table) + " CASCADE").Error; err != nil {
				return fmt.Errorf("drop legacy table %s: %w", table, err)
			}
		}
		if tx.Migrator().HasTable("channel_migration_audits") {
			if err := tx.Exec("DELETE FROM channel_migration_audits WHERE artifact_name IN ?", channelGroupLegacyCleanupTables).Error; err != nil {
				return fmt.Errorf("purge channel group legacy audits: %w", err)
			}
		}
		for _, target := range channelGroupLegacyIndexRenames {
			if !tx.Migrator().HasTable(target.table) || !channelGroupTableHasColumn(tx, target.table, "group_code") {
				continue
			}
			kind := "INDEX"
			if target.unique {
				kind = "UNIQUE INDEX"
			}
			if err := tx.Exec("CREATE " + kind + " IF NOT EXISTS " + quoteIdent(target.canonical) +
				" ON " + quoteIdent(target.table) + " (" + target.columns + ")").Error; err != nil {
				return fmt.Errorf("create canonical index %s: %w", target.canonical, err)
			}
			if target.legacyName != target.canonical {
				if err := tx.Exec("DROP INDEX IF EXISTS " + quoteIdent(target.legacyName)).Error; err != nil {
					return fmt.Errorf("drop legacy index %s: %w", target.legacyName, err)
				}
			}
		}
		return nil
	})
}

func channelGroupTableHasColumn(tx *gorm.DB, table, column string) bool {
	var count int64
	if err := tx.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`, table, column).
		Scan(&count).Error; err != nil {
		return false
	}
	return count > 0
}

type legacyMsgHourlySummaryRow struct {
	TenantID     uint
	HourBucket   time.Time
	MerchantID   uint
	Platform     string
	SessionCount int64
	AICount      int64
	HumanCount   int64
	MessageCount int64
	UpdatedAt    time.Time
}

type canonicalMsgHourlySummaryRow struct {
	TenantID     uint
	HourBucket   time.Time
	MerchantID   uint
	GroupCode    string
	SessionCount int64
	AICount      int64
	HumanCount   int64
	MessageCount int64
	UpdatedAt    time.Time
}

type msgHourlySummaryBucketKey struct {
	tenantID   uint
	hourBucket time.Time
	merchantID uint
	groupCode  string
}

func migrateMsgHourlySummaryGroupCode(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("msg_hourly_summary") {
		return nil
	}
	hasPlatform := channelGroupTableHasColumn(tx, "msg_hourly_summary", "platform")
	hasGroupCode := channelGroupTableHasColumn(tx, "msg_hourly_summary", "group_code")
	if !hasGroupCode {
		if err := tx.Exec(`ALTER TABLE ` + quoteIdent("msg_hourly_summary") +
			` ADD COLUMN IF NOT EXISTS "group_code" varchar(30) NOT NULL DEFAULT ''`).Error; err != nil {
			return fmt.Errorf("add msg_hourly_summary.group_code: %w", err)
		}
	}
	if !hasPlatform {
		return nil
	}
	var legacyRows []legacyMsgHourlySummaryRow
	if err := tx.Raw(`SELECT tenant_id, hour_bucket, merchant_id, platform, session_count, ai_count, human_count, message_count, updated_at
		FROM msg_hourly_summary`).Scan(&legacyRows).Error; err != nil {
		return fmt.Errorf("read msg_hourly_summary legacy rows: %w", err)
	}
	merged := make(map[msgHourlySummaryBucketKey]*canonicalMsgHourlySummaryRow, len(legacyRows))
	for _, row := range legacyRows {
		canonicalGroupCode := migrationLegacyGroupCode(row.Platform)
		key := msgHourlySummaryBucketKey{
			tenantID:   row.TenantID,
			hourBucket: row.HourBucket.UTC(),
			merchantID: row.MerchantID,
			groupCode:  canonicalGroupCode,
		}
		existing := merged[key]
		if existing == nil {
			existing = &canonicalMsgHourlySummaryRow{
				TenantID:   row.TenantID,
				HourBucket: row.HourBucket,
				MerchantID: row.MerchantID,
				GroupCode:  canonicalGroupCode,
				UpdatedAt:  row.UpdatedAt,
			}
			merged[key] = existing
		}
		existing.SessionCount += row.SessionCount
		existing.AICount += row.AICount
		existing.HumanCount += row.HumanCount
		existing.MessageCount += row.MessageCount
		if row.UpdatedAt.After(existing.UpdatedAt) {
			existing.UpdatedAt = row.UpdatedAt
		}
	}
	if err := tx.Exec(`DROP INDEX IF EXISTS ` + quoteIdent("uni_mhs_bucket_dim")).Error; err != nil {
		return fmt.Errorf("drop legacy msg_hourly_summary unique index: %w", err)
	}
	if err := tx.Exec(`DELETE FROM msg_hourly_summary`).Error; err != nil {
		return fmt.Errorf("clear msg_hourly_summary legacy rows: %w", err)
	}
	for _, row := range merged {
		if err := tx.Exec(`INSERT INTO msg_hourly_summary
			(tenant_id, hour_bucket, merchant_id, group_code, session_count, ai_count, human_count, message_count, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.TenantID, row.HourBucket, row.MerchantID, row.GroupCode,
			row.SessionCount, row.AICount, row.HumanCount, row.MessageCount, row.UpdatedAt).Error; err != nil {
			return fmt.Errorf("insert canonical msg_hourly_summary row: %w", err)
		}
	}
	if err := tx.Exec(`ALTER TABLE msg_hourly_summary DROP COLUMN IF EXISTS ` + quoteIdent("platform") + ` CASCADE`).Error; err != nil {
		return fmt.Errorf("drop msg_hourly_summary.platform: %w", err)
	}
	if err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS ` + quoteIdent("uni_mhs_bucket_dim") +
		` ON msg_hourly_summary ("tenant_id", "hour_bucket", "merchant_id", "group_code")`).Error; err != nil {
		return fmt.Errorf("create msg_hourly_summary unique index: %w", err)
	}
	return nil
}

func migrateInboxAssignmentsGroupCode(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("inbox_assignments") {
		return nil
	}
	if !channelGroupTableHasColumn(tx, "inbox_assignments", "platform") {
		return nil
	}
	if !channelGroupTableHasColumn(tx, "inbox_assignments", "group_code") {
		if err := tx.Exec(`ALTER TABLE "inbox_assignments" ADD COLUMN IF NOT EXISTS "group_code" varchar(30) NOT NULL DEFAULT ''`).Error; err != nil {
			return fmt.Errorf("add inbox_assignments.group_code: %w", err)
		}
	}
	type legacyRow struct {
		ID       uint
		Platform string
	}
	var rows []legacyRow
	if err := tx.Raw(`SELECT id, platform FROM inbox_assignments ORDER BY id`).Scan(&rows).Error; err != nil {
		return fmt.Errorf("read inbox_assignments legacy rows: %w", err)
	}
	for _, row := range rows {
		if err := tx.Exec(`UPDATE inbox_assignments SET group_code = ? WHERE id = ?`, migrationLegacyGroupCode(row.Platform), row.ID).Error; err != nil {
			return fmt.Errorf("update inbox_assignments group_code: %w", err)
		}
	}
	if err := tx.Exec(`ALTER TABLE inbox_assignments DROP COLUMN IF EXISTS "platform" CASCADE`).Error; err != nil {
		return fmt.Errorf("drop inbox_assignments.platform: %w", err)
	}
	return nil
}

func (*ChannelGroupLegacyCleanupMigration) Down(context.Context) error { return nil }
