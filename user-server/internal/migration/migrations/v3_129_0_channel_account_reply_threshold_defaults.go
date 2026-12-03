package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ChannelAccountReplyThresholdDefaultsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelAccountReplyThresholdDefaultsMigration)(nil)

func NewChannelAccountReplyThresholdDefaultsMigration(db *gorm.DB) *ChannelAccountReplyThresholdDefaultsMigration {
	return &ChannelAccountReplyThresholdDefaultsMigration{db: db}
}

func (*ChannelAccountReplyThresholdDefaultsMigration) Version() string { return "v3.129.0" }

func (*ChannelAccountReplyThresholdDefaultsMigration) Name() string {
	return "渠道账号回复条数默认值"
}

func (*ChannelAccountReplyThresholdDefaultsMigration) Description() string {
	return "群聊回复条数默认 20、单聊回复条数默认 2，并回填仍为旧默认 1 的存量行"
}

func (m *ChannelAccountReplyThresholdDefaultsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("channel account reply threshold defaults migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("channel_accounts") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE channel_accounts
			ALTER COLUMN group_reply_message_threshold SET DEFAULT 20,
			ALTER COLUMN private_reply_message_threshold SET DEFAULT 2`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE channel_accounts SET group_reply_message_threshold = 20 WHERE group_reply_message_threshold = 1`).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE channel_accounts SET private_reply_message_threshold = 2 WHERE private_reply_message_threshold = 1`).Error
	})
}

func (*ChannelAccountReplyThresholdDefaultsMigration) Down(context.Context) error { return nil }
