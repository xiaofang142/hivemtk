package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const reachPipelineMissingChannelVersion = "v3.225.0"

type ReachPipelineMissingChannelMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReachPipelineMissingChannelMigration)(nil)

func NewReachPipelineMissingChannelMigration(db *gorm.DB) *ReachPipelineMissingChannelMigration {
	return &ReachPipelineMissingChannelMigration{db: db}
}

func (*ReachPipelineMissingChannelMigration) Version() string {
	return reachPipelineMissingChannelVersion
}

func (*ReachPipelineMissingChannelMigration) Name() string {
	return "隔离缺少投递渠道的触达流水线"
}

func (*ReachPipelineMissingChannelMigration) Description() string {
	return "归档缺少投递渠道的活动触达流水线，并取消缺少投递渠道的待执行任务"
}

func (m *ReachPipelineMissingChannelMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("reach pipeline missing channel migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if db.Migrator().HasTable("reach_pipelines") {
		if err := db.Exec("UPDATE reach_pipelines SET status = 'archived' WHERE btrim(channel) = '' AND status = 'active'").Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable("reach_jobs") {
		if err := db.Exec("UPDATE reach_jobs SET state = 'cancelled', error_message = 'missing reach delivery channel', completed_at = CURRENT_TIMESTAMP WHERE btrim(channel) = '' AND state IN ('pending', 'running', 'retrying', 'rate_limited')").Error; err != nil {
			return err
		}
	}
	return nil
}

func (m *ReachPipelineMissingChannelMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("reach pipeline missing channel migration unavailable")
	}
	return nil
}
