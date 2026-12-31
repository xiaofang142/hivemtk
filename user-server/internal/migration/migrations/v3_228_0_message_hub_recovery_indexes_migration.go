package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

type MessageHubRecoveryIndexesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*MessageHubRecoveryIndexesMigration)(nil)

func NewMessageHubRecoveryIndexesMigration(db *gorm.DB) *MessageHubRecoveryIndexesMigration {
	return &MessageHubRecoveryIndexesMigration{db: db}
}

func (*MessageHubRecoveryIndexesMigration) Version() string { return "v3.228.0" }

func (*MessageHubRecoveryIndexesMigration) Name() string {
	return "message_hub_recovery_indexes"
}

func (*MessageHubRecoveryIndexesMigration) Description() string {
	return "Create partial and composite indexes for message_hub recovery, group thread aggregation and inbox latest message queries"
}

func (m *MessageHubRecoveryIndexesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message hub recovery indexes migration: db is nil")
	}
	if ctx == nil {
		return fmt.Errorf("message hub recovery indexes migration: context is nil")
	}
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_message_hub_lead_recovery_window ON message_hub (created_at, id) INCLUDE (tenant_id, sender_id) WHERE deleted_at IS NULL AND direction = 'inbound' AND is_ai_reply = false AND (extra::jsonb ->> 'analysis_eligible') = 'true'`,
		`CREATE INDEX IF NOT EXISTS idx_lead_receipts_recovery_pending ON lead_analysis_receipts (tenant_id, hub_id) WHERE module = 'lead' AND state = 'pending' AND cycle_id = ''`,
		`CREATE INDEX IF NOT EXISTS idx_lead_cycles_recovery_active ON lead_analysis_cycles (tenant_id, cycle_id) WHERE status IN ('running', 'effects_pending')`,
		`CREATE INDEX IF NOT EXISTS idx_message_hub_group_thread_scope ON message_hub (tenant_id, group_code, account_id, group_id, conversation_key) WHERE conversation_key <> '' AND deleted_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_message_hub_inbox_latest ON message_hub (conversation_id, (COALESCE(occurred_at, sent_at)) DESC, (COALESCE(client_seq, 0)) DESC, id DESC)`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("message hub recovery indexes migration: %w", err)
		}
	}
	return nil
}

func (m *MessageHubRecoveryIndexesMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message hub recovery indexes migration: db is nil")
	}
	if ctx == nil {
		return fmt.Errorf("message hub recovery indexes migration: context is nil")
	}
	statements := []string{
		`DROP INDEX IF EXISTS idx_message_hub_lead_recovery_window`,
		`DROP INDEX IF EXISTS idx_lead_receipts_recovery_pending`,
		`DROP INDEX IF EXISTS idx_lead_cycles_recovery_active`,
		`DROP INDEX IF EXISTS idx_message_hub_group_thread_scope`,
		`DROP INDEX IF EXISTS idx_message_hub_inbox_latest`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("message hub recovery indexes migration: %w", err)
		}
	}
	return nil
}
