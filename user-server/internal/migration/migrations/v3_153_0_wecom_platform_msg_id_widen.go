package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type WeComPlatformMsgIDWidenMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*WeComPlatformMsgIDWidenMigration)(nil)

func NewWeComPlatformMsgIDWidenMigration(db *gorm.DB) *WeComPlatformMsgIDWidenMigration {
	return &WeComPlatformMsgIDWidenMigration{db: db}
}

func (*WeComPlatformMsgIDWidenMigration) Version() string { return "v3.153.0" }

func (*WeComPlatformMsgIDWidenMigration) Name() string {
	return "wecom_platform_msg_id_widen"
}

func (*WeComPlatformMsgIDWidenMigration) Description() string {
	return "加宽 message_hub.platform_msg_id 并回收已由企业微信发送但本地结算失败的 pending 出站"
}

func (m *WeComPlatformMsgIDWidenMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("wecom platform msg id widen migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE message_hub ALTER COLUMN platform_msg_id TYPE varchar(255)`).Error; err != nil {
			return fmt.Errorf("widen message_hub.platform_msg_id: %w", err)
		}
		if !tx.Migrator().HasTable("wecom_messages") {
			return nil
		}
		if err := tx.Exec(`
UPDATE message_hub AS hub
SET status = 'sent',
	platform_msg_id = sent.msg_id,
	sent_at = COALESCE(sent.send_time, hub.created_at),
	push_error = '',
	extra = COALESCE(hub.extra::jsonb, '{}'::jsonb) || jsonb_build_object(
		'receipts', jsonb_build_array(jsonb_build_object('artifact_id', 'text', 'platform_msg_id', sent.msg_id, 'status', 'sent'))
	)
FROM (
	SELECT DISTINCT ON (w.account_id, w.to_user, w.content)
		w.tenant_id, w.account_id, w.to_user, w.content, w.msg_id, w.send_time, w.created_at
	FROM wecom_messages AS w
	WHERE w.status = 1
	ORDER BY w.account_id, w.to_user, w.content, w.created_at DESC
) AS sent
WHERE hub.group_code = 'wecom'
	AND hub.direction = 'outbound'
	AND hub.status = 'pending'
	AND COALESCE(hub.platform_msg_id, '') = ''
	AND sent.tenant_id = hub.tenant_id
	AND sent.account_id::text = hub.account_id
	AND sent.to_user = hub.receiver_id
	AND sent.content = hub.content
	AND sent.created_at >= hub.created_at
	AND sent.created_at < hub.created_at + interval '5 minutes'
`).Error; err != nil {
			return fmt.Errorf("reconcile pending wecom outbound settled from wecom_messages: %w", err)
		}
		return nil
	})
}

func (*WeComPlatformMsgIDWidenMigration) Down(context.Context) error {
	return nil
}
