package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ProfileThresholdDefaultsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ProfileThresholdDefaultsMigration)(nil)

func NewProfileThresholdDefaultsMigration(db *gorm.DB) *ProfileThresholdDefaultsMigration {
	return &ProfileThresholdDefaultsMigration{db: db}
}

func (*ProfileThresholdDefaultsMigration) Version() string { return "v3.158.0" }

func (*ProfileThresholdDefaultsMigration) Name() string { return "profile_threshold_defaults" }

func (*ProfileThresholdDefaultsMigration) Description() string {
	return "AI客户画像默认阈值调整为单聊1条、群聊100条"
}

func (m *ProfileThresholdDefaultsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("profile threshold defaults migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE channel_accounts ALTER COLUMN private_profile_message_threshold SET DEFAULT 1`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`ALTER TABLE channel_accounts ALTER COLUMN group_profile_message_threshold SET DEFAULT 100`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE channel_accounts SET private_profile_message_threshold = 1, group_profile_message_threshold = 100`).Error; err != nil {
			return err
		}
		return nil
	})
}

func (*ProfileThresholdDefaultsMigration) Down(context.Context) error { return nil }
