package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ChannelGroupArchitectureMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelGroupArchitectureMigration)(nil)

func NewChannelGroupArchitectureMigration(db *gorm.DB) *ChannelGroupArchitectureMigration {
	return &ChannelGroupArchitectureMigration{db: db}
}

func (*ChannelGroupArchitectureMigration) Version() string { return "v3.196.0" }

func (*ChannelGroupArchitectureMigration) Name() string {
	return "渠道分组架构基础设施"
}

func (*ChannelGroupArchitectureMigration) Description() string {
	return "建立 channel_groups 分组表与初始能力种子，channel_accounts 增加 group_code 并按旧渠道映射回填"
}

func (m *ChannelGroupArchitectureMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel group architecture migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	if err := m.db.WithContext(systemCtx).AutoMigrate(&model.ChannelGroup{}); err != nil {
		return fmt.Errorf("create channel_groups: %w", err)
	}
	return m.db.WithContext(systemCtx).Transaction(func(tx *gorm.DB) error {
		if err := ensureGlobalChannelGroupCatalog(tx); err != nil {
			return err
		}
		if err := seedInitialChannelGroups(tx); err != nil {
			return err
		}
		if !tx.Migrator().HasTable("channel_accounts") {
			return nil
		}
		if err := tx.Exec(`ALTER TABLE channel_accounts
			ADD COLUMN IF NOT EXISTS group_code varchar(64) NOT NULL DEFAULT ''`).Error; err != nil {
			return fmt.Errorf("add channel_accounts group_code: %w", err)
		}
		if tx.Migrator().HasColumn("channel_accounts", "channel_id") {
			if err := tx.Exec(`ALTER TABLE channel_accounts
				ALTER COLUMN channel_id DROP NOT NULL,
				ALTER COLUMN channel_id SET DEFAULT 0`).Error; err != nil {
				return fmt.Errorf("relax channel_accounts channel_id: %w", err)
			}
		}
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_channel_accounts_group_code ON channel_accounts (group_code)`).Error; err != nil {
			return fmt.Errorf("create channel_accounts group_code index: %w", err)
		}
		return backfillChannelAccountGroupCodes(tx)
	})
}

func seedInitialChannelGroups(tx *gorm.DB) error {
	seeds := channelgroup.InitialSeeds()
	rows := make([]model.ChannelGroup, 0, len(seeds))
	for _, seed := range seeds {
		rows = append(rows, model.ChannelGroup{
			TenantID:     0,
			Code:         seed.Code,
			Name:         seed.Name,
			Direction:    seed.Direction,
			OutboundPath: seed.OutboundPath,
			MineMode:     seed.MineMode,
			Transports:   model.JSONStrings(seed.Transports),
			Capabilities: model.JSONMap(seed.Capabilities),
			Experimental: seed.Experimental,
			Enabled:      seed.Enabled,
			SortOrder:    seed.SortOrder,
			Remark:       seed.Remark,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "code"}},
		DoNothing: true,
	}).Create(&rows).Error
}

type legacyChannelDirectoryRow struct {
	ID   uint
	Code string
}

type channelAccountGroupRow struct {
	ID        uint
	TenantID  uint
	ChannelID uint
}

func backfillChannelAccountGroupCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasColumn("channel_accounts", "channel_id") || !tx.Migrator().HasTable("channels") {
		return tx.Exec("UPDATE channel_accounts SET group_code = ? WHERE (group_code = '' OR group_code IS NULL)", channelgroup.CodeCustom).Error
	}
	var channels []legacyChannelDirectoryRow
	if err := tx.Table("channels").Select("id, code").Order("id ASC").Scan(&channels).Error; err != nil {
		return err
	}
	groupCodeByChannelID := make(map[uint]string, len(channels))
	for i := range channels {
		groupCodeByChannelID[channels[i].ID] = channels[i].Code
	}
	var accounts []channelAccountGroupRow
	if err := tx.Table("channel_accounts").
		Select("id, tenant_id, channel_id").
		Where("group_code = '' OR group_code IS NULL").
		Order("id ASC").Scan(&accounts).Error; err != nil {
		return err
	}
	for i := range accounts {
		groupCode := migrationLegacyGroupCode(groupCodeByChannelID[accounts[i].ChannelID])
		if err := tx.Model(&model.ChannelAccount{}).
			Where("id = ? AND tenant_id = ? AND (group_code = '' OR group_code IS NULL)", accounts[i].ID, accounts[i].TenantID).
			Update("group_code", groupCode).Error; err != nil {
			return fmt.Errorf("backfill channel account %d group_code: %w", accounts[i].ID, err)
		}
	}
	return nil
}

func (*ChannelGroupArchitectureMigration) Down(context.Context) error { return nil }
