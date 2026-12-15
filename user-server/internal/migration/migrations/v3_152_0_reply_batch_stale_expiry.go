package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ReplyBatchStaleExpiryMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReplyBatchStaleExpiryMigration)(nil)

func NewReplyBatchStaleExpiryMigration(db *gorm.DB) *ReplyBatchStaleExpiryMigration {
	return &ReplyBatchStaleExpiryMigration{db: db}
}

func (*ReplyBatchStaleExpiryMigration) Version() string { return "v3.152.0" }

func (*ReplyBatchStaleExpiryMigration) Name() string { return "reply_batch_stale_expiry" }

func (*ReplyBatchStaleExpiryMigration) Description() string {
	return "将租约已过期的历史运行中回复批次标记为 expired 并将其冻结收据转入 review"
}

func (m *ReplyBatchStaleExpiryMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply batch stale expiry migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
UPDATE reply_message_receipts AS receipt
SET state = 'review'
WHERE receipt.state = 'frozen'
AND EXISTS (
	SELECT 1 FROM reply_message_batches AS batch
	WHERE batch.tenant_id = receipt.tenant_id
	AND batch.batch_id = receipt.batch_id
	AND batch.status = 'running'
	AND batch.lease_until <= now()
)`).Error; err != nil {
			return fmt.Errorf("review frozen receipts of stale reply batches: %w", err)
		}
		if err := tx.Exec(`
UPDATE reply_message_scopes AS scope
SET active_batch_id = ''
WHERE scope.active_batch_id <> ''
AND EXISTS (
	SELECT 1 FROM reply_message_batches AS batch
	WHERE batch.tenant_id = scope.tenant_id
	AND batch.scope_id = scope.scope_id
	AND batch.batch_id = scope.active_batch_id
	AND batch.status = 'running'
	AND batch.lease_until <= now()
)`).Error; err != nil {
			return fmt.Errorf("clear active stale reply batch scopes: %w", err)
		}
		if err := tx.Exec(`
UPDATE reply_message_batches
SET status = 'expired', lease_token = ''
WHERE status = 'running'
AND lease_until <= now()
`).Error; err != nil {
			return fmt.Errorf("expire stale reply batches: %w", err)
		}
		return nil
	})
}

func (*ReplyBatchStaleExpiryMigration) Down(context.Context) error {
	return nil
}
