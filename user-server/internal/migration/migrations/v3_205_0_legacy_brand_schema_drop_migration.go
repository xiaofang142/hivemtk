package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const legacyBrandSchemaDropVersion = "v3.205.0"

type LegacyBrandSchemaDropMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LegacyBrandSchemaDropMigration)(nil)

func NewLegacyBrandSchemaDropMigration(db *gorm.DB) *LegacyBrandSchemaDropMigration {
	return &LegacyBrandSchemaDropMigration{db: db}
}

func (*LegacyBrandSchemaDropMigration) Version() string { return legacyBrandSchemaDropVersion }

func (*LegacyBrandSchemaDropMigration) Name() string {
	return "破坏性清理旧品牌列、索引与遗留表"
}

func (*LegacyBrandSchemaDropMigration) Description() string {
	return "回填并移除事件证据表旧 brand channel 列、重建分组唯一索引，删除旧品牌遗留表与历史枚举类型"
}

type legacyBrandIndexRebuild struct {
	table        string
	index        string
	groupColumns []string
}

var legacyBrandIndexRebuilds = []legacyBrandIndexRebuild{
	{
		table:        "channel_event_audits",
		index:        "idx_channel_event_audit",
		groupColumns: []string{"tenant_id", "group_code", "account_id", "channel_msg_id", "event_type"},
	},
	{
		table:        "channel_interactions",
		index:        "idx_interaction_identity",
		groupColumns: []string{"tenant_id", "group_code", "account_id", "interaction_id"},
	},
}

var legacyBrandOrphanTables = []string{"channel_identify_codes", "personal_wechat_accounts"}

func (m *LegacyBrandSchemaDropMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("legacy brand schema drop migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := dropRemainingChannelEnumTypes(tx); err != nil {
			return err
		}
		for _, rebuild := range legacyBrandIndexRebuilds {
			if err := normalizeLegacyBrandColumn(tx, rebuild.table, "channel"); err != nil {
				return err
			}
			if err := rebuildLegacyBrandIndex(tx, rebuild); err != nil {
				return err
			}
		}
		if err := normalizeIntegrationGroupCodes(tx); err != nil {
			return err
		}
		for _, table := range legacyBrandOrphanTables {
			if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(table)).Error; err != nil {
				return fmt.Errorf("drop legacy brand table %s: %w", table, err)
			}
		}
		return nil
	})
}

func (*LegacyBrandSchemaDropMigration) Down(context.Context) error { return nil }

func dropRemainingChannelEnumTypes(tx *gorm.DB) error {
	for _, enumName := range channelLegacyEnumTypes {
		exists, err := channelEnumTypeExists(tx, enumName)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		if _, err := convertChannelLegacyEnumColumns(tx); err != nil {
			return err
		}
		if err := tx.Exec("DROP TYPE IF EXISTS " + quoteIdent(enumName)).Error; err != nil {
			return fmt.Errorf("drop legacy enum type %s: %w", enumName, err)
		}
	}
	return nil
}

func normalizeLegacyBrandColumn(tx *gorm.DB, table, legacyColumn string) error {
	if !tx.Migrator().HasTable(table) {
		return nil
	}
	if !tx.Migrator().HasColumn(table, "group_code") {
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''",
			quoteIdent(table))).Error; err != nil {
			return fmt.Errorf("add group_code to %s: %w", table, err)
		}
	}
	if err := tx.Exec(fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s (group_code)",
		quoteIdent("idx_"+table+"_group_code"), quoteIdent(table))).Error; err != nil {
		return fmt.Errorf("index group_code on %s: %w", table, err)
	}
	if !tx.Migrator().HasColumn(table, legacyColumn) {
		return nil
	}
	var legacyValues []string
	if err := tx.Raw(fmt.Sprintf(`SELECT DISTINCT %s FROM %s
		WHERE group_code = '' AND %s IS NOT NULL AND %s <> ''
		ORDER BY 1`, quoteIdent(legacyColumn), quoteIdent(table), quoteIdent(legacyColumn), quoteIdent(legacyColumn))).
		Scan(&legacyValues).Error; err != nil {
		return fmt.Errorf("list legacy %s values on %s: %w", legacyColumn, table, err)
	}
	for _, legacyValue := range legacyValues {
		groupCode := channelgroup.LegacyChannelGroupCode(strings.ToLower(strings.TrimSpace(legacyValue)))
		if err := tx.Exec(fmt.Sprintf("UPDATE %s SET group_code = ? WHERE group_code = '' AND %s = ?",
			quoteIdent(table), quoteIdent(legacyColumn)), groupCode, legacyValue).Error; err != nil {
			return fmt.Errorf("backfill group_code on %s for %s: %w", table, legacyValue, err)
		}
	}
	return nil
}

func rebuildLegacyBrandIndex(tx *gorm.DB, rebuild legacyBrandIndexRebuild) error {
	if !tx.Migrator().HasTable(rebuild.table) {
		return nil
	}
	if err := tx.Exec("DROP INDEX IF EXISTS " + quoteIdent(rebuild.index)).Error; err != nil {
		return fmt.Errorf("drop legacy index %s: %w", rebuild.index, err)
	}
	legacyExists := tx.Migrator().HasColumn(rebuild.table, "channel")
	if legacyExists {
		if err := deduplicateLegacyBrandRows(tx, rebuild); err != nil {
			return err
		}
	}
	if err := tx.Exec(fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS %s ON %s (%s)",
		quoteIdent(rebuild.index), quoteIdent(rebuild.table), joinedQuotedColumns(rebuild.groupColumns))).Error; err != nil {
		return fmt.Errorf("create group index %s: %w", rebuild.index, err)
	}
	if legacyExists {
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN IF EXISTS channel", quoteIdent(rebuild.table))).Error; err != nil {
			return fmt.Errorf("drop legacy channel column on %s: %w", rebuild.table, err)
		}
	}
	return nil
}

func joinedQuotedColumns(columns []string) string {
	quoted := make([]string, 0, len(columns))
	for _, column := range columns {
		quoted = append(quoted, quoteIdent(column))
	}
	return strings.Join(quoted, ", ")
}

func deduplicateLegacyBrandRows(tx *gorm.DB, rebuild legacyBrandIndexRebuild) error {
	conditions := make([]string, 0, len(rebuild.groupColumns))
	for _, column := range rebuild.groupColumns {
		if column == "tenant_id" {
			continue
		}
		conditions = append(conditions, fmt.Sprintf("current_row.%s = duplicate_row.%s", quoteIdent(column), quoteIdent(column)))
	}
	conditions = append(conditions, "current_row.tenant_id = duplicate_row.tenant_id")
	statement := fmt.Sprintf(`DELETE FROM %s current_row
		USING %s duplicate_row
		WHERE current_row.id > duplicate_row.id AND %s`,
		quoteIdent(rebuild.table), quoteIdent(rebuild.table), strings.Join(conditions, " AND "))
	if err := tx.Exec(statement).Error; err != nil {
		return fmt.Errorf("deduplicate legacy rows on %s: %w", rebuild.table, err)
	}
	return nil
}

var integrationGroupCodeTables = []string{
	"integration_accounts",
	"sync_logs",
	"external_customers",
	"external_orders",
	"external_products",
	"integration_templates",
}

func normalizeIntegrationGroupCodes(tx *gorm.DB) error {
	for _, table := range integrationGroupCodeTables {
		if !tx.Migrator().HasTable(table) ||
			!tx.Migrator().HasColumn(table, "platform") ||
			!tx.Migrator().HasColumn(table, "group_code") {
			continue
		}
		if err := tx.Exec(fmt.Sprintf(`UPDATE %s
			SET group_code = LOWER(BTRIM(platform))
			WHERE platform IS NOT NULL AND BTRIM(platform) <> ''
			  AND group_code <> LOWER(BTRIM(platform))`, quoteIdent(table))).Error; err != nil {
			return fmt.Errorf("normalize integration group_code on %s: %w", table, err)
		}
	}
	return nil
}
