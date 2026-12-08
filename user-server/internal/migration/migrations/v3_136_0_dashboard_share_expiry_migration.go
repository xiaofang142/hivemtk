package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

type DashboardShareExpiryMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*DashboardShareExpiryMigration)(nil)

func NewDashboardShareExpiryMigration(db *gorm.DB) *DashboardShareExpiryMigration {
	return &DashboardShareExpiryMigration{db: db}
}

func (*DashboardShareExpiryMigration) Version() string { return "v3.136.0" }

func (*DashboardShareExpiryMigration) Name() string { return "dashboard_screens.share_expires_at" }

func (*DashboardShareExpiryMigration) Description() string {
	return "dashboard_screens 加可空 share_expires_at（公开分享截止时刻；NULL=永不过期，既有分享链接行为不变）"
}

func (m *DashboardShareExpiryMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}
	db := m.db.WithContext(ctx)
	if !db.Migrator().HasTable("dashboard_screens") {
		return nil
	}
	if db.Migrator().HasColumn(dashboardScreenColumnProbe{}, "share_expires_at") {
		return nil
	}
	if err := db.Exec(
		`ALTER TABLE dashboard_screens ADD COLUMN IF NOT EXISTS share_expires_at timestamptz`).Error; err != nil {
		return fmt.Errorf("加 dashboard_screens.share_expires_at 列失败: %w", err)
	}
	return nil
}

func (m *DashboardShareExpiryMigration) Down(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("db is nil")
	}
	declineColumnDrop(m.Version(), "dashboard_screens.share_expires_at")
	return nil
}

type dashboardScreenColumnProbe struct{}

func (dashboardScreenColumnProbe) TableName() string { return "dashboard_screens" }
