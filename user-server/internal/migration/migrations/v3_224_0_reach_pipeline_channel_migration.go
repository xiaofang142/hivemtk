package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const reachPipelineChannelVersion = "v3.224.0"

type ReachPipelineChannelMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReachPipelineChannelMigration)(nil)

func NewReachPipelineChannelMigration(db *gorm.DB) *ReachPipelineChannelMigration {
	return &ReachPipelineChannelMigration{db: db}
}

func (*ReachPipelineChannelMigration) Version() string {
	return reachPipelineChannelVersion
}

func (*ReachPipelineChannelMigration) Name() string {
	return "拆分触达流水线与任务的投递渠道字段"
}

func (*ReachPipelineChannelMigration) Description() string {
	return "为 reach_pipelines 与 reach_jobs 增加 channel 列并从可反推的 group_code 回填原始投递渠道"
}

func (m *ReachPipelineChannelMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("reach pipeline channel migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, table := range []string{"reach_pipelines", "reach_jobs"} {
		if !db.Migrator().HasTable(table) {
			continue
		}
		if err := db.Exec("ALTER TABLE " + table + " ADD COLUMN IF NOT EXISTS channel varchar(64) NOT NULL DEFAULT ''").Error; err != nil {
			return err
		}
		if err := db.Exec("CREATE INDEX IF NOT EXISTS idx_" + table + "_channel ON " + table + " (channel)").Error; err != nil {
			return err
		}
		if err := db.Exec("UPDATE " + table + " SET channel = lower(trim(group_code)) WHERE channel = '' AND lower(trim(group_code)) IN ('wecom','sms','email','card','dingtalk','douyin','kuaishou','xiaohongshu','telegram','whatsapp','feishu')").Error; err != nil {
			return err
		}
	}
	return nil
}

func (m *ReachPipelineChannelMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("reach pipeline channel migration unavailable")
	}
	return nil
}
