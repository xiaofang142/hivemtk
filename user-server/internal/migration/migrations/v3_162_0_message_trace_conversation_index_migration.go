package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
)

type MessageTraceConversationIndexMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*MessageTraceConversationIndexMigration)(nil)

func NewMessageTraceConversationIndexMigration(db *gorm.DB) *MessageTraceConversationIndexMigration {
	return &MessageTraceConversationIndexMigration{db: db}
}

func (*MessageTraceConversationIndexMigration) Version() string { return "v3.162.0" }

func (*MessageTraceConversationIndexMigration) Name() string {
	return "message_trace_conversation_id_desc_index"
}

func (*MessageTraceConversationIndexMigration) Description() string {
	return "message_trace 增加 (conversation_id, id DESC) 复合索引，消除监控链路相关子查询逐行回表"
}

func (m *MessageTraceConversationIndexMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("message trace conversation index migration: db is nil")
	}
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_mt_conv_id_desc ON message_trace (conversation_id, id DESC)`,
	}
	for _, statement := range statements {
		if err := m.db.WithContext(ctx).Exec(statement).Error; err != nil {
			return fmt.Errorf("message trace conversation index migration: %w", err)
		}
	}
	return nil
}

func (*MessageTraceConversationIndexMigration) Down(context.Context) error { return nil }
