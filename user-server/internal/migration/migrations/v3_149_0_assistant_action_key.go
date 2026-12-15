package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type AssistantActionKeyMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*AssistantActionKeyMigration)(nil)

func NewAssistantActionKeyMigration(db *gorm.DB) *AssistantActionKeyMigration {
	return &AssistantActionKeyMigration{db: db}
}

func (*AssistantActionKeyMigration) Version() string { return "v3.149.0" }

func (*AssistantActionKeyMigration) Name() string { return "assistant_action_key" }

func (*AssistantActionKeyMigration) Description() string {
	return "跟进提醒动作编号与幂等唯一索引"
}

func (m *AssistantActionKeyMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("assistant action key migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	if !database.Migrator().HasColumn(&model.FollowUpReminder{}, "ActionKey") {
		if err := database.Migrator().AddColumn(&model.FollowUpReminder{}, "ActionKey"); err != nil {
			return fmt.Errorf("add follow up reminder action_key: %w", err)
		}
	}
	if err := database.Exec("CREATE UNIQUE INDEX IF NOT EXISTS uq_followup_reminder_action_key ON follow_up_reminders (tenant_id, action_key) WHERE action_key <> ''").Error; err != nil {
		return fmt.Errorf("create follow up reminder action key index: %w", err)
	}
	return nil
}

func (*AssistantActionKeyMigration) Down(context.Context) error {
	return nil
}
