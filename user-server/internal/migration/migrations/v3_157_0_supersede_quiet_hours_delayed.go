package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupersedeQuietHoursDelayedMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupersedeQuietHoursDelayedMigration)(nil)

func NewSupersedeQuietHoursDelayedMigration(db *gorm.DB) *SupersedeQuietHoursDelayedMigration {
	return &SupersedeQuietHoursDelayedMigration{db: db}
}

func (*SupersedeQuietHoursDelayedMigration) Version() string { return "v3.157.0" }

func (*SupersedeQuietHoursDelayedMigration) Name() string {
	return "supersede_quiet_hours_delayed"
}

func (*SupersedeQuietHoursDelayedMigration) Description() string {
	return "将服务端已移除安静时段逻辑遗留的 pending quiet_hours 延迟任务标记为 superseded 并清除出站 hold 标记"
}

func (m *SupersedeQuietHoursDelayedMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("supersede quiet hours delayed migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
UPDATE reach_delayed_outbound
SET status = 'superseded', last_error = 'server quiet hours removed', updated_at = NOW()
WHERE kind = 'quiet_hours' AND status = 'pending'
`).Error; err != nil {
			return err
		}
		return tx.Exec(`
UPDATE message_hub
SET extra = (COALESCE(NULLIF(extra, ''), '{}')::jsonb - 'quiet_hours_hold')::text
WHERE direction = 'outbound' AND status = 'pending'
	AND COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'quiet_hours_hold' = 'true'
`).Error
	})
}

func (*SupersedeQuietHoursDelayedMigration) Down(context.Context) error {
	return nil
}
