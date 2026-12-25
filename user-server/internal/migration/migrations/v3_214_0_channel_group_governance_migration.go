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

const channelGroupGovernanceVersion = "v3.214.0"

type ChannelGroupGovernanceMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelGroupGovernanceMigration)(nil)

func NewChannelGroupGovernanceMigration(db *gorm.DB) *ChannelGroupGovernanceMigration {
	return &ChannelGroupGovernanceMigration{db: db}
}

func (*ChannelGroupGovernanceMigration) Version() string {
	return channelGroupGovernanceVersion
}

func (*ChannelGroupGovernanceMigration) Name() string {
	return "渠道分组表治理与账号编码归一"
}

func (*ChannelGroupGovernanceMigration) Description() string {
	return "补齐渠道分组种子并按分组表归一 channel_accounts 的旧品牌、自定义与空分组编码"
}

func (m *ChannelGroupGovernanceMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel group governance migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.ChannelGroup{}); err != nil {
			return fmt.Errorf("ensure channel_groups: %w", err)
		}
		if err := seedInitialChannelGroups(tx); err != nil {
			return err
		}
		return normalizeChannelAccountGroupCodes(tx)
	})
}

func (*ChannelGroupGovernanceMigration) Down(context.Context) error { return nil }

func normalizeChannelAccountGroupCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("channel_accounts") || !tx.Migrator().HasColumn("channel_accounts", "group_code") {
		return nil
	}
	knownCodes := make(map[string]bool)
	var groupCodes []string
	if err := tx.Table("channel_groups").Pluck("code", &groupCodes).Error; err != nil {
		return fmt.Errorf("list channel group codes: %w", err)
	}
	for _, code := range groupCodes {
		normalized := strings.ToLower(strings.TrimSpace(code))
		if normalized != "" {
			knownCodes[normalized] = true
		}
	}
	var rawCodes []string
	if err := tx.Table("channel_accounts").
		Where("group_code IS NOT NULL AND group_code <> ''").
		Distinct().Pluck("group_code", &rawCodes).Error; err != nil {
		return fmt.Errorf("list channel account group codes: %w", err)
	}
	var emptyCount int64
	if err := tx.Table("channel_accounts").Where("group_code IS NULL OR group_code = ''").Count(&emptyCount).Error; err != nil {
		return fmt.Errorf("count empty channel account group codes: %w", err)
	}
	if emptyCount > 0 {
		if err := tx.Table("channel_accounts").
			Where("group_code IS NULL OR group_code = ''").
			Update("group_code", channelgroup.CodeCustom).Error; err != nil {
			return fmt.Errorf("default empty channel account group codes: %w", err)
		}
	}
	unique := make(map[string]bool, len(rawCodes))
	for _, code := range rawCodes {
		normalizedInput := strings.ToLower(strings.TrimSpace(code))
		if normalizedInput == "" || unique[code] {
			continue
		}
		unique[code] = true
		target := resolveMigratedChannelGroupCode(normalizedInput, knownCodes)
		if target == code {
			continue
		}
		if err := tx.Table("channel_accounts").Where("group_code = ?", code).Update("group_code", target).Error; err != nil {
			return fmt.Errorf("normalize channel account group code %q: %w", code, err)
		}
	}
	return nil
}

func resolveMigratedChannelGroupCode(normalized string, knownCodes map[string]bool) string {
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(normalized); ok {
		return mapped
	}
	if knownCodes[normalized] {
		return normalized
	}
	if strings.HasPrefix(normalized, "sagex") {
		return channelgroup.CodeSageX
	}
	return channelgroup.CodeCustom
}
