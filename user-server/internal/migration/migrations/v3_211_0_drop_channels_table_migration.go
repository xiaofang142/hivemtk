package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const dropChannelsTableVersion = "v3.211.0"

type DropChannelsTableMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*DropChannelsTableMigration)(nil)

func NewDropChannelsTableMigration(db *gorm.DB) *DropChannelsTableMigration {
	return &DropChannelsTableMigration{db: db}
}

func (*DropChannelsTableMigration) Version() string { return dropChannelsTableVersion }

func (*DropChannelsTableMigration) Name() string {
	return "删除旧渠道品牌目录表并迁移残余数据"
}

func (*DropChannelsTableMigration) Description() string {
	return "回填 channel_accounts 残余 group_code 与租户启用配置到 channel_groups，删除 channels 表及 channel_accounts.channel_id 旧列"
}

func (m *DropChannelsTableMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("drop channels table migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	if err := m.db.WithContext(systemCtx).AutoMigrate(&model.ChannelGroup{}); err != nil {
		return fmt.Errorf("ensure channel_groups: %w", err)
	}
	return m.db.WithContext(systemCtx).Transaction(func(tx *gorm.DB) error {
		if err := seedInitialChannelGroups(tx); err != nil {
			return err
		}
		if err := backfillLegacyChannelAccounts(tx); err != nil {
			return err
		}
		if err := migrateLegacyChannelPresetStates(tx); err != nil {
			return err
		}
		if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent("channels") + " CASCADE").Error; err != nil {
			return fmt.Errorf("drop channels table: %w", err)
		}
		if err := tx.Exec("DROP SEQUENCE IF EXISTS channels_id_seq CASCADE").Error; err != nil {
			return fmt.Errorf("drop channels sequence: %w", err)
		}
		if tx.Migrator().HasTable("channel_migration_audits") {
			if err := tx.Exec(`DELETE FROM channel_migration_audits
				WHERE artifact_name = 'channels' OR artifact_name LIKE 'channels.%'
				   OR artifact_name LIKE 'channel_accounts.channel_id%'`).Error; err != nil {
				return fmt.Errorf("clean channel migration audits: %w", err)
			}
		}
		return nil
	})
}

func (*DropChannelsTableMigration) Down(context.Context) error { return nil }

func backfillLegacyChannelAccounts(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("channel_accounts") {
		return nil
	}
	hasChannelID := tx.Migrator().HasColumn("channel_accounts", "channel_id")
	if hasChannelID && tx.Migrator().HasTable("channels") && tx.Migrator().HasColumn("channels", "id") && tx.Migrator().HasColumn("channels", "code") {
		var channels []legacyChannelCodeRow
		if err := tx.Table("channels").Select("id, code").Order("id ASC").Scan(&channels).Error; err != nil {
			return fmt.Errorf("list legacy channels: %w", err)
		}
		channelCodes := make(map[uint]string, len(channels))
		for _, row := range channels {
			channelCodes[row.ID] = row.Code
		}
		var accounts []channelAccountGroupRow
		if err := tx.Table("channel_accounts").
			Select("id, tenant_id, channel_id").
			Where("group_code = '' OR group_code IS NULL").
			Order("id ASC").Scan(&accounts).Error; err != nil {
			return fmt.Errorf("list legacy channel accounts: %w", err)
		}
		for _, account := range accounts {
			groupCode := channelgroup.LegacyChannelGroupCode(channelCodes[account.ChannelID])
			if err := tx.Model(&model.ChannelAccount{}).
				Where("id = ? AND tenant_id = ? AND (group_code = '' OR group_code IS NULL)", account.ID, account.TenantID).
				Update("group_code", groupCode).Error; err != nil {
				return fmt.Errorf("backfill channel account %d group_code: %w", account.ID, err)
			}
		}
	}
	if err := tx.Exec(`UPDATE channel_accounts SET group_code = ? WHERE group_code = '' OR group_code IS NULL`, channelgroup.CodeCustom).Error; err != nil {
		return fmt.Errorf("default empty group_code: %w", err)
	}
	var rows []struct {
		ID        uint
		TenantID  uint
		GroupCode string
	}
	if err := tx.Table("channel_accounts").Select("id, tenant_id, group_code").Order("id ASC").Scan(&rows).Error; err != nil {
		return fmt.Errorf("list channel account group codes: %w", err)
	}
	for _, row := range rows {
		normalized, ok := channelgroup.ResolveLegacyChannelGroupCode(row.GroupCode)
		if !ok || normalized == row.GroupCode {
			continue
		}
		if err := tx.Model(&model.ChannelAccount{}).
			Where("id = ? AND tenant_id = ?", row.ID, row.TenantID).
			Update("group_code", normalized).Error; err != nil {
			return fmt.Errorf("normalize channel account %d group_code: %w", row.ID, err)
		}
	}
	if hasChannelID {
		if err := tx.Exec("ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id").Error; err != nil {
			return fmt.Errorf("drop channel_accounts.channel_id: %w", err)
		}
	}
	return nil
}

func migrateLegacyChannelPresetStates(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("system_config_kv") {
		return nil
	}
	type presetRow struct {
		TenantID uint
		Key      string
		Value    string
	}
	var rows []presetRow
	if err := tx.Table("system_config_kv").
		Select("tenant_id, key, value").
		Where("key LIKE ?", "channel_preset:%").
		Order("tenant_id ASC, key ASC").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("list legacy channel preset states: %w", err)
	}
	groupStates := make(map[string]bool)
	keys := make(map[string]bool)
	for _, row := range rows {
		code := strings.TrimSpace(strings.TrimPrefix(row.Key, "channel_preset:"))
		if code == "" {
			continue
		}
		groupCode, ok := channelgroup.ResolveLegacyChannelGroupCode(code)
		if !ok {
			groupCode = strings.ToLower(strings.TrimSpace(code))
		}
		groupKey := fmt.Sprintf("%d|%s", row.TenantID, groupCode)
		keys[groupKey] = true
		enabled := parseLegacyPresetEnabled(row.Value)
		if existing, seen := groupStates[groupKey]; !seen || enabled {
			groupStates[groupKey] = existing || enabled
		}
	}
	for groupKey := range keys {
		parts := strings.SplitN(groupKey, "|", 2)
		if len(parts) != 2 {
			continue
		}
		var tenantID uint
		if _, err := fmt.Sscanf(parts[0], "%d", &tenantID); err != nil || tenantID == 0 {
			continue
		}
		groupCode := parts[1]
		newKey := "channel_group_enabled:" + groupCode
		var existing int64
		if err := tx.Table("system_config_kv").
			Where("tenant_id = ? AND key = ?", tenantID, newKey).
			Count(&existing).Error; err != nil {
			return fmt.Errorf("check channel group state %s: %w", groupKey, err)
		}
		if existing > 0 {
			continue
		}
		value := "0"
		if groupStates[groupKey] {
			value = "1"
		}
		row := model.SystemConfigKV{TenantID: tenantID, Key: newKey, Value: value}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("migrate channel group state %s: %w", groupKey, err)
		}
	}
	if err := tx.Exec("DELETE FROM system_config_kv WHERE key LIKE ?", "channel_preset:%").Error; err != nil {
		return fmt.Errorf("delete legacy channel preset states: %w", err)
	}
	return nil
}

func parseLegacyPresetEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "1", "true":
		return true
	default:
		return false
	}
}
