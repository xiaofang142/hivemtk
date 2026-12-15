package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ReplyReceiptBacklogFinalizeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReplyReceiptBacklogFinalizeMigration)(nil)

func NewReplyReceiptBacklogFinalizeMigration(db *gorm.DB) *ReplyReceiptBacklogFinalizeMigration {
	return &ReplyReceiptBacklogFinalizeMigration{db: db}
}

func (*ReplyReceiptBacklogFinalizeMigration) Version() string { return "v3.151.0" }

func (*ReplyReceiptBacklogFinalizeMigration) Name() string { return "reply_receipt_backlog_finalize" }

func (*ReplyReceiptBacklogFinalizeMigration) Description() string {
	return "将修复前遗留的 pending 回复收据统一标记为 skipped"
}

func (m *ReplyReceiptBacklogFinalizeMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply receipt backlog finalize migration: db is nil")
	}
	result := m.db.WithContext(tenant.WithSystemScope(ctx)).
		Exec("UPDATE reply_message_receipts SET state = 'skipped' WHERE state = 'pending'")
	if result.Error != nil {
		return fmt.Errorf("skip remaining reply receipts: %w", result.Error)
	}
	return nil
}

func (*ReplyReceiptBacklogFinalizeMigration) Down(context.Context) error {
	return nil
}
