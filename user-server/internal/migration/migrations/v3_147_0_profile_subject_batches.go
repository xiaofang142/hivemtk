package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type ProfileSubjectBatchesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ProfileSubjectBatchesMigration)(nil)

func NewProfileSubjectBatchesMigration(db *gorm.DB) *ProfileSubjectBatchesMigration {
	return &ProfileSubjectBatchesMigration{db: db}
}

func (*ProfileSubjectBatchesMigration) Version() string { return "v3.147.0" }

func (*ProfileSubjectBatchesMigration) Name() string { return "profile_subject_batches" }

func (*ProfileSubjectBatchesMigration) Description() string {
	return "画像主体进度、合批、成员与三层调度槽"
}

func (m *ProfileSubjectBatchesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("profile subject batches migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(
		&model.CustomerProfileTask{},
		&model.ProfileSubjectProgress{},
		&model.ProfileBatch{},
		&model.ProfileBatchMember{},
	); err != nil {
		return fmt.Errorf("migrate profile subject batches: %w", err)
	}
	for _, statement := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_profile_batch_active_subject ON profile_batches(tenant_id, subject_key) WHERE status IN ('processing', 'retry')`,
		`CREATE INDEX IF NOT EXISTS idx_profile_batch_due ON profile_batches(tenant_id, status, next_attempt_at, lease_until, subject_key)`,
		`CREATE INDEX IF NOT EXISTS idx_profile_batch_group ON profile_batches(tenant_id, group_code, account_ref, is_group, group_id, status, lease_until)`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("index profile subject batches: %w", err)
		}
	}
	return nil
}

func (m *ProfileSubjectBatchesMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("profile subject batches migration: db is nil")
	}
	declineTableDrop(m.Version(), "profile_batch_members", "profile_batches", "profile_subject_progress")
	return nil
}
