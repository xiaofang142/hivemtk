package migrations

import (
	"context"
	"errors"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const historicalOutboundPendingExpiryVersion = "v3.226.0"

type HistoricalOutboundPendingExpiryMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*HistoricalOutboundPendingExpiryMigration)(nil)

func NewHistoricalOutboundPendingExpiryMigration(db *gorm.DB) *HistoricalOutboundPendingExpiryMigration {
	return &HistoricalOutboundPendingExpiryMigration{db: db}
}

func (*HistoricalOutboundPendingExpiryMigration) Version() string {
	return historicalOutboundPendingExpiryVersion
}

func (*HistoricalOutboundPendingExpiryMigration) Name() string {
	return "清理缺少原始渠道的历史 SageX 待出站消息"
}

func (*HistoricalOutboundPendingExpiryMigration) Description() string {
	return "将渠道分组整改前缺少原始投递渠道的 SageX pending 出站消息标记为过期，避免无效历史记录被认领下发"
}

func (m *HistoricalOutboundPendingExpiryMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("historical outbound pending expiry migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !db.Migrator().HasTable("message_hub") {
		return nil
	}
	return db.Exec(`UPDATE message_hub
SET status = 'expired', push_error = 'outbound_historical_pending_expired'
WHERE direction = 'outbound'
  AND status = 'pending'
  AND deleted_at IS NULL
  AND group_code = 'sagex'
  AND created_at < '2026-12-27 02:37:28+00'
  AND LOWER(COALESCE(BTRIM(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel'), '')) IN ('', 'sagex')`).Error
}

func (m *HistoricalOutboundPendingExpiryMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("historical outbound pending expiry migration unavailable")
	}
	return nil
}
