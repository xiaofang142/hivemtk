package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type PlatformChannelAccountsMigration struct{ db *gorm.DB }

func NewPlatformChannelAccountsMigration(db *gorm.DB) *PlatformChannelAccountsMigration {
	return &PlatformChannelAccountsMigration{db: db}
}

func (*PlatformChannelAccountsMigration) Version() string { return "v3.125.0" }
func (*PlatformChannelAccountsMigration) Name() string {
	return "平台账号与渠道账号持久映射"
}
func (*PlatformChannelAccountsMigration) Description() string {
	return "以租户、平台、平台账号唯一关联独立渠道账号，消除主键碰撞"
}
func (m *PlatformChannelAccountsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("platform channel accounts migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.PlatformChannelAccount{})
}
func (*PlatformChannelAccountsMigration) Down(context.Context) error { return nil }
