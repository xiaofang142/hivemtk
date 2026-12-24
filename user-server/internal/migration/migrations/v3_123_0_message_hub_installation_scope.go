package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const messageHubClientSeqInstallationUniqueIndex = "uk_mh_client_seq"

type MessageHubInstallationScopeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*MessageHubInstallationScopeMigration)(nil)

func NewMessageHubInstallationScopeMigration(db *gorm.DB) *MessageHubInstallationScopeMigration {
	return &MessageHubInstallationScopeMigration{db: db}
}

func (*MessageHubInstallationScopeMigration) Version() string { return "v3.123.0" }

func (*MessageHubInstallationScopeMigration) Name() string {
	return "消息序号按安装实例隔离"
}

func (*MessageHubInstallationScopeMigration) Description() string {
	return "message_hub 增加 installation_id，并将 client_seq 唯一键扩展为安装实例范围；空值保留旧唯一语义"
}

func (m *MessageHubInstallationScopeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message hub installation scope migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("message_hub") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS installation_id varchar(100)`).Error; err != nil {
			return fmt.Errorf("add message_hub.installation_id: %w", err)
		}
		if err := tx.Exec("DROP INDEX IF EXISTS " + messageHubClientSeqInstallationUniqueIndex).Error; err != nil {
			return fmt.Errorf("drop legacy client_seq unique index: %w", err)
		}
		if err := tx.Exec(`
			CREATE UNIQUE INDEX ` + messageHubClientSeqInstallationUniqueIndex + `
			ON message_hub (tenant_id, group_code, account_id,
			                COALESCE(NULLIF(conversation_key, ''), conversation_id),
			                COALESCE(NULLIF(installation_id, ''), ''), client_seq)
			WHERE client_seq IS NOT NULL AND deleted_at IS NULL
		`).Error; err != nil {
			return fmt.Errorf("create installation-scoped client_seq unique index: %w", err)
		}
		return nil
	})
}

func (m *MessageHubInstallationScopeMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message hub installation scope migration: db is nil")
	}
	return nil
}
