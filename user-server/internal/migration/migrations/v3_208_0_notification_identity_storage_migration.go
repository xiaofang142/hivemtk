package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type NotificationIdentityStorageMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*NotificationIdentityStorageMigration)(nil)

func NewNotificationIdentityStorageMigration(db *gorm.DB) *NotificationIdentityStorageMigration {
	return &NotificationIdentityStorageMigration{db: db}
}

func (*NotificationIdentityStorageMigration) Version() string { return "v3.208.0" }

func (*NotificationIdentityStorageMigration) Name() string {
	return "通知身份与发送绑定通用存储"
}

func (*NotificationIdentityStorageMigration) Description() string {
	return "为 system_users.notify_identities 与 employee_notify_preferences.sender_bindings 增加 JSONB 列并回填旧品牌列数据"
}

func (m *NotificationIdentityStorageMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("notification identity storage migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasTable("system_users") {
			if err := tx.Exec("ALTER TABLE system_users ADD COLUMN IF NOT EXISTS notify_identities jsonb NOT NULL DEFAULT '{}'::jsonb").Error; err != nil {
				return fmt.Errorf("add system_users.notify_identities: %w", err)
			}
			for _, legacy := range []struct {
				code   string
				column string
			}{
				{code: "wecom", column: "wecom_user_id"},
				{code: "feishu", column: "feishu_open_id"},
				{code: "telegram", column: "telegram_chat_id"},
			} {
				if !tx.Migrator().HasColumn("system_users", legacy.column) {
					continue
				}
				statement := fmt.Sprintf(`UPDATE system_users
SET notify_identities = COALESCE(notify_identities, '{}'::jsonb) || jsonb_build_object(?::text, BTRIM(%s))
WHERE BTRIM(COALESCE(%s, '')) <> '' AND NOT jsonb_exists(COALESCE(notify_identities, '{}'::jsonb), ?::text)`,
					quoteIdent(legacy.column), quoteIdent(legacy.column))
				if err := tx.Exec(statement, legacy.code, legacy.code).Error; err != nil {
					return fmt.Errorf("backfill system_users.notify_identities.%s: %w", legacy.code, err)
				}
			}
		}
		if tx.Migrator().HasTable("channel_groups") {
			for _, seed := range channelgroup.InitialSeeds() {
				notifyCapabilities := map[string]any{}
				for key, value := range seed.Capabilities {
					if !strings.HasPrefix(key, "notify_") {
						continue
					}
					notifyCapabilities[key] = value
				}
				if len(notifyCapabilities) == 0 {
					continue
				}
				encoded, err := json.Marshal(notifyCapabilities)
				if err != nil {
					return fmt.Errorf("encode notify capabilities for %s: %w", seed.Code, err)
				}
				if err := tx.Exec("UPDATE channel_groups SET capabilities = COALESCE(capabilities, '{}'::jsonb) || ?::jsonb, updated_at = now() WHERE code = ?", string(encoded), seed.Code).Error; err != nil {
					return fmt.Errorf("merge notify capabilities for %s: %w", seed.Code, err)
				}
			}
		}
		if tx.Migrator().HasTable("employee_notify_preferences") {
			if err := tx.Exec("ALTER TABLE employee_notify_preferences ADD COLUMN IF NOT EXISTS sender_bindings jsonb NOT NULL DEFAULT '{}'::jsonb").Error; err != nil {
				return fmt.Errorf("add employee_notify_preferences.sender_bindings: %w", err)
			}
			for _, legacy := range []struct {
				code   string
				column string
			}{
				{code: "wecom", column: "wecom_sender_id"},
				{code: "feishu", column: "feishu_sender_id"},
				{code: "telegram", column: "telegram_sender_id"},
			} {
				if !tx.Migrator().HasColumn("employee_notify_preferences", legacy.column) {
					continue
				}
				statement := fmt.Sprintf(`UPDATE employee_notify_preferences
SET sender_bindings = COALESCE(sender_bindings, '{}'::jsonb) || jsonb_build_object(?::text, %s)
WHERE %s > 0 AND NOT jsonb_exists(COALESCE(sender_bindings, '{}'::jsonb), ?::text)`,
					quoteIdent(legacy.column), quoteIdent(legacy.column))
				if err := tx.Exec(statement, legacy.code, legacy.code).Error; err != nil {
					return fmt.Errorf("backfill employee_notify_preferences.sender_bindings.%s: %w", legacy.code, err)
				}
			}
		}
		return nil
	})
}

func (*NotificationIdentityStorageMigration) Down(context.Context) error { return nil }
