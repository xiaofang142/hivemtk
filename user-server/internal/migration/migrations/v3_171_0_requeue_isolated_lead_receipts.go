package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RequeueIsolatedLeadReceiptsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*RequeueIsolatedLeadReceiptsMigration)(nil)

func NewRequeueIsolatedLeadReceiptsMigration(db *gorm.DB) *RequeueIsolatedLeadReceiptsMigration {
	return &RequeueIsolatedLeadReceiptsMigration{db: db}
}

func (*RequeueIsolatedLeadReceiptsMigration) Version() string { return "v3.171.0" }

func (*RequeueIsolatedLeadReceiptsMigration) Name() string {
	return "requeue_isolated_lead_receipts"
}

func (*RequeueIsolatedLeadReceiptsMigration) Description() string {
	return "将 block_budget_exceeded 隔离周期的 review 收据回队列为 pending，交由恢复扫描重新分析"
}

func (m *RequeueIsolatedLeadReceiptsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("requeue isolated lead receipts migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
UPDATE lead_analysis_receipts AS receipt
SET state = 'pending', cycle_id = '', created_at = NOW()
WHERE receipt.state = 'review'
  AND receipt.cycle_id = ''
  AND COALESCE(receipt.result_code, '') = ''
  AND receipt.scope_id IN (
    SELECT scope_id FROM lead_analysis_cycles
    WHERE status = 'isolated' AND failure_reason = 'block_budget_exceeded'
  )
`).Error; err != nil {
			return err
		}
		return tx.Exec(`
UPDATE lead_analysis_cycles
SET status = 'failed', failure_reason = 'requeued_after_provider_fix', updated_at = NOW()
WHERE status = 'isolated' AND failure_reason = 'block_budget_exceeded'
`).Error
	})
}

func (*RequeueIsolatedLeadReceiptsMigration) Down(context.Context) error { return nil }
