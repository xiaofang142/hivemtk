package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type WebDisplayChannelBackfillMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*WebDisplayChannelBackfillMigration)(nil)

func NewWebDisplayChannelBackfillMigration(db *gorm.DB) *WebDisplayChannelBackfillMigration {
	return &WebDisplayChannelBackfillMigration{db: db}
}

func (*WebDisplayChannelBackfillMigration) Version() string { return "v3.179.0" }

func (*WebDisplayChannelBackfillMigration) Name() string {
	return "Web 渠道账号展示配置回填"
}

func (*WebDisplayChannelBackfillMigration) Description() string {
	return "为缺少展示配置的 web 与 web_embed 渠道账号补齐 chat_channels 行"
}

func (m *WebDisplayChannelBackfillMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("web display channel backfill migration unavailable")
	}
	statement := `
INSERT INTO chat_channels (
    tenant_id, channel_id, channel_name, app_key, linked_account_id, app_secret_hash,
    allowed_origins, default_rag_product_id, welcome_message, widget_color, widget_position,
    widget_title, status, visitor_count, session_count, auto_assign, confidence_threshold,
    target_language, created_by, created_at, updated_at
)
SELECT
    a.tenant_id,
    gen_random_uuid()::text,
    COALESCE(NULLIF(btrim(a.name), ''), 'Web Widget'),
    'ck_' || replace(gen_random_uuid()::text, '-', ''),
    a.id,
    encode(sha256(gen_random_uuid()::text::bytea), 'hex'),
    '', 0, '', '#1989fa', 'bottom-right',
    '在线客服', 'active', 0, 0, true, 0.70,
    '', 0, NOW(), NOW()
FROM channel_accounts a
JOIN channels c ON c.id = a.channel_id
WHERE lower(btrim(c.code)) IN ('web', 'web_embed')
  AND NOT EXISTS (
      SELECT 1 FROM chat_channels cc
      WHERE cc.tenant_id = a.tenant_id AND cc.linked_account_id = a.id
  )`
	if err := m.db.WithContext(tenant.WithSystemScope(ctx)).Exec(statement).Error; err != nil {
		return fmt.Errorf("backfill web display channels: %w", err)
	}
	return nil
}

func (*WebDisplayChannelBackfillMigration) Down(context.Context) error { return nil }
