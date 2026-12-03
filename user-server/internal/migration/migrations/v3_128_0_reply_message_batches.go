package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ReplyMessageBatchesMigration struct{ db *gorm.DB }

var _ migration.Migration = (*ReplyMessageBatchesMigration)(nil)

func NewReplyMessageBatchesMigration(db *gorm.DB) *ReplyMessageBatchesMigration {
	return &ReplyMessageBatchesMigration{db: db}
}

func (*ReplyMessageBatchesMigration) Version() string { return "v3.128.0" }

func (*ReplyMessageBatchesMigration) Name() string { return "回复消息批次与收据" }

func (*ReplyMessageBatchesMigration) Description() string {
	return "冻结阈值批次、租约栅栏与消息收据"
}

func (m *ReplyMessageBatchesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply message batches migration: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if err := db.AutoMigrate(&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}); err != nil {
		return err
	}
	return db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uni_reply_batch_active_scope ON reply_message_batches (tenant_id, scope_id) WHERE status = 'running'`).Error
}

func (*ReplyMessageBatchesMigration) Down(context.Context) error { return nil }
