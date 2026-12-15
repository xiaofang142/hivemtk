package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type ProfileEvidenceMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ProfileEvidenceMigration)(nil)

func NewProfileEvidenceMigration(db *gorm.DB) *ProfileEvidenceMigration {
	return &ProfileEvidenceMigration{db: db}
}

func (*ProfileEvidenceMigration) Version() string { return "v3.143.0" }

func (*ProfileEvidenceMigration) Name() string { return "profile_tag_evidence" }

func (*ProfileEvidenceMigration) Description() string {
	return "客户画像标签证据、建议与版本化词表"
}

func (m *ProfileEvidenceMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("profile tag evidence migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(&model.ProfileTagEvidence{}, &model.ProfileTagSuggestion{}, &model.ProfileTagVocabulary{}); err != nil {
		return fmt.Errorf("migrate profile tag evidence tables: %w", err)
	}
	if err := database.Exec(`CREATE INDEX IF NOT EXISTS idx_profile_tag_evidence_customer_tag ON profile_tag_evidence(tenant_id, customer_id, tag)`).Error; err != nil {
		return fmt.Errorf("index profile tag evidence: %w", err)
	}
	return nil
}

func (m *ProfileEvidenceMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("profile tag evidence migration: db is nil")
	}
	declineTableDrop(m.Version(), "profile_tag_evidence", "profile_tag_suggestions", "profile_tag_vocabulary")
	return nil
}
