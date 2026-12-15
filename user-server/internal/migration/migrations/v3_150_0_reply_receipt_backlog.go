package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ReplyReceiptBacklogMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReplyReceiptBacklogMigration)(nil)

func NewReplyReceiptBacklogMigration(db *gorm.DB) *ReplyReceiptBacklogMigration {
	return &ReplyReceiptBacklogMigration{db: db}
}

func (*ReplyReceiptBacklogMigration) Version() string { return "v3.150.0" }

func (*ReplyReceiptBacklogMigration) Name() string { return "reply_receipt_backlog" }

func (*ReplyReceiptBacklogMigration) Description() string {
	return "将策略跳过或超时的历史回复收据明确标记为 skipped"
}

func (m *ReplyReceiptBacklogMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply receipt backlog migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	result := database.Exec(`
UPDATE reply_message_receipts AS receipt
SET state = 'skipped'
WHERE receipt.state = 'pending'
AND (
	NOT EXISTS (
		SELECT 1 FROM message_hub AS hub
		WHERE hub.tenant_id = receipt.tenant_id AND hub.id = receipt.hub_id
	)
	OR EXISTS (
		SELECT 1 FROM message_hub AS hub
		WHERE hub.tenant_id = receipt.tenant_id AND hub.id = receipt.hub_id
		AND (
			COALESCE((hub.extra::jsonb)->>'sagex', '') = 'true'
			OR hub.created_at < now() - interval '5 minutes'
		)
	)
)`)
	if result.Error != nil {
		return fmt.Errorf("skip stale reply receipts: %w", result.Error)
	}
	return nil
}

func (*ReplyReceiptBacklogMigration) Down(context.Context) error {
	return nil
}
