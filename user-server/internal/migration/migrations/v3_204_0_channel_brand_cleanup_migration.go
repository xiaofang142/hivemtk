package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const channelBrandCleanupVersion = "v3.204.0"

type ChannelLegacyBrandCleanupMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelLegacyBrandCleanupMigration)(nil)

func NewChannelLegacyBrandCleanupMigration(db *gorm.DB) *ChannelLegacyBrandCleanupMigration {
	return &ChannelLegacyBrandCleanupMigration{db: db}
}

func (*ChannelLegacyBrandCleanupMigration) Version() string { return channelBrandCleanupVersion }

func (*ChannelLegacyBrandCleanupMigration) Name() string { return "旧品牌渠道历史值清理" }

func (*ChannelLegacyBrandCleanupMigration) Description() string {
	return "归一旧品牌渠道历史值与分组编码，把旧渠道枚举列转换为普通字符串并移除历史枚举类型，记录迁移审计与待清理项"
}

type channelLegacyColumnTarget struct {
	table  string
	column string
}

var channelLegacyColumnTargets = []channelLegacyColumnTarget{
	{table: "channel_accounts", column: "channel_id"},
	{table: "message_hub", column: "platform"},
	{table: "inbox_conversations", column: "platform"},
	{table: "webhook_events", column: "platform"},
	{table: "channel_agent_bindings", column: "channel_type"},
	{table: "bridge_accounts", column: "channel"},
	{table: "platform_channel_accounts", column: "platform"},
	{table: "reach_delayed_outbound", column: "platform"},
	{table: "ai_reply_recovery", column: "platform"},
	{table: "reply_message_scopes", column: "platform"},
	{table: "conversation_memberships", column: "platform"},
	{table: "conversation_message_dispositions", column: "platform"},
	{table: "message_tombstones", column: "platform"},
	{table: "message_trace", column: "channel"},
	{table: "profile_batches", column: "platform"},
	{table: "channel_interactions", column: "channel"},
	{table: "integration_accounts", column: "platform"},
	{table: "sync_logs", column: "platform"},
	{table: "external_customers", column: "platform"},
	{table: "external_orders", column: "platform"},
	{table: "external_products", column: "platform"},
	{table: "reach_deferred_outbound", column: "channel"},
	{table: "tenant_notify_senders", column: "channel"},
	{table: "customer_sessions", column: "platform"},
	{table: "lead_mining_judgements", column: "platform"},
	{table: "lead_mining_notify_routes", column: "channel"},
	{table: "agent_quality_policies", column: "platform"},
	{table: "agent_quality_receipts", column: "platform"},
	{table: "profile_tag_evidence", column: "platform"},
	{table: "profile_tag_suggestions", column: "platform"},
	{table: "profile_tag_vocabulary", column: "platform"},
	{table: "reply_group_grants", column: "platform"},
	{table: "reply_dispatch_decisions", column: "platform"},
	{table: "customer_channels", column: "channel"},
	{table: "lead_notice_events", column: "channel"},
	{table: "lead_notify_outbox", column: "channel"},
	{table: "integration_templates", column: "platform"},
	{table: "reach_pipelines", column: "channel"},
	{table: "reach_jobs", column: "channel"},
	{table: "llm_session_states", column: "platform"},
	{table: "platform_accounts", column: "platform"},
	{table: "after_sales", column: "platform"},
	{table: "channel_route_rules", column: "channel"},
	{table: "channel_event_audits", column: "channel"},
	{table: "contact_consent_events", column: "channel_scope"},
	{table: "contact_preferences", column: "channel"},
	{table: "customer_do_not_contact", column: "channel"},
	{table: "customer_profile_tasks", column: "platform"},
	{table: "user_blacklist", column: "platform"},
	{table: "bridge_selector_health", column: "channel"},
	{table: "supply_chain_notification_events", column: "channel"},
	{table: "business_account_authorizations", column: "channel"},
}

var channelLegacyEnumTypes = []string{"channel_type_enum", "platform_type_enum"}

func (m *ChannelLegacyBrandCleanupMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel brand cleanup migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := ensureChannelMigrationAuditTable(tx); err != nil {
			return err
		}
		convertedColumns, err := convertChannelLegacyEnumColumns(tx)
		if err != nil {
			return err
		}
		if err := dropChannelLegacyEnumTypes(tx, convertedColumns); err != nil {
			return err
		}
		if err := normalizeChannelLegacyAliases(tx); err != nil {
			return err
		}
		if err := backfillChannelLegacyGroupCodes(tx); err != nil {
			return err
		}
		if err := finalizeChannelAccountGroupCodes(tx); err != nil {
			return err
		}
		return nil
	})
}

func (m *ChannelLegacyBrandCleanupMigration) Down(context.Context) error { return nil }

func ensureChannelMigrationAuditTable(tx *gorm.DB) error {
	return tx.Exec(`CREATE TABLE IF NOT EXISTS channel_migration_audits (
		id BIGSERIAL PRIMARY KEY,
		migration_version VARCHAR(32) NOT NULL,
		artifact_kind VARCHAR(64) NOT NULL,
		artifact_name VARCHAR(255) NOT NULL,
		details JSONB NOT NULL DEFAULT '{}'::jsonb,
		recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_channel_migration_audit UNIQUE (migration_version, artifact_kind, artifact_name)
	)`).Error
}

func recordChannelMigrationAudit(tx *gorm.DB, kind, name string, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode channel migration audit %s/%s: %w", kind, name, err)
	}
	return tx.Exec(`INSERT INTO channel_migration_audits
		(migration_version, artifact_kind, artifact_name, details, recorded_at)
		VALUES (?, ?, ?, ?::jsonb, now())
		ON CONFLICT (migration_version, artifact_kind, artifact_name)
		DO UPDATE SET details = EXCLUDED.details, recorded_at = now()`,
		channelBrandCleanupVersion, kind, name, string(payload)).Error
}

type channelEnumColumn struct {
	TableName     string         `gorm:"column:table_name"`
	ColumnName    string         `gorm:"column:column_name"`
	ColumnDefault sql.NullString `gorm:"column:column_default"`
}

func convertChannelLegacyEnumColumns(tx *gorm.DB) (map[string][]string, error) {
	converted := make(map[string][]string, len(channelLegacyEnumTypes))
	for _, enumName := range channelLegacyEnumTypes {
		exists, err := channelEnumTypeExists(tx, enumName)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		var columns []channelEnumColumn
		if err := tx.Raw(`SELECT table_name, column_name, column_default
			FROM information_schema.columns
			WHERE table_schema = 'public' AND udt_name = ?
			ORDER BY table_name, ordinal_position`, enumName).Scan(&columns).Error; err != nil {
			return nil, fmt.Errorf("list columns of %s: %w", enumName, err)
		}
		for _, column := range columns {
			if err := convertChannelEnumColumn(tx, column); err != nil {
				return nil, err
			}
			converted[enumName] = append(converted[enumName], column.TableName+"."+column.ColumnName)
		}
	}
	return converted, nil
}

func channelEnumTypeExists(tx *gorm.DB, enumName string) (bool, error) {
	var exists bool
	if err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM pg_type t
		JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = 'public' AND t.typname = ?
	)`, enumName).Scan(&exists).Error; err != nil {
		return false, fmt.Errorf("check enum type %s: %w", enumName, err)
	}
	return exists, nil
}

func convertChannelEnumColumn(tx *gorm.DB, column channelEnumColumn) error {
	tableIdent := quoteIdent(column.TableName)
	columnIdent := quoteIdent(column.ColumnName)
	if column.ColumnDefault.Valid && strings.TrimSpace(column.ColumnDefault.String) != "" {
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s DROP DEFAULT", tableIdent, columnIdent)).Error; err != nil {
			return fmt.Errorf("drop default on %s.%s: %w", column.TableName, column.ColumnName, err)
		}
	}
	if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE varchar(64) USING %s::text",
		tableIdent, columnIdent, columnIdent)).Error; err != nil {
		return fmt.Errorf("convert %s.%s to varchar: %w", column.TableName, column.ColumnName, err)
	}
	if literal, ok := channelEnumColumnDefaultLiteral(column.ColumnDefault.String); ok {
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT %s",
			tableIdent, columnIdent, quoteChannelSQLString(literal))).Error; err != nil {
			return fmt.Errorf("restore default on %s.%s: %w", column.TableName, column.ColumnName, err)
		}
	}
	return nil
}

func channelEnumColumnDefaultLiteral(expression string) (string, bool) {
	trimmed := strings.TrimSpace(expression)
	if !strings.HasPrefix(trimmed, "'") {
		return "", false
	}
	if castIndex := strings.LastIndex(trimmed, "::"); castIndex > 0 {
		trimmed = trimmed[:castIndex]
	}
	if len(trimmed) < 2 || !strings.HasSuffix(trimmed, "'") {
		return "", false
	}
	return strings.ReplaceAll(trimmed[1:len(trimmed)-1], "''", "'"), true
}

func quoteChannelSQLString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

type channelEnumLabelRow struct {
	EnumLabel string `gorm:"column:enumlabel"`
}

func dropChannelLegacyEnumTypes(tx *gorm.DB, converted map[string][]string) error {
	for _, enumName := range channelLegacyEnumTypes {
		exists, err := channelEnumTypeExists(tx, enumName)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		var labels []channelEnumLabelRow
		if err := tx.Raw(`SELECT e.enumlabel
			FROM pg_enum e
			JOIN pg_type t ON t.oid = e.enumtypid
			JOIN pg_namespace n ON n.oid = t.typnamespace
			WHERE n.nspname = 'public' AND t.typname = ?
			ORDER BY e.enumsortorder`, enumName).Scan(&labels).Error; err != nil {
			return fmt.Errorf("read labels of %s: %w", enumName, err)
		}
		labelValues := make([]string, 0, len(labels))
		for _, label := range labels {
			labelValues = append(labelValues, label.EnumLabel)
		}
		var remaining int
		if err := tx.Raw(`SELECT COUNT(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND udt_name = ?`, enumName).Scan(&remaining).Error; err != nil {
			return fmt.Errorf("count remaining columns of %s: %w", enumName, err)
		}
		status := "dropped"
		if remaining == 0 {
			if err := tx.Exec("DROP TYPE " + quoteIdent(enumName)).Error; err != nil {
				return fmt.Errorf("drop enum type %s: %w", enumName, err)
			}
		} else {
			status = "retained_due_to_dependency"
		}
		columns := converted[enumName]
		if columns == nil {
			columns = []string{}
		}
		if err := recordChannelMigrationAudit(tx, "legacy_enum_type", enumName, map[string]any{
			"labels":            labelValues,
			"converted_columns": columns,
			"status":            status,
		}); err != nil {
			return err
		}
	}
	return nil
}

func normalizeChannelLegacyAliases(tx *gorm.DB) error {
	seen := make(map[string]struct{})
	targets := make([]channelLegacyColumnTarget, 0, len(channelLegacyColumnTargets)+len(legacyChannelColumns))
	appendTarget := func(target channelLegacyColumnTarget) {
		key := target.table + "." + target.column
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		targets = append(targets, target)
	}
	for _, target := range channelLegacyColumnTargets {
		appendTarget(target)
	}
	for _, pair := range legacyChannelColumns {
		appendTarget(channelLegacyColumnTarget{table: pair.Table, column: pair.Column})
	}
	for _, target := range targets {
		if !tx.Migrator().HasTable(target.table) || !tx.Migrator().HasColumn(target.table, target.column) {
			continue
		}
		dataType, err := channelColumnDataType(tx, target.table, target.column)
		if err != nil {
			return err
		}
		if dataType == "USER-DEFINED" {
			if err := recordChannelMigrationAudit(tx, "pending_legacy_column", target.table+"."+target.column, map[string]any{
				"reason": "unconverted_enum_column",
			}); err != nil {
				return err
			}
			continue
		}
		if dataType != "character varying" && dataType != "character" && dataType != "text" {
			continue
		}
		var updated int64
		statement := fmt.Sprintf("UPDATE %s SET %s = ? WHERE %s = ?",
			quoteIdent(target.table), quoteIdent(target.column), quoteIdent(target.column))
		for _, alias := range legacyChannelCodes {
			if alias.Old == alias.New {
				continue
			}
			result := tx.Exec(statement, alias.New, alias.Old)
			if result.Error != nil {
				return fmt.Errorf("normalize %s.%s alias %s: %w", target.table, target.column, alias.Old, result.Error)
			}
			updated += result.RowsAffected
		}
		if updated > 0 {
			if err := recordChannelMigrationAudit(tx, "legacy_alias_normalized", target.table+"."+target.column, map[string]any{
				"updated_rows": updated,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func channelColumnDataType(tx *gorm.DB, table, column string) (string, error) {
	var dataType string
	if err := tx.Raw(`SELECT data_type FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = ? AND column_name = ?`,
		table, column).Scan(&dataType).Error; err != nil {
		return "", fmt.Errorf("read type of %s.%s: %w", table, column, err)
	}
	return dataType, nil
}

func backfillChannelLegacyGroupCodes(tx *gorm.DB) error {
	for _, target := range channelLegacyColumnTargets {
		if target.table == "channel_accounts" {
			continue
		}
		if !tx.Migrator().HasTable(target.table) || !tx.Migrator().HasColumn(target.table, target.column) {
			continue
		}
		if !tx.Migrator().HasColumn(target.table, "group_code") {
			if err := recordChannelMigrationAudit(tx, "pending_group_code_column", target.table+"."+target.column, map[string]any{
				"reason": "group_code_column_missing",
			}); err != nil {
				return err
			}
			continue
		}
		var legacyValues []string
		listSQL := fmt.Sprintf(`SELECT DISTINCT %s FROM %s
			WHERE (group_code = '' OR group_code IS NULL)
			  AND %s IS NOT NULL AND %s <> ''
			ORDER BY 1`,
			quoteIdent(target.column), quoteIdent(target.table), quoteIdent(target.column), quoteIdent(target.column))
		if err := tx.Raw(listSQL).Scan(&legacyValues).Error; err != nil {
			return fmt.Errorf("list legacy values of %s.%s: %w", target.table, target.column, err)
		}
		var backfilled int64
		updateSQL := fmt.Sprintf(`UPDATE %s SET group_code = ?
			WHERE (group_code = '' OR group_code IS NULL) AND %s = ?`,
			quoteIdent(target.table), quoteIdent(target.column))
		for _, legacyValue := range legacyValues {
			result := tx.Exec(updateSQL, channelgroup.LegacyChannelGroupCode(legacyValue), legacyValue)
			if result.Error != nil {
				return fmt.Errorf("backfill group_code on %s for %s: %w", target.table, legacyValue, result.Error)
			}
			backfilled += result.RowsAffected
		}
		normalized, err := normalizeChannelGroupCodeColumn(tx, target.table)
		if err != nil {
			return err
		}
		var remaining int64
		verifySQL := fmt.Sprintf(`SELECT COUNT(*) FROM %s
			WHERE (group_code = '' OR group_code IS NULL) AND %s IS NOT NULL AND %s <> ''`,
			quoteIdent(target.table), quoteIdent(target.column), quoteIdent(target.column))
		if err := tx.Raw(verifySQL).Scan(&remaining).Error; err != nil {
			return fmt.Errorf("verify group_code on %s: %w", target.table, err)
		}
		if remaining > 0 {
			return fmt.Errorf("channel brand cleanup: %s has %d rows with legacy %s but empty group_code",
				target.table, remaining, target.column)
		}
		if err := recordChannelMigrationAudit(tx, "group_code_backfill", target.table, map[string]any{
			"legacy_column":             target.column,
			"backfilled_rows":           backfilled,
			"normalized_rows":           normalized,
			"legacy_column_retained":    true,
			"structure_cleanup_blocked": true,
		}); err != nil {
			return err
		}
	}
	return nil
}

func normalizeChannelGroupCodeColumn(tx *gorm.DB, table string) (int64, error) {
	var currentValues []string
	query := fmt.Sprintf(`SELECT DISTINCT group_code FROM %s
		WHERE group_code IS NOT NULL AND group_code <> ''
		ORDER BY 1`, quoteIdent(table))
	if err := tx.Raw(query).Scan(&currentValues).Error; err != nil {
		return 0, fmt.Errorf("list group_code values of %s: %w", table, err)
	}
	var normalized int64
	updateSQL := fmt.Sprintf("UPDATE %s SET group_code = ? WHERE group_code = ?", quoteIdent(table))
	for _, current := range currentValues {
		resolved, ok := channelgroup.ResolveLegacyChannelGroupCode(strings.ToLower(strings.TrimSpace(current)))
		if !ok || resolved == current {
			continue
		}
		result := tx.Exec(updateSQL, resolved, current)
		if result.Error != nil {
			return normalized, fmt.Errorf("normalize group_code on %s from %s: %w", table, current, result.Error)
		}
		normalized += result.RowsAffected
	}
	return normalized, nil
}

func finalizeChannelAccountGroupCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("channel_accounts") {
		return nil
	}
	if !tx.Migrator().HasColumn("channel_accounts", "group_code") {
		return recordChannelMigrationAudit(tx, "pending_group_code_column", "channel_accounts.channel_id", map[string]any{
			"reason": "group_code_column_missing",
		})
	}
	var backfilled int64
	if tx.Migrator().HasTable("channels") &&
		tx.Migrator().HasColumn("channel_accounts", "channel_id") &&
		tx.Migrator().HasColumn("channels", "id") &&
		tx.Migrator().HasColumn("channels", "code") {
		var channelCodes []string
		if err := tx.Raw(`SELECT DISTINCT c.code
			FROM channel_accounts a
			JOIN channels c ON c.id = a.channel_id
			WHERE (a.group_code = '' OR a.group_code IS NULL)
			  AND c.code IS NOT NULL AND c.code <> ''
			ORDER BY 1`).Scan(&channelCodes).Error; err != nil {
			return fmt.Errorf("list channel codes for channel_accounts: %w", err)
		}
		for _, channelCode := range channelCodes {
			result := tx.Exec(`UPDATE channel_accounts
				SET group_code = ?
				WHERE (group_code = '' OR group_code IS NULL)
				  AND channel_id IN (SELECT id FROM channels WHERE code = ?)`,
				channelgroup.LegacyChannelGroupCode(channelCode), channelCode)
			if result.Error != nil {
				return fmt.Errorf("backfill channel_accounts group_code for %s: %w", channelCode, result.Error)
			}
			backfilled += result.RowsAffected
		}
	}
	normalized, err := normalizeChannelGroupCodeColumn(tx, "channel_accounts")
	if err != nil {
		return err
	}
	return recordChannelMigrationAudit(tx, "group_code_backfill", "channel_accounts", map[string]any{
		"legacy_column":             "channel_id",
		"backfilled_rows":           backfilled,
		"normalized_rows":           normalized,
		"legacy_column_retained":    true,
		"structure_cleanup_blocked": true,
	})
}
