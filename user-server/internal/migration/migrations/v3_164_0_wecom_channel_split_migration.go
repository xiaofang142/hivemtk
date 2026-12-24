package migrations

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type WeComChannelSplitMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*WeComChannelSplitMigration)(nil)

func NewWeComChannelSplitMigration(db *gorm.DB) *WeComChannelSplitMigration {
	return &WeComChannelSplitMigration{db: db}
}

func (*WeComChannelSplitMigration) Version() string { return "v3.164.0" }

func (*WeComChannelSplitMigration) Name() string {
	return "企微三渠道拆分"
}

func (*WeComChannelSplitMigration) Description() string {
	return "拆分企业微信自建应用、企业微信客服与 SageX 企业微信监听渠道，迁移监听账号并修复平台映射"
}

func (m *WeComChannelSplitMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("wecom channel split migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable(&model.Channel{}) || !db.Migrator().HasTable(&model.ChannelAccount{}) {
		return nil
	}
	var listenerCount int64
	if err := db.Model(&model.Channel{}).Where("code = ?", model.ChannelWeComListener).Count(&listenerCount).Error; err != nil {
		return fmt.Errorf("wecom channel split migration: query listener channel: %w", err)
	}
	if listenerCount == 0 {
		now := time.Now()
		if err := db.Exec(
			`INSERT INTO channels (tenant_id, name, code, type, enabled, created_at, updated_at)
			 VALUES (0, ?, ?, ?, true, ?, ?)`,
			"企业微信",
			model.ChannelWeComListener,
			"dm",
			now,
			now,
		).Error; err != nil {
			return fmt.Errorf("wecom channel split migration: create listener channel: %w", err)
		}
	}
	names := []struct {
		code string
		name string
	}{
		{model.ChannelWeCom, "企业微信自建应用"},
		{model.ChannelWeComCS, "企业微信客服"},
		{model.ChannelWeComListener, "企业微信"},
	}
	for _, item := range names {
		if err := db.Model(&model.Channel{}).Where("code = ?", item.code).Update("name", item.name).Error; err != nil {
			return fmt.Errorf("wecom channel split migration: rename %s: %w", item.code, err)
		}
	}
	if db.Migrator().HasColumn("channel_accounts", "channel_id") {
		if err := db.Exec(
			`UPDATE channel_accounts
			 SET channel_id = (SELECT id FROM channels WHERE code = ? LIMIT 1), updated_at = NOW()
			 WHERE channel_id = (SELECT id FROM channels WHERE code = ? LIMIT 1)
			   AND (remark LIKE ? OR identify_code = ?)`,
			model.ChannelWeComListener,
			model.ChannelWeCom,
			"%SageX 企业微信监听%",
			"cid_t18_wecom_hivemtk",
		).Error; err != nil {
			return fmt.Errorf("wecom channel split migration: move listener accounts: %w", err)
		}
	}
	if err := db.Exec(
		`UPDATE channel_accounts
		 SET group_code = ?, updated_at = NOW()
		 WHERE (remark LIKE ? OR identify_code = ?)
		   AND (group_code IS NULL OR group_code <> ?)`,
		"sagex",
		"%SageX 企业微信监听%",
		"cid_t18_wecom_hivemtk",
		"wecom_listener",
	).Error; err != nil {
		return fmt.Errorf("wecom channel split migration: move listener accounts: %w", err)
	}
	if db.Migrator().HasTable("platform_channel_accounts") {
		if db.Migrator().HasColumn("channel_accounts", "channel_id") && db.Migrator().HasColumn("platform_channel_accounts", "platform") {
			if err := db.Exec(
				`UPDATE platform_channel_accounts pca
				 SET channel_account_id = target.id
				 FROM channel_accounts moved,
				      channels listener_channel,
				      channel_accounts target,
				      channels old_channel
				 WHERE pca.platform = 'wecom'
				   AND moved.id = pca.channel_account_id
				   AND listener_channel.id = moved.channel_id
				   AND listener_channel.code = ?
				   AND target.tenant_id = pca.tenant_id
				   AND old_channel.id = target.channel_id
				   AND old_channel.code = ?
				   AND target.remark LIKE 'wecom_accounts.id=' || pca.platform_account_id::text || ';%'`,
				model.ChannelWeComListener,
				model.ChannelWeCom,
			).Error; err != nil {
				return fmt.Errorf("wecom channel split migration: repair platform mappings: %w", err)
			}
		} else {
			if err := db.Exec(
				`UPDATE platform_channel_accounts pca
				 SET channel_account_id = target.id
				 FROM channel_accounts moved,
				      channel_accounts target
				 WHERE pca.group_code = 'wecom'
				   AND moved.id = pca.channel_account_id
				   AND moved.group_code IN ('sagex', 'wecom_listener')
				   AND target.tenant_id = pca.tenant_id
				   AND target.group_code = 'wecom'
				   AND target.remark LIKE 'wecom_accounts.id=' || pca.platform_account_id::text || ';%'`).Error; err != nil {
				return fmt.Errorf("wecom channel split migration: repair platform mappings: %w", err)
			}
		}
	}
	return nil
}

func (*WeComChannelSplitMigration) Down(context.Context) error { return nil }
