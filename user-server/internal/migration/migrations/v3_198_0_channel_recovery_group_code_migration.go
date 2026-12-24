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

type ChannelRecoveryGroupCodeMigration struct {
	db *gorm.DB
}

func NewChannelRecoveryGroupCodeMigration(db *gorm.DB) *ChannelRecoveryGroupCodeMigration {
	return &ChannelRecoveryGroupCodeMigration{db: db}
}

var _ migration.Migration = (*ChannelRecoveryGroupCodeMigration)(nil)

func (*ChannelRecoveryGroupCodeMigration) Version() string { return "v3.198.0" }

func (*ChannelRecoveryGroupCodeMigration) Name() string { return "恢复与会话链路分组列" }

func (*ChannelRecoveryGroupCodeMigration) Description() string {
	return "为恢复、会话、处置、墓碑与消息追踪表增加分组编码列并按旧品牌列回填"
}

type channelRecoveryGroupTarget struct {
	table        string
	legacyColumn string
}

var channelRecoveryGroupTargets = []channelRecoveryGroupTarget{
	{"ai_reply_recovery", "platform"},
	{"reply_message_scopes", "platform"},
	{"conversation_memberships", "platform"},
	{"conversation_message_dispositions", "platform"},
	{"message_tombstones", "platform"},
	{"message_trace", "channel"},
}

func (m *ChannelRecoveryGroupCodeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel recovery group code migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		for _, target := range channelRecoveryGroupTargets {
			if !tx.Migrator().HasTable(target.table) {
				continue
			}
			if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''", target.table)).Error; err != nil {
				return err
			}
			if err := tx.Exec(fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_%s_group_code ON %s (group_code)", target.table, target.table)).Error; err != nil {
				return err
			}
			if !tx.Migrator().HasColumn(target.table, target.legacyColumn) {
				continue
			}
			var legacyCodes []string
			if err := tx.Table(target.table).
				Where("group_code = '' AND "+target.legacyColumn+" IS NOT NULL AND "+target.legacyColumn+" <> ''").
				Distinct(target.legacyColumn).Pluck(target.legacyColumn, &legacyCodes).Error; err != nil {
				return err
			}
			for _, legacyCode := range legacyCodes {
				if err := tx.Table(target.table).
					Where("group_code = '' AND "+target.legacyColumn+" = ?", legacyCode).
					Update("group_code", channelgroup.LegacyChannelGroupCode(legacyCode)).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (*ChannelRecoveryGroupCodeMigration) Down(context.Context) error { return nil }
