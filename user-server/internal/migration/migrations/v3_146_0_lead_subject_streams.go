package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadSubjectStreamsMigration struct{ db *gorm.DB }

var _ migration.Migration = (*LeadSubjectStreamsMigration)(nil)

func NewLeadSubjectStreamsMigration(db *gorm.DB) *LeadSubjectStreamsMigration {
	return &LeadSubjectStreamsMigration{db: db}
}

func (*LeadSubjectStreamsMigration) Version() string { return "v3.146.0" }
func (*LeadSubjectStreamsMigration) Name() string    { return "lead_subject_streams" }
func (*LeadSubjectStreamsMigration) Description() string {
	return "线索主体分流、收据周期范围扩展和调度槽"
}

func (m *LeadSubjectStreamsMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("lead subject streams migration: db is nil")
	}
	database := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, field := range []string{"ConversationScopeID", "SenderID", "Partition", "CommittedHubID"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisScope{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadAnalysisScope{}, field); err != nil {
				return fmt.Errorf("add lead analysis scope %s: %w", field, err)
			}
		}
	}
	for _, field := range []string{"ReceivedAt", "Partition", "PolicyVersion", "BatchThreshold", "PolicyJSON", "ResultCode"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisReceipt{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadAnalysisReceipt{}, field); err != nil {
				return fmt.Errorf("add lead analysis receipt %s: %w", field, err)
			}
		}
	}
	for _, field := range []string{"Partition", "DeadlineAt", "TriggerReason", "PolicyVersion", "SlotNo", "SlotToken", "SlotGeneration", "AnalyzedAt"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisCycle{}, field) {
			if err := database.Migrator().AddColumn(&model.LeadAnalysisCycle{}, field); err != nil {
				return fmt.Errorf("add lead analysis cycle %s: %w", field, err)
			}
		}
	}
	if err := database.AutoMigrate(&model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.AgentSchedulerSlot{}); err != nil {
		return fmt.Errorf("migrate lead subject streams: %w", err)
	}
	if err := database.Exec("UPDATE lead_analysis_receipts SET received_at = created_at WHERE created_at < received_at").Error; err != nil {
		return fmt.Errorf("backfill lead receipt received_at: %w", err)
	}
	return nil
}

func (m *LeadSubjectStreamsMigration) Down(context.Context) error {
	declineTableDrop(m.Version(), "agent_scheduler_slots")
	return nil
}
