package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RequeueStaleRunningLeadCyclesMigration struct{ db *gorm.DB }

var _ migration.Migration = (*RequeueStaleRunningLeadCyclesMigration)(nil)

func NewRequeueStaleRunningLeadCyclesMigration(db *gorm.DB) *RequeueStaleRunningLeadCyclesMigration {
	return &RequeueStaleRunningLeadCyclesMigration{db: db}
}

func (*RequeueStaleRunningLeadCyclesMigration) Version() string { return "v3.176.0" }
func (*RequeueStaleRunningLeadCyclesMigration) Name() string {
	return "requeue_stale_running_lead_cycles"
}
func (*RequeueStaleRunningLeadCyclesMigration) Description() string {
	return "回收上游故障期间遗留的 running timeout/tool_unavailable 线索周期与冻结收据"
}

func (m *RequeueStaleRunningLeadCyclesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("requeue stale running lead cycles migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
UPDATE lead_analysis_cycles
SET status = 'failed', failure_reason = 'requeued_provider_fix', lease_token = '', lease_until = NOW(), updated_at = NOW()
WHERE status = 'running' AND failure_reason IN ('timeout', 'tool_unavailable')
`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
UPDATE lead_analysis_receipts AS receipt
SET state = 'pending', cycle_id = '', created_at = NOW()
WHERE receipt.scope_id IN (
    SELECT scope_id FROM lead_analysis_cycles
    WHERE status = 'failed' AND failure_reason = 'requeued_provider_fix'
  )
  AND (receipt.state = 'frozen' OR (receipt.state = 'review' AND receipt.cycle_id = '' AND COALESCE(receipt.result_code, '') = ''))
`).Error; err != nil {
			return err
		}
		return tx.Exec(`
UPDATE lead_analysis_scopes AS scope
SET active_cycle_id = ''
WHERE scope.active_cycle_id <> ''
  AND EXISTS (
    SELECT 1 FROM lead_analysis_cycles AS cycle
    WHERE cycle.cycle_id = scope.active_cycle_id AND cycle.status = 'failed' AND cycle.failure_reason = 'requeued_provider_fix'
  )
`).Error
	})
}

func (*RequeueStaleRunningLeadCyclesMigration) Down(context.Context) error { return nil }
