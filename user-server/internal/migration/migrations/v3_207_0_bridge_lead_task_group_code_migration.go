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

type BridgeLeadTaskGroupCodeMigration struct {
	db *gorm.DB
}

func NewBridgeLeadTaskGroupCodeMigration(db *gorm.DB) *BridgeLeadTaskGroupCodeMigration {
	return &BridgeLeadTaskGroupCodeMigration{db: db}
}

var _ migration.Migration = (*BridgeLeadTaskGroupCodeMigration)(nil)

func (*BridgeLeadTaskGroupCodeMigration) Version() string { return "v3.207.0" }

func (*BridgeLeadTaskGroupCodeMigration) Name() string {
	return "桥接线索任务分组列"
}

func (*BridgeLeadTaskGroupCodeMigration) Description() string {
	return "为桥接线索任务表增加 group_code 并按旧 channel 列回填后移除旧列"
}

func (m *BridgeLeadTaskGroupCodeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("bridge lead task group code migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if !tx.Migrator().HasTable("bridge_lead_tasks") {
			return nil
		}
		if err := tx.Exec("ALTER TABLE bridge_lead_tasks ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''").Error; err != nil {
			return fmt.Errorf("add bridge_lead_tasks.group_code: %w", err)
		}
		if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_bridge_lead_tasks_group_code ON bridge_lead_tasks (group_code)").Error; err != nil {
			return fmt.Errorf("index bridge_lead_tasks.group_code: %w", err)
		}
		if tx.Migrator().HasColumn("bridge_lead_tasks", "channel") {
			var legacyCodes []string
			if err := tx.Table("bridge_lead_tasks").
				Where("COALESCE(channel, '') <> ''").
				Distinct().Pluck("channel", &legacyCodes).Error; err != nil {
				return fmt.Errorf("read bridge_lead_tasks.channel: %w", err)
			}
			for _, legacyCode := range legacyCodes {
				groupCode := channelgroup.LegacyChannelGroupCode(legacyCode)
				if err := tx.Table("bridge_lead_tasks").
					Where("group_code = '' AND channel = ?", legacyCode).
					Update("group_code", groupCode).Error; err != nil {
					return fmt.Errorf("backfill bridge_lead_tasks group_code: %w", err)
				}
			}
			if err := tx.Exec("ALTER TABLE bridge_lead_tasks DROP COLUMN IF EXISTS channel").Error; err != nil {
				return fmt.Errorf("drop bridge_lead_tasks.channel: %w", err)
			}
		}
		return nil
	})
}

func (*BridgeLeadTaskGroupCodeMigration) Down(context.Context) error { return nil }
