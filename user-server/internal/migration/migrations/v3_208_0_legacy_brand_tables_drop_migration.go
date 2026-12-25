package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const legacyBrandTablesDropVersion = "v3.208.0"

type LegacyBrandTablesDropMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LegacyBrandTablesDropMigration)(nil)

func NewLegacyBrandTablesDropMigration(db *gorm.DB) *LegacyBrandTablesDropMigration {
	return &LegacyBrandTablesDropMigration{db: db}
}

func (*LegacyBrandTablesDropMigration) Version() string { return legacyBrandTablesDropVersion }

func (*LegacyBrandTablesDropMigration) Name() string { return "删除遗留品牌/旧批量模块表" }

func (*LegacyBrandTablesDropMigration) Description() string {
	return "幂等删除旧社群与旧 WhatsApp 批量模块遗留表、相关索引与历史渠道枚举类型，并清理迁移审计遗留记录"
}

var legacyBrandTablesDropTargets = []string{
	"community_groups",
	"community_members",
	"community_messages",
	"whatsapp_accounts",
	"whatsapp_sessions",
	"whatsapp_drafts",
	"whatsapp_jobs",
	"whatsapp_job_details",
	"whatsapp_message_templates",
	"whatsapp_message_queues",
	"whatsapp_message_queue",
	"whatsapp_queue_statuses",
	"whatsapp_group_messages",
	"whatsapp_messages",
	"wechat_messages",
	"feishu_customers",
	"feishu_messages",
	"wecom_customers",
	"wecom_groups",
	"wecom_messages",
	"wecom_tags",
	"wecom_group_members",
}

func (m *LegacyBrandTablesDropMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("legacy brand tables drop migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, table := range legacyBrandTablesDropTargets {
			if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(table) + " CASCADE").Error; err != nil {
				return fmt.Errorf("drop legacy table %s: %w", table, err)
			}
		}
		for _, enumName := range channelLegacyEnumTypes {
			if err := tx.Exec("DROP TYPE IF EXISTS " + quoteIdent(enumName)).Error; err != nil {
				return fmt.Errorf("drop legacy enum type %s: %w", enumName, err)
			}
		}
		if tx.Migrator().HasTable("channel_migration_audits") {
			if err := tx.Exec("DELETE FROM channel_migration_audits WHERE artifact_name IN ?",
				legacyBrandTablesDropTargets).Error; err != nil {
				return fmt.Errorf("purge legacy migration audit rows: %w", err)
			}
		}
		return nil
	})
}

func (*LegacyBrandTablesDropMigration) Down(context.Context) error { return nil }
