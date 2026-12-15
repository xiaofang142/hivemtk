package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ReplyAuthorizationMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ReplyAuthorizationMigration)(nil)

func NewReplyAuthorizationMigration(database *gorm.DB) *ReplyAuthorizationMigration {
	return &ReplyAuthorizationMigration{db: database}
}

func (*ReplyAuthorizationMigration) Version() string { return "v3.141.0" }

func (*ReplyAuthorizationMigration) Name() string { return "reply_authorization" }

func (*ReplyAuthorizationMigration) Description() string {
	return "逐群客服授权版本与逐条出站交接确认记录"
}

func (m *ReplyAuthorizationMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply authorization migration: db is nil")
	}
	if err := m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.ReplyGroupGrant{}, &model.ReplyDispatchDecision{}); err != nil {
		return fmt.Errorf("migrate reply authorization records: %w", err)
	}
	return nil
}

func (m *ReplyAuthorizationMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("reply authorization migration: db is nil")
	}
	declineTableDrop(m.Version(), "reply_group_grants", "reply_dispatch_decisions")
	return nil
}
