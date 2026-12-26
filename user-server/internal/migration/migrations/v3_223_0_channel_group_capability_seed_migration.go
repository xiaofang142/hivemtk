package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const channelGroupCapabilitySeedVersion = "v3.223.0"

type ChannelGroupCapabilitySeedMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelGroupCapabilitySeedMigration)(nil)

func NewChannelGroupCapabilitySeedMigration(db *gorm.DB) *ChannelGroupCapabilitySeedMigration {
	return &ChannelGroupCapabilitySeedMigration{db: db}
}

func (*ChannelGroupCapabilitySeedMigration) Version() string {
	return channelGroupCapabilitySeedVersion
}

func (*ChannelGroupCapabilitySeedMigration) Name() string {
	return "补齐渠道分组种子能力键"
}

func (*ChannelGroupCapabilitySeedMigration) Description() string {
	return "将内置渠道分组的默认能力键合并进 channel_groups.capabilities，已存在的显式配置保持不变"
}

func (m *ChannelGroupCapabilitySeedMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("channel group capability seed migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable(&model.ChannelGroup{}) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var rows []model.ChannelGroup
		if err := tx.Select("id", "code", "capabilities").Find(&rows).Error; err != nil {
			return fmt.Errorf("load channel groups: %w", err)
		}
		for i := range rows {
			code := channelgroup.Normalize(rows[i].Code)
			seed, ok := channelgroup.SeedByCode(code)
			if !ok {
				continue
			}
			merged := make(map[string]any, len(seed.Capabilities)+len(rows[i].Capabilities))
			for key, value := range seed.Capabilities {
				merged[key] = value
			}
			for key, value := range rows[i].Capabilities {
				merged[key] = value
			}
			if len(merged) == len(rows[i].Capabilities) {
				continue
			}
			encoded, err := json.Marshal(merged)
			if err != nil {
				return fmt.Errorf("encode channel group %s capabilities: %w", code, err)
			}
			if err := tx.Exec("UPDATE channel_groups SET capabilities = ?::jsonb WHERE id = ?", string(encoded), rows[i].ID).Error; err != nil {
				return fmt.Errorf("update channel group %s capabilities: %w", code, err)
			}
		}
		return nil
	})
}

func (*ChannelGroupCapabilitySeedMigration) Down(context.Context) error { return nil }
