package migrations

import (
	"fmt"
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

func ensureGlobalChannelGroupCatalog(tx *gorm.DB) error {
	if tx == nil {
		return fmt.Errorf("channel group catalog migration unavailable")
	}
	if !tx.Migrator().HasTable("channel_groups") {
		return nil
	}
	if err := tx.Exec("ALTER TABLE channel_groups ALTER COLUMN tenant_id SET DEFAULT 0").Error; err != nil {
		return fmt.Errorf("set channel_groups tenant_id default: %w", err)
	}
	if err := tx.Exec("UPDATE channel_groups SET tenant_id = 0 WHERE tenant_id IS NULL OR tenant_id <> 0").Error; err != nil {
		return fmt.Errorf("normalize channel_groups tenant_id: %w", err)
	}
	return nil
}

func loadChannelGroupCodeSet(tx *gorm.DB) (map[string]bool, error) {
	known := make(map[string]bool)
	var codes []string
	if err := tx.Table("channel_groups").Pluck("code", &codes).Error; err != nil {
		return nil, fmt.Errorf("list channel group codes: %w", err)
	}
	for _, code := range codes {
		normalized := strings.ToLower(strings.TrimSpace(code))
		if normalized != "" {
			known[normalized] = true
		}
	}
	return known, nil
}

func resolveChannelGroupCodeForMigration(raw string, knownCodes map[string]bool) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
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

func resolveLegacyChannelRowGroupCode(raw string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		return "", false
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(normalized); ok {
		return mapped, true
	}
	if strings.HasPrefix(normalized, "sagex") {
		return channelgroup.CodeSageX, true
	}
	return normalized, false
}
