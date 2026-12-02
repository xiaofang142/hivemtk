package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ChannelAccountPolicyMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelAccountPolicyMigration)(nil)

func NewChannelAccountPolicyMigration(db *gorm.DB) *ChannelAccountPolicyMigration {
	return &ChannelAccountPolicyMigration{db: db}
}

func (*ChannelAccountPolicyMigration) Version() string { return "v3.124.0" }

func (*ChannelAccountPolicyMigration) Name() string {
	return "渠道账号群聊与单聊智能体策略"
}

func (*ChannelAccountPolicyMigration) Description() string {
	return "账号增加独立的群聊/单聊回复与线索开关、线索新消息阈值，默认关闭且阈值为20/2"
}

func (m *ChannelAccountPolicyMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("channel account policy migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("channel_accounts") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE channel_accounts
			ADD COLUMN IF NOT EXISTS group_reply_enabled boolean NOT NULL DEFAULT false,
			ADD COLUMN IF NOT EXISTS group_lead_enabled boolean NOT NULL DEFAULT false,
			ADD COLUMN IF NOT EXISTS group_lead_message_threshold integer NOT NULL DEFAULT 20,
			ADD COLUMN IF NOT EXISTS private_reply_enabled boolean NOT NULL DEFAULT false,
			ADD COLUMN IF NOT EXISTS private_lead_enabled boolean NOT NULL DEFAULT false,
			ADD COLUMN IF NOT EXISTS private_lead_message_threshold integer NOT NULL DEFAULT 2`).Error; err != nil {
			return err
		}
		for _, constraint := range []struct{ name, column string }{
			{"chk_ca_group_lead_threshold", "group_lead_message_threshold"},
			{"chk_ca_private_lead_threshold", "private_lead_message_threshold"},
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

func (m *ChannelAccountPolicyMigration) Down(context.Context) error { return nil }
