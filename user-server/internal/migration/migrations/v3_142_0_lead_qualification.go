package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadQualificationMigration struct{ db *gorm.DB }

var _ migration.Migration = (*LeadQualificationMigration)(nil)

func NewLeadQualificationMigration(db *gorm.DB) *LeadQualificationMigration {
	return &LeadQualificationMigration{db: db}
}

func (*LeadQualificationMigration) Version() string { return "v3.142.0" }

func (*LeadQualificationMigration) Name() string { return "lead_qualification" }

func (*LeadQualificationMigration) Description() string {
	return "线索资格、需求证据及首次通知事件"
}

func (m *LeadQualificationMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead qualification migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, field := range []string{"Qualification", "EffectStatus", "ClueID", "EffectiveMinScore", "PolicyVersion", "EarliestEvidenceHubID", "QualificationReason", "QualificationPartition", "AgentID", "ExpiresAt"} {
		if !database.Migrator().HasColumn(&model.LeadMiningJudgement{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadMiningJudgement{}, field); err != nil {
				return fmt.Errorf("add lead mining judgement %s: %w", field, err)
			}
		}
	}
	for _, field := range []string{"NoticeEventID", "DemandID", "RecipientDigest", "PolicyVersion", "Qualification"} {
		if !database.Migrator().HasColumn(&model.LeadNotifyOutbox{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadNotifyOutbox{}, field); err != nil {
				return fmt.Errorf("add lead notify outbox %s: %w", field, err)
			}
		}
	}
	if !database.Migrator().HasColumn(&model.Clue{}, "DemandID") {
		if err := database.Migrator().AddColumn(&model.Clue{}, "DemandID"); err != nil {
			return fmt.Errorf("add clue demand id: %w", err)
		}
	}
	for _, field := range []string{"NoticeEventID", "DemandID"} {
		if !database.Migrator().HasColumn(&model.LeadNotifyDelivery{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadNotifyDelivery{}, field); err != nil {
				return fmt.Errorf("add lead notify delivery %s: %w", field, err)
			}
		}
	}
	if err := database.AutoMigrate(&model.LeadDemandEvidence{}, &model.LeadNoticeEvent{}); err != nil {
		return fmt.Errorf("migrate lead qualification evidence and events: %w", err)
	}
	return nil
}

func (m *LeadQualificationMigration) Down(context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead qualification migration: db is nil")
	}
	declineTableDrop(m.Version(), "lead_demand_evidence", "lead_notice_events")
	return nil
}
