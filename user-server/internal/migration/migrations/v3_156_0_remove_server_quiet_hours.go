package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RemoveServerQuietHoursMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*RemoveServerQuietHoursMigration)(nil)

func NewRemoveServerQuietHoursMigration(db *gorm.DB) *RemoveServerQuietHoursMigration {
	return &RemoveServerQuietHoursMigration{db: db}
}

func (*RemoveServerQuietHoursMigration) Version() string { return "v3.156.0" }

func (*RemoveServerQuietHoursMigration) Name() string {
	return "remove_server_quiet_hours"
}

func (*RemoveServerQuietHoursMigration) Description() string {
	return "移除服务端安静时段配置参数并立即释放历史待发安静时段延迟出站"
}

func (m *RemoveServerQuietHoursMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("remove server quiet hours migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
DELETE FROM config_params
WHERE (param_group = 'webhook' AND key IN ('ai_quiet_hours_start', 'ai_quiet_hours_end'))
	OR (param_group = 'agent_llm' AND key = 'ai_quiet_hours_disabled')
	OR (param_group = 'reach' AND key IN ('quiet_hours_start', 'quiet_hours_end', 'quiet_hours_disabled'))
`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
DELETE FROM tenant_config_params
WHERE (param_group = 'webhook' AND key IN ('ai_quiet_hours_start', 'ai_quiet_hours_end'))
	OR (param_group = 'agent_llm' AND key = 'ai_quiet_hours_disabled')
	OR (param_group = 'reach' AND key IN ('quiet_hours_start', 'quiet_hours_end', 'quiet_hours_disabled'))
`).Error; err != nil {
			return err
		}
		return tx.Exec(`
UPDATE reach_delayed_outbound
SET send_at = NOW()
WHERE kind = 'quiet_hours' AND status = 'pending'
`).Error
	})
}

func (*RemoveServerQuietHoursMigration) Down(context.Context) error {
	return nil
}
