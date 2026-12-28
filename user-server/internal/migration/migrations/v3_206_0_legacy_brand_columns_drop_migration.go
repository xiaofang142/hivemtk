package migrations

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const legacyBrandColumnsDropVersion = "v3.206.0"

type LegacyBrandColumnsDropMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LegacyBrandColumnsDropMigration)(nil)

func NewLegacyBrandColumnsDropMigration(db *gorm.DB) *LegacyBrandColumnsDropMigration {
	return &LegacyBrandColumnsDropMigration{db: db}
}

func (*LegacyBrandColumnsDropMigration) Version() string { return legacyBrandColumnsDropVersion }

func (*LegacyBrandColumnsDropMigration) Name() string {
	return "删除旧品牌列并重建分组索引"
}

func (*LegacyBrandColumnsDropMigration) Description() string {
	return "回填 group_code，重建引用旧品牌列的索引与约束，删除旧品牌列"
}

type legacyBrandColumnTarget struct {
	table        string
	legacyColumn string
	integration  bool
}

var legacyBrandColumnTargets = []legacyBrandColumnTarget{
	{table: "channel_accounts", legacyColumn: "channel_id"},
	{table: "message_hub", legacyColumn: "platform"},
	{table: "inbox_conversations", legacyColumn: "platform"},
	{table: "webhook_events", legacyColumn: "platform"},
	{table: "channel_agent_bindings", legacyColumn: "channel_type"},
	{table: "bridge_accounts", legacyColumn: "channel"},
	{table: "platform_channel_accounts", legacyColumn: "platform"},
	{table: "reach_delayed_outbound", legacyColumn: "platform"},
	{table: "ai_reply_recovery", legacyColumn: "platform"},
	{table: "reply_message_scopes", legacyColumn: "platform"},
	{table: "conversation_memberships", legacyColumn: "platform"},
	{table: "conversation_message_dispositions", legacyColumn: "platform"},
	{table: "message_tombstones", legacyColumn: "platform"},
	{table: "message_trace", legacyColumn: "channel"},
	{table: "profile_batches", legacyColumn: "platform"},
	{table: "integration_accounts", legacyColumn: "platform", integration: true},
	{table: "sync_logs", legacyColumn: "platform", integration: true},
	{table: "external_customers", legacyColumn: "platform", integration: true},
	{table: "external_orders", legacyColumn: "platform", integration: true},
	{table: "external_products", legacyColumn: "platform", integration: true},
	{table: "integration_templates", legacyColumn: "platform", integration: true},
	{table: "reach_deferred_outbound", legacyColumn: "channel"},
	{table: "tenant_notify_senders", legacyColumn: "channel", integration: true},
	{table: "customer_sessions", legacyColumn: "platform"},
	{table: "lead_mining_judgements", legacyColumn: "platform"},
	{table: "lead_mining_notify_routes", legacyColumn: "channel"},
	{table: "agent_quality_policies", legacyColumn: "platform"},
	{table: "agent_quality_receipts", legacyColumn: "platform"},
	{table: "profile_tag_evidence", legacyColumn: "platform"},
	{table: "profile_tag_suggestions", legacyColumn: "platform"},
	{table: "profile_tag_vocabulary", legacyColumn: "platform"},
	{table: "reply_group_grants", legacyColumn: "platform"},
	{table: "reply_dispatch_decisions", legacyColumn: "platform"},
	{table: "customer_channels", legacyColumn: "channel"},
	{table: "lead_notice_events", legacyColumn: "channel", integration: true},
	{table: "lead_notify_outbox", legacyColumn: "channel", integration: true},
	{table: "reach_pipelines", legacyColumn: "channel"},
	{table: "reach_jobs", legacyColumn: "channel"},
	{table: "llm_session_states", legacyColumn: "platform"},
	{table: "platform_accounts", legacyColumn: "platform"},
	{table: "after_sales", legacyColumn: "platform"},
	{table: "channel_route_rules", legacyColumn: "channel"},
	{table: "contact_consent_events", legacyColumn: "channel_scope"},
	{table: "contact_preferences", legacyColumn: "channel"},
	{table: "customer_do_not_contact", legacyColumn: "channel"},
	{table: "customer_profile_tasks", legacyColumn: "platform"},
	{table: "user_blacklist", legacyColumn: "platform"},
	{table: "bridge_selector_health", legacyColumn: "channel"},
	{table: "supply_chain_notification_events", legacyColumn: "channel"},
	{table: "business_account_authorizations", legacyColumn: "channel"},
	{table: "profile_subject_progress", legacyColumn: "platform"},
	{table: "agent_quality_samples", legacyColumn: "platform"},
	{table: "customer_profile_runs", legacyColumn: "platform"},
	{table: "lead_demand_evidence", legacyColumn: "platform"},
	{table: "lead_analysis_scopes", legacyColumn: "platform"},
	{table: "reach_compliance_log", legacyColumn: "channel"},
	{table: "bridge_follow_events", legacyColumn: "channel"},
}

func (m *LegacyBrandColumnsDropMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("legacy brand columns drop migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, target := range legacyBrandColumnTargets {
			if err := dropLegacyBrandColumn(tx, target); err != nil {
				return err
			}
		}
		return nil
	})
}

func (*LegacyBrandColumnsDropMigration) Down(context.Context) error { return nil }

func dropLegacyBrandColumn(tx *gorm.DB, target legacyBrandColumnTarget) error {
	if !tx.Migrator().HasTable(target.table) {
		return nil
	}
	if !tx.Migrator().HasColumn(target.table, "group_code") {
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''",
			quoteIdent(target.table))).Error; err != nil {
			return fmt.Errorf("add group_code to %s: %w", target.table, err)
		}
	}
	hasLegacy := tx.Migrator().HasColumn(target.table, target.legacyColumn)
	if hasLegacy {
		if err := backfillLegacyBrandGroupCodes(tx, target); err != nil {
			return err
		}
	}
	if !target.integration {
		if err := normalizeLegacyBrandGroupCodes(tx, target.table); err != nil {
			return err
		}
	}
	if err := fallbackEmptyLegacyBrandGroupCodes(tx, target.table); err != nil {
		return err
	}
	if target.table == "customer_channels" && hasLegacy {
		if err := validateCustomerChannelKeyCollisions(tx); err != nil {
			return err
		}
	}
	if err := tx.Exec(fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s (group_code)",
		quoteIdent("idx_"+target.table+"_group_code"), quoteIdent(target.table))).Error; err != nil {
		return fmt.Errorf("index group_code on %s: %w", target.table, err)
	}
	if !hasLegacy {
		return nil
	}
	if err := rebuildLegacyBrandConstraints(tx, target.table, target.legacyColumn); err != nil {
		return err
	}
	if err := rebuildLegacyBrandIndexes(tx, target.table, target.legacyColumn); err != nil {
		return err
	}
	if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN IF EXISTS %s",
		quoteIdent(target.table), quoteIdent(target.legacyColumn))).Error; err != nil {
		return fmt.Errorf("drop legacy %s.%s: %w", target.table, target.legacyColumn, err)
	}
	return nil
}

func validateCustomerChannelKeyCollisions(tx *gorm.DB) error {
	var conflicts int64
	if err := tx.Raw(`SELECT COUNT(*) FROM (
		SELECT 1 FROM customer_channels
		GROUP BY tenant_id, one_id, group_code
		HAVING COUNT(*) > 1
	) duplicates`).Scan(&conflicts).Error; err != nil {
		return fmt.Errorf("check normalized customer channel keys: %w", err)
	}
	if conflicts > 0 {
		return fmt.Errorf("%d duplicate customer channel key groups after normalizing channel to group_code; reconcile customer_channels before migration", conflicts)
	}
	return nil
}

func backfillLegacyBrandGroupCodes(tx *gorm.DB, target legacyBrandColumnTarget) error {
	if target.integration {
		return tx.Exec(fmt.Sprintf(`UPDATE %s
			SET group_code = LOWER(BTRIM(%s::text))
			WHERE %s IS NOT NULL AND BTRIM(%s::text) <> ''
			  AND group_code <> LOWER(BTRIM(%s::text))`,
			quoteIdent(target.table), quoteIdent(target.legacyColumn),
			quoteIdent(target.legacyColumn), quoteIdent(target.legacyColumn),
			quoteIdent(target.legacyColumn))).Error
	}
	var legacyValues []string
	if err := tx.Raw(fmt.Sprintf(`SELECT DISTINCT %s::text FROM %s
		WHERE group_code = '' AND %s IS NOT NULL AND %s::text <> ''
		ORDER BY 1`,
		quoteIdent(target.legacyColumn), quoteIdent(target.table),
		quoteIdent(target.legacyColumn), quoteIdent(target.legacyColumn))).
		Scan(&legacyValues).Error; err != nil {
		return fmt.Errorf("list legacy %s values on %s: %w", target.legacyColumn, target.table, err)
	}
	for _, legacyValue := range legacyValues {
		groupCode := migrationLegacyGroupCode(legacyValue)
		if err := tx.Exec(fmt.Sprintf("UPDATE %s SET group_code = ? WHERE group_code = '' AND %s = ?",
			quoteIdent(target.table), quoteIdent(target.legacyColumn)), groupCode, legacyValue).Error; err != nil {
			return fmt.Errorf("backfill group_code on %s for %s: %w", target.table, legacyValue, err)
		}
	}
	return nil
}

func fallbackEmptyLegacyBrandGroupCodes(tx *gorm.DB, table string) error {
	if err := tx.Exec(fmt.Sprintf("UPDATE %s SET group_code = ? WHERE group_code IS NULL OR BTRIM(group_code) = ''",
		quoteIdent(table)), channelgroup.CodeCustom).Error; err != nil {
		return fmt.Errorf("fallback empty group_code on %s: %w", table, err)
	}
	return nil
}

func normalizeLegacyBrandGroupCodes(tx *gorm.DB, table string) error {
	var groupValues []string
	if err := tx.Raw(fmt.Sprintf(`SELECT DISTINCT group_code FROM %s WHERE group_code <> '' ORDER BY 1`,
		quoteIdent(table))).Scan(&groupValues).Error; err != nil {
		return fmt.Errorf("list group_code values on %s: %w", table, err)
	}
	for _, groupValue := range groupValues {
		normalized := migrationLegacyGroupCode(groupValue)
		if normalized == groupValue {
			continue
		}
		if err := tx.Exec(fmt.Sprintf("UPDATE %s SET group_code = ? WHERE group_code = ?",
			quoteIdent(table)), normalized, groupValue).Error; err != nil {
			return fmt.Errorf("normalize group_code on %s for %s: %w", table, groupValue, err)
		}
	}
	return nil
}

type legacyConstraintRow struct {
	Name       string `gorm:"column:name"`
	Definition string `gorm:"column:definition"`
}

func legacyColumnTokenPattern(column string) string {
	return `\m` + regexp.QuoteMeta(column) + `\M`
}

func legacyColumnGoTokenPattern(column string) string {
	return `\b` + regexp.QuoteMeta(column) + `\b`
}

func rebuildLegacyBrandConstraints(tx *gorm.DB, table, legacyColumn string) error {
	pattern := legacyColumnTokenPattern(legacyColumn)
	var rows []legacyConstraintRow
	if err := tx.Raw(`SELECT con.conname AS name, pg_get_constraintdef(con.oid) AS definition
		FROM pg_constraint con
		JOIN pg_class rel ON rel.oid = con.conrelid
		JOIN pg_namespace ns ON ns.oid = rel.relnamespace
		WHERE ns.nspname = 'public' AND rel.relname = ?
		  AND con.contype IN ('p', 'u')
		  AND pg_get_constraintdef(con.oid) ~ ?`, table, pattern).Scan(&rows).Error; err != nil {
		return fmt.Errorf("list legacy constraints on %s: %w", table, err)
	}
	for _, row := range rows {
		replaced := regexp.MustCompile(legacyColumnGoTokenPattern(legacyColumn)).ReplaceAllString(row.Definition, "group_code")
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quoteIdent(table), quoteIdent(row.Name))).Error; err != nil {
			return fmt.Errorf("drop constraint %s on %s: %w", row.Name, table, err)
		}
		if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s %s",
			quoteIdent(table), quoteIdent(row.Name), replaced)).Error; err != nil {
			return fmt.Errorf("recreate constraint %s on %s: %w", row.Name, table, err)
		}
	}
	return nil
}

type legacyIndexRow struct {
	Name       string `gorm:"column:name"`
	Definition string `gorm:"column:definition"`
}

func rebuildLegacyBrandIndexes(tx *gorm.DB, table, legacyColumn string) error {
	pattern := legacyColumnTokenPattern(legacyColumn)
	var rows []legacyIndexRow
	if err := tx.Raw(`SELECT idx.relname AS name, pg_get_indexdef(i.indexrelid) AS definition
		FROM pg_index i
		JOIN pg_class idx ON idx.oid = i.indexrelid
		JOIN pg_class rel ON rel.oid = i.indrelid
		JOIN pg_namespace ns ON ns.oid = rel.relnamespace
		WHERE ns.nspname = 'public' AND rel.relname = ? AND NOT i.indisprimary
		  AND (
			EXISTS (
				SELECT 1 FROM unnest(i.indkey) AS key
				JOIN pg_attribute attr ON attr.attrelid = i.indrelid AND attr.attnum = key
				WHERE attr.attname = ?
			)
			OR COALESCE(pg_get_expr(i.indpred, i.indrelid), '') ~ ?
		  )
		ORDER BY idx.relname`, table, legacyColumn, pattern).Scan(&rows).Error; err != nil {
		return fmt.Errorf("list legacy indexes on %s: %w", table, err)
	}
	for _, row := range rows {
		replaced := regexp.MustCompile(legacyColumnGoTokenPattern(legacyColumn)).ReplaceAllString(row.Definition, "group_code")
		if err := tx.Exec("DROP INDEX IF EXISTS " + quoteIdent(row.Name)).Error; err != nil {
			return fmt.Errorf("drop index %s on %s: %w", row.Name, table, err)
		}
		if strings.Contains(replaced, "UNIQUE INDEX") {
			if err := prepareLegacyUniqueIndexRows(tx, table, row.Name, replaced); err != nil {
				return fmt.Errorf("prepare unique index %s on %s: %w", row.Name, table, err)
			}
		}
		if err := tx.Exec(replaced).Error; err != nil {
			return fmt.Errorf("recreate index %s on %s: %w", row.Name, table, err)
		}
	}
	return nil
}

func prepareLegacyUniqueIndexRows(tx *gorm.DB, table, indexName, indexDefinition string) error {
	if table == "channel_agent_bindings" && indexName == "idx_channel_binding_unique" {
		var conflicts int64
		if err := tx.Raw(`SELECT COUNT(*) FROM (
			SELECT 1 FROM channel_agent_bindings
			GROUP BY tenant_id, group_code, account_id, COALESCE(chat_id, '') HAVING COUNT(*) > 1
		) duplicates`).Scan(&conflicts).Error; err != nil {
			return err
		}
		if conflicts > 0 {
			return fmt.Errorf("%d duplicate key groups after normalizing channel bindings; reconcile account defaults before migration", conflicts)
		}
		return nil
	}
	if table == "bridge_selector_health" && indexName == "uk_bridge_sel_health" {
		return mergeBridgeSelectorHealthRows(tx)
	}
	columns, err := legacyUniqueIndexColumns(indexDefinition)
	if err != nil {
		return nil
	}
	conditions := make([]string, 0, len(columns))
	for _, column := range columns {
		conditions = append(conditions, quoteIdent(column))
	}
	var count int64
	statement := fmt.Sprintf(`SELECT COUNT(*) FROM (
		SELECT 1 FROM %s GROUP BY %s HAVING COUNT(*) > 1
	) duplicates`, quoteIdent(table), strings.Join(conditions, ", "))
	if err := tx.Raw(statement).Scan(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%d duplicate key groups remain after group_code normalization for (%s)", count, strings.Join(columns, ", "))
	}
	return nil
}

func mergeBridgeSelectorHealthRows(tx *gorm.DB) error {
	if err := tx.Exec(`CREATE TEMPORARY TABLE bridge_selector_health_merge ON COMMIT DROP AS
		SELECT tenant_id, group_code, field,
		       SUM(attempts)::bigint AS attempts,
		       SUM(hits)::bigint AS hits,
		       MIN(first_seen_at) AS first_seen_at,
		       MAX(last_report_at) AS last_report_at,
		       MIN(created_at) AS created_at,
		       MAX(updated_at) AS updated_at,
		       MIN(id) AS keep_id
		FROM bridge_selector_health
		GROUP BY tenant_id, group_code, field
		HAVING COUNT(*) > 1`).Error; err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM bridge_selector_health health
		USING bridge_selector_health_merge merged
		WHERE health.tenant_id = merged.tenant_id
		  AND health.group_code = merged.group_code
		  AND health.field = merged.field
		  AND health.id <> merged.keep_id`).Error; err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE bridge_selector_health health
		SET attempts = merged.attempts,
		    hits = merged.hits,
		    first_seen_at = merged.first_seen_at,
		    last_report_at = merged.last_report_at,
		    created_at = merged.created_at,
		    updated_at = merged.updated_at
		FROM bridge_selector_health_merge merged
		WHERE health.id = merged.keep_id`).Error; err != nil {
		return err
	}
	return tx.Exec("DROP TABLE IF EXISTS bridge_selector_health_merge").Error
}

func legacyUniqueIndexColumns(indexDefinition string) ([]string, error) {
	open := strings.Index(indexDefinition, "USING btree (")
	if open == -1 {
		return nil, errors.New("not a simple btree index")
	}
	start := open + len("USING btree (")
	depth := 1
	end := -1
	for i := start; i < len(indexDefinition); i++ {
		switch indexDefinition[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end != -1 {
			break
		}
	}
	if end <= start {
		return nil, errors.New("cannot parse index columns")
	}
	parts := strings.Split(indexDefinition[start:end], ",")
	columns := make([]string, 0, len(parts))
	for _, part := range parts {
		column := strings.TrimSpace(part)
		if strings.ContainsAny(column, "()") || column == "" {
			return nil, errors.New("index contains expressions")
		}
		columns = append(columns, strings.TrimSpace(column))
	}
	return columns, nil
}
