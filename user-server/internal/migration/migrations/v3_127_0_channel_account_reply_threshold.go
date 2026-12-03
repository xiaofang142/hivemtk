package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ChannelAccountReplyThresholdMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelAccountReplyThresholdMigration)(nil)

func NewChannelAccountReplyThresholdMigration(db *gorm.DB) *ChannelAccountReplyThresholdMigration {
	return &ChannelAccountReplyThresholdMigration{db: db}
}

func (*ChannelAccountReplyThresholdMigration) Version() string { return "v3.127.0" }

func (*ChannelAccountReplyThresholdMigration) Name() string {
	return "渠道账号回复消息阈值"
}

func (*ChannelAccountReplyThresholdMigration) Description() string {
	return "增加独立的群聊和单聊回复触发条数，默认各1条"
}

func (m *ChannelAccountReplyThresholdMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("channel account reply threshold migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("channel_accounts") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE channel_accounts
			ADD COLUMN IF NOT EXISTS group_reply_message_threshold integer NOT NULL DEFAULT 1,
			ADD COLUMN IF NOT EXISTS private_reply_message_threshold integer NOT NULL DEFAULT 1`).Error; err != nil {
			return err
		}
		for _, constraint := range []struct{ name, column string }{
			{"chk_ca_group_reply_threshold", "group_reply_message_threshold"},
			{"chk_ca_private_reply_threshold", "private_reply_message_threshold"},
		} {
			if !tx.Migrator().HasConstraint("channel_accounts", constraint.name) {
				if err := tx.Exec("ALTER TABLE channel_accounts ADD CONSTRAINT " + constraint.name + " CHECK (" + constraint.column + " BETWEEN 1 AND 10000)").Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (*ChannelAccountReplyThresholdMigration) Down(context.Context) error { return nil }
