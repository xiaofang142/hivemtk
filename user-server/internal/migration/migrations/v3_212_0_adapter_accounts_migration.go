package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const adapterAccountsMigrationVersion = "v3.212.0"

type AdapterAccountsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*AdapterAccountsMigration)(nil)

func NewAdapterAccountsMigration(db *gorm.DB) *AdapterAccountsMigration {
	return &AdapterAccountsMigration{db: db}
}

func (*AdapterAccountsMigration) Version() string { return adapterAccountsMigrationVersion }

func (*AdapterAccountsMigration) Name() string {
	return "品牌账号表收敛为通用适配器账号"
}

func (*AdapterAccountsMigration) Description() string {
	return "将十二张品牌账号表与企微账号健康表回填到通用 adapter_accounts/adapter_account_health 并删除旧表"
}

type legacyAdapterAccountTable struct {
	table       string
	groupCode   string
	nameColumns []string
	textStatus  bool
}

var legacyAdapterAccountTables = []legacyAdapterAccountTable{
	{table: "wecom_accounts", groupCode: "wecom", nameColumns: []string{"corp_id", "account_name"}},
	{table: "feishu_accounts", groupCode: "feishu", nameColumns: []string{"account_name"}},
	{table: "telegram_accounts", groupCode: "telegram", nameColumns: []string{"account_name"}},
	{table: "whatsapp_cloud_accounts", groupCode: "whatsapp", nameColumns: []string{"account_name"}},
	{table: "dingtalk_app_accounts", groupCode: "dingtalk", nameColumns: []string{"account_name"}},
	{table: "qq_accounts", groupCode: "sagex", nameColumns: []string{"account_name"}},
	{table: "wechat_accounts", groupCode: "wechat_official", nameColumns: []string{"app_id", "account_name"}, textStatus: true},
	{table: "slack_accounts", groupCode: "slack", nameColumns: []string{"account_name"}},
	{table: "onebot_accounts", groupCode: "onebot", nameColumns: []string{"account_name", "self_id"}},
	{table: "wecombot_accounts", groupCode: "wecombot", nameColumns: []string{"account_name"}},
	{table: "wecom_cs_accounts", groupCode: "wecomcs", nameColumns: []string{"account_name", "corp_id"}},
	{table: "custom_accounts", groupCode: "custom", nameColumns: []string{"account_name"}},
}

func (m *AdapterAccountsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("adapter accounts migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.AdapterAccount{}); err != nil {
			return fmt.Errorf("ensure adapter_accounts table: %w", err)
		}
		for _, spec := range legacyAdapterAccountTables {
			if err := migrateLegacyAdapterAccountTable(tx, spec); err != nil {
				return err
			}
		}
		if err := migrateLegacyAdapterAccountHealth(tx); err != nil {
			return err
		}
		if err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uniq_adapter_accounts_wechat_app_id
			ON adapter_accounts (tenant_id, (config ->> 'app_id'))
			WHERE group_code = 'wechat_official' AND COALESCE(config ->> 'app_id', '') <> ''`).Error; err != nil {
			return fmt.Errorf("create adapter account wechat app_id index: %w", err)
		}
		return nil
	})
}

func (*AdapterAccountsMigration) Down(context.Context) error { return nil }

func adapterTableColumns(tx *gorm.DB, table string) (map[string]string, error) {
	var rows []struct {
		ColumnName string
		DataType   string
	}
	if err := tx.Raw(`SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ?`, table).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read columns of %s: %w", table, err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ColumnName] = row.DataType
	}
	return out, nil
}

func adapterColumnExpr(columns map[string]string, column, fallback string) string {
	if _, ok := columns[column]; !ok {
		return fallback
	}
	return quoteIdent(column)
}

func adapterTextColumnExpr(columns map[string]string, column, fallback string) string {
	if _, ok := columns[column]; !ok {
		return fallback
	}
	return "COALESCE(" + quoteIdent(column) + "::text, " + fallback + ")"
}

func adapterBoolColumnExpr(columns map[string]string, column string) string {
	if _, ok := columns[column]; !ok {
		return "false"
	}
	return "COALESCE(" + quoteIdent(column) + ", false)"
}

func adapterTimeColumnExpr(columns map[string]string, column string) string {
	dataType, ok := columns[column]
	if !ok {
		return "NULL"
	}
	switch dataType {
	case "timestamp with time zone", "timestamp without time zone", "date":
		return quoteIdent(column) + "::timestamptz"
	default:
		return "NULL"
	}
}

func adapterNameExpr(columns map[string]string, spec legacyAdapterAccountTable) string {
	parts := make([]string, 0, len(spec.nameColumns)+1)
	for _, column := range spec.nameColumns {
		if _, ok := columns[column]; !ok {
			continue
		}
		parts = append(parts, "NULLIF(TRIM("+quoteIdent(column)+"::text), '')")
	}
	parts = append(parts, "'"+spec.groupCode+" ' || "+quoteIdent("id")+"::text")
	return "COALESCE(" + strings.Join(parts, ", ") + ")"
}

func adapterStatusExpr(columns map[string]string, spec legacyAdapterAccountTable) string {
	if _, ok := columns["status"]; !ok {
		return "1"
	}
	if spec.textStatus {
		return "CASE WHEN LOWER(COALESCE(" + quoteIdent("status") + "::text, '')) = 'active' THEN 1 ELSE 0 END"
	}
	return "COALESCE((" + quoteIdent("status") + "::text)::int, 1)"
}

func ensureNoLegacyAdapterAccountConflict(tx *gorm.DB, spec legacyAdapterAccountTable, columns map[string]string) error {
	idColumn := "0"
	if _, ok := columns["id"]; ok {
		idColumn = "legacy." + quoteIdent("id")
	}
	var count int64
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s legacy
		JOIN adapter_accounts target ON target.group_code = ? AND target.id = %s`,
		quoteIdent(spec.table), idColumn)
	if err := tx.Raw(query, spec.groupCode).Scan(&count).Error; err != nil {
		return fmt.Errorf("check legacy adapter account conflicts for %s: %w", spec.table, err)
	}
	if count > 0 {
		return fmt.Errorf("legacy adapter account table %s has %d rows conflicting with adapter_accounts on (group_code, id)", spec.table, count)
	}
	return nil
}

func migrateLegacyAdapterAccountTable(tx *gorm.DB, spec legacyAdapterAccountTable) error {
	if !tx.Migrator().HasTable(spec.table) {
		return nil
	}
	columns, err := adapterTableColumns(tx, spec.table)
	if err != nil {
		return err
	}
	configExpr := "(to_jsonb(t) - 'id' - 'tenant_id')"
	if spec.textStatus {
		configExpr = "jsonb_build_object('lifecycle_status', CASE WHEN LOWER(COALESCE(t.status::text, '')) = 'active' THEN 'active' ELSE 'inactive' END) || " + configExpr
	}
	if spec.table == "wechat_accounts" || spec.table == "dingtalk_app_accounts" {
		if _, hasAgentID := columns["agent_id"]; hasAgentID {
			configExpr = "jsonb_build_object('agent_key', t.agent_id) || " + configExpr
		}
	}
	if spec.table == "wecom_cs_accounts" {
		if _, hasNew := columns["open_kfid"]; !hasNew {
			if _, hasOld := columns["open_kf_id"]; hasOld {
				configExpr = "jsonb_build_object('open_kfid', t.open_kf_id) || " + configExpr
			}
		}
	}
	cursorUpdatedExpr := adapterTimeColumnExpr(columns, "cursor_updated_at")
	if _, ok := columns["cursor_updated_at"]; !ok {
		cursorUpdatedExpr = adapterTimeColumnExpr(columns, "cursor_updated")
	}
	exprs := []string{
		quoteIdent("group_code"),
		quoteIdent("id"),
		quoteIdent("tenant_id"),
		quoteIdent("owner_user_id"),
		quoteIdent("account_name"),
		quoteIdent("status"),
		quoteIdent("webhook_enabled"),
		quoteIdent("ai_agent_enabled"),
		quoteIdent("access_token"),
		quoteIdent("token_expires"),
		quoteIdent("login_state"),
		quoteIdent("risk_level"),
		quoteIdent("daily_msg_quota"),
		quoteIdent("daily_msg_used"),
		quoteIdent("quota_reset_at"),
		quoteIdent("weight"),
		quoteIdent("last_sync_at"),
		quoteIdent("last_active_at"),
		quoteIdent("last_error_at"),
		quoteIdent("last_error_msg"),
		quoteIdent("total_sent"),
		quoteIdent("total_received"),
		quoteIdent("error_count"),
		quoteIdent("polling_owner"),
		quoteIdent("polling_heartbeat_at"),
		quoteIdent("sync_cursor"),
		quoteIdent("cursor_updated_at"),
		quoteIdent("last_online_at"),
		quoteIdent("config"),
		quoteIdent("created_at"),
		quoteIdent("updated_at"),
	}
	selects := []string{
		quoteChannelSQLString(spec.groupCode),
		adapterColumnExpr(columns, "id", "0"),
		"COALESCE(" + adapterColumnExpr(columns, "tenant_id", "1") + "::bigint, 1)",
		"COALESCE(" + adapterColumnExpr(columns, "owner_user_id", "0") + "::bigint, 0)",
		adapterNameExpr(columns, spec),
		adapterStatusExpr(columns, spec),
		adapterBoolColumnExpr(columns, "webhook_enabled"),
		adapterBoolColumnExpr(columns, "ai_agent_enabled"),
		"COALESCE(" + adapterTextColumnExpr(columns, "access_token", "''") + ", '')",
		adapterTimeColumnExpr(columns, "token_expires"),
		adapterTextColumnExpr(columns, "login_state", "'offline'"),
		adapterTextColumnExpr(columns, "risk_level", "'normal'"),
		"COALESCE((" + adapterColumnExpr(columns, "daily_msg_quota", "500") + "::text)::int, 500)",
		"COALESCE((" + adapterColumnExpr(columns, "daily_msg_used", "0") + "::text)::int, 0)",
		adapterTimeColumnExpr(columns, "quota_reset_at"),
		"COALESCE((" + adapterColumnExpr(columns, "weight", "100") + "::text)::int, 100)",
		adapterTimeColumnExpr(columns, "last_sync_at"),
		adapterTimeColumnExpr(columns, "last_active_at"),
		adapterTimeColumnExpr(columns, "last_error_at"),
		adapterTextColumnExpr(columns, "last_error_msg", "''"),
		"COALESCE((" + adapterColumnExpr(columns, "total_sent", "0") + "::text)::bigint, 0)",
		"COALESCE((" + adapterColumnExpr(columns, "total_received", "0") + "::text)::bigint, 0)",
		"COALESCE((" + adapterColumnExpr(columns, "error_count", "0") + "::text)::int, 0)",
		adapterTextColumnExpr(columns, "polling_owner", "''"),
		adapterTimeColumnExpr(columns, "polling_heartbeat_at"),
		adapterTextColumnExpr(columns, "sync_cursor", "''"),
		cursorUpdatedExpr,
		adapterTimeColumnExpr(columns, "last_online_at"),
		"COALESCE(" + configExpr + ", '{}'::jsonb)",
		adapterTimeColumnExpr(columns, "created_at") + " AT TIME ZONE 'UTC'",
		adapterTimeColumnExpr(columns, "updated_at") + " AT TIME ZONE 'UTC'",
	}
	selects[len(selects)-2] = "COALESCE(" + adapterTimeColumnExpr(columns, "created_at") + ", now())"
	selects[len(selects)-1] = "COALESCE(" + adapterTimeColumnExpr(columns, "updated_at") + ", now())"
	if err := ensureNoLegacyAdapterAccountConflict(tx, spec, columns); err != nil {
		return err
	}
	statement := fmt.Sprintf(`INSERT INTO adapter_accounts (%s)
SELECT %s FROM %s AS t`,
		strings.Join(exprs, ", "), strings.Join(selects, ", "), quoteIdent(spec.table))
	if err := tx.Exec(statement).Error; err != nil {
		return fmt.Errorf("copy legacy adapter account table %s: %w", spec.table, err)
	}
	if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(spec.table) + " CASCADE").Error; err != nil {
		return fmt.Errorf("drop legacy adapter account table %s: %w", spec.table, err)
	}
	return nil
}

func ensureNoLegacyAdapterAccountHealthConflict(tx *gorm.DB, columns map[string]string) error {
	idColumn := "0"
	if _, ok := columns["id"]; ok {
		idColumn = "legacy." + quoteIdent("id")
	}
	var count int64
	query := fmt.Sprintf(`SELECT COUNT(*) FROM wecom_account_health legacy
		JOIN adapter_account_health target ON target.id = %s`, idColumn)
	if err := tx.Raw(query).Scan(&count).Error; err != nil {
		return fmt.Errorf("check legacy account health conflicts: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("legacy account health table wecom_account_health has %d rows conflicting with adapter_account_health on id", count)
	}
	return nil
}

func migrateLegacyAdapterAccountHealth(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.AdapterAccountHealth{}); err != nil {
		return fmt.Errorf("ensure adapter_account_health table: %w", err)
	}
	if !tx.Migrator().HasTable("wecom_account_health") {
		return nil
	}
	columns, err := adapterTableColumns(tx, "wecom_account_health")
	if err != nil {
		return err
	}
	if err := ensureNoLegacyAdapterAccountHealthConflict(tx, columns); err != nil {
		return err
	}
	statement := fmt.Sprintf(`INSERT INTO adapter_account_health (
		id, tenant_id, account_id, group_code, health_score, risk_level, login_state,
		quota_used, quota_total, quota_usage_rate, success_rate, error_count, last_error,
		metrics, reported_at, created_at
	)
	SELECT
		%s, %s, %s,
		%s,
		%s, %s, %s,
		%s, %s, %s, %s, %s, %s,
		%s, %s, %s
	FROM wecom_account_health`,
		adapterColumnExpr(columns, "id", "nextval('adapter_account_health_id_seq')"),
		adapterColumnExpr(columns, "tenant_id", "1"),
		adapterColumnExpr(columns, "account_id", "0"),
		adapterTextColumnExpr(columns, "platform", "'wecom'"),
		adapterColumnExpr(columns, "health_score", "0"),
		adapterColumnExpr(columns, "risk_level", "'normal'"),
		adapterColumnExpr(columns, "login_state", "''"),
		adapterColumnExpr(columns, "quota_used", "0"),
		adapterColumnExpr(columns, "quota_total", "0"),
		adapterColumnExpr(columns, "quota_usage_rate", "0"),
		adapterColumnExpr(columns, "success_rate", "100"),
		adapterColumnExpr(columns, "error_count", "0"),
		adapterColumnExpr(columns, "last_error", "''"),
		adapterColumnExpr(columns, "metrics", "'{}'::jsonb"),
		adapterColumnExpr(columns, "reported_at", "now()"),
		adapterColumnExpr(columns, "created_at", "now()"),
	)
	if err := tx.Exec(statement).Error; err != nil {
		return fmt.Errorf("copy legacy adapter account health: %w", err)
	}
	if err := tx.Exec("SELECT setval(pg_get_serial_sequence('adapter_account_health', 'id'), GREATEST(COALESCE((SELECT MAX(id) FROM adapter_account_health), 0), 1), true)").Error; err != nil {
		return fmt.Errorf("reset adapter_account_health sequence: %w", err)
	}
	if err := tx.Exec("DROP TABLE IF EXISTS wecom_account_health CASCADE").Error; err != nil {
		return fmt.Errorf("drop legacy account health table: %w", err)
	}
	return nil
}
