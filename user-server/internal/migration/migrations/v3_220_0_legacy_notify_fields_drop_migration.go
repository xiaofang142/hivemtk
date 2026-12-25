package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const legacyNotifyFieldsDropVersion = "v3.220.0"

type LegacyNotifyFieldsDropMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LegacyNotifyFieldsDropMigration)(nil)

func NewLegacyNotifyFieldsDropMigration(db *gorm.DB) *LegacyNotifyFieldsDropMigration {
	return &LegacyNotifyFieldsDropMigration{db: db}
}

func (*LegacyNotifyFieldsDropMigration) Version() string { return legacyNotifyFieldsDropVersion }

func (*LegacyNotifyFieldsDropMigration) Name() string {
	return "删除员工通知旧品牌身份与发送绑定列"
}

func (*LegacyNotifyFieldsDropMigration) Description() string {
	return "将 system_users 旧品牌身份列与 employee_notify_preferences 旧品牌发送绑定列中尚未进入 JSONB 的值补回后删除旧列，并清理相关迁移审计记录"
}

var legacyNotifyIdentityColumns = []struct {
	code   string
	column string
}{
	{code: "wecom", column: "wecom_user_id"},
	{code: "feishu", column: "feishu_open_id"},
	{code: "telegram", column: "telegram_chat_id"},
}

var legacyNotifySenderColumns = []struct {
	code   string
	column string
}{
	{code: "wecom", column: "wecom_sender_id"},
	{code: "feishu", column: "feishu_sender_id"},
	{code: "telegram", column: "telegram_sender_id"},
}

func (m *LegacyNotifyFieldsDropMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("legacy notify fields drop migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasTable("system_users") {
			if err := tx.Exec("ALTER TABLE system_users ADD COLUMN IF NOT EXISTS notify_identities jsonb NOT NULL DEFAULT '{}'::jsonb").Error; err != nil {
				return fmt.Errorf("ensure system_users.notify_identities: %w", err)
			}
			for _, legacy := range legacyNotifyIdentityColumns {
				if err := backfillAndDropLegacyNotifyIdentityColumn(tx, legacy.code, legacy.column); err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable("employee_notify_preferences") {
			if err := tx.Exec("ALTER TABLE employee_notify_preferences ADD COLUMN IF NOT EXISTS sender_bindings jsonb NOT NULL DEFAULT '{}'::jsonb").Error; err != nil {
				return fmt.Errorf("ensure employee_notify_preferences.sender_bindings: %w", err)
			}
			for _, legacy := range legacyNotifySenderColumns {
				if err := backfillAndDropLegacyNotifySenderColumn(tx, legacy.code, legacy.column); err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable("channel_migration_audits") {
			if err := tx.Exec(`DELETE FROM channel_migration_audits
				WHERE artifact_name IN ('system_users.wecom_user_id', 'system_users.feishu_open_id', 'system_users.telegram_chat_id',
					'employee_notify_preferences.wecom_sender_id', 'employee_notify_preferences.feishu_sender_id', 'employee_notify_preferences.telegram_sender_id')
				   OR artifact_name LIKE 'system_users.wecom_user_id.%'
				   OR artifact_name LIKE 'system_users.feishu_open_id.%'
				   OR artifact_name LIKE 'system_users.telegram_chat_id.%'
				   OR artifact_name LIKE 'employee_notify_preferences.wecom_sender_id.%'
				   OR artifact_name LIKE 'employee_notify_preferences.feishu_sender_id.%'
				   OR artifact_name LIKE 'employee_notify_preferences.telegram_sender_id.%'`).Error; err != nil {
				return fmt.Errorf("clean legacy notify migration audits: %w", err)
			}
		}
		return nil
	})
}

func backfillAndDropLegacyNotifyIdentityColumn(tx *gorm.DB, code, column string) error {
	if !tx.Migrator().HasColumn("system_users", column) {
		return nil
	}
	statement := fmt.Sprintf(`UPDATE system_users
SET notify_identities = COALESCE(notify_identities, '{}'::jsonb) || jsonb_build_object(?::text, BTRIM(%s))
WHERE BTRIM(COALESCE(%s, '')) <> '' AND NOT jsonb_exists(COALESCE(notify_identities, '{}'::jsonb), ?::text)`,
		quoteIdent(column), quoteIdent(column))
	if err := tx.Exec(statement, code, code).Error; err != nil {
		return fmt.Errorf("backfill system_users.notify_identities.%s: %w", code, err)
	}
	if err := tx.Exec(fmt.Sprintf("ALTER TABLE system_users DROP COLUMN IF EXISTS %s", quoteIdent(column))).Error; err != nil {
		return fmt.Errorf("drop system_users.%s: %w", column, err)
	}
	return nil
}

func backfillAndDropLegacyNotifySenderColumn(tx *gorm.DB, code, column string) error {
	if !tx.Migrator().HasColumn("employee_notify_preferences", column) {
		return nil
	}
	statement := fmt.Sprintf(`UPDATE employee_notify_preferences
SET sender_bindings = COALESCE(sender_bindings, '{}'::jsonb) || jsonb_build_object(?::text, %s)
WHERE %s > 0 AND NOT jsonb_exists(COALESCE(sender_bindings, '{}'::jsonb), ?::text)`,
		quoteIdent(column), quoteIdent(column))
	if err := tx.Exec(statement, code, code).Error; err != nil {
		return fmt.Errorf("backfill employee_notify_preferences.sender_bindings.%s: %w", code, err)
	}
	if err := tx.Exec(fmt.Sprintf("ALTER TABLE employee_notify_preferences DROP COLUMN IF EXISTS %s", quoteIdent(column))).Error; err != nil {
		return fmt.Errorf("drop employee_notify_preferences.%s: %w", column, err)
	}
	return nil
}

func (*LegacyNotifyFieldsDropMigration) Down(context.Context) error { return nil }
