package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLeadSubjectStreamsMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.AgentSchedulerSlot{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{})
	ctx := context.Background()
	for _, field := range []string{"ConversationScopeID", "SenderID", "Partition", "CommittedHubID"} {
		if err := database.Migrator().DropColumn(&model.LeadAnalysisScope{}, field); err != nil {
			t.Fatalf("drop scope %s: %v", field, err)
		}
	}
	for _, field := range []string{"ReceivedAt", "Partition", "PolicyVersion", "BatchThreshold", "PolicyJSON", "ResultCode"} {
		if err := database.Migrator().DropColumn(&model.LeadAnalysisReceipt{}, field); err != nil {
			t.Fatalf("drop receipt %s: %v", field, err)
		}
	}
	for _, field := range []string{"Partition", "DeadlineAt", "TriggerReason", "PolicyVersion", "SlotNo", "SlotToken", "SlotGeneration", "AnalyzedAt"} {
		if err := database.Migrator().DropColumn(&model.LeadAnalysisCycle{}, field); err != nil {
			t.Fatalf("drop cycle %s: %v", field, err)
		}
	}
	if err := database.Migrator().DropTable(&model.AgentSchedulerSlot{}); err != nil {
		t.Fatalf("drop agent scheduler slots: %v", err)
	}
	migration := NewLeadSubjectStreamsMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("first up: %v", err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("repeat up: %v", err)
	}
	for _, field := range []string{"ConversationScopeID", "SenderID", "Partition", "CommittedHubID"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisScope{}, field) {
			t.Fatalf("scope column missing: %s", field)
		}
	}
	for _, field := range []string{"ReceivedAt", "Partition", "PolicyVersion", "BatchThreshold", "PolicyJSON", "ResultCode"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisReceipt{}, field) {
			t.Fatalf("receipt column missing: %s", field)
		}
	}
	for _, field := range []string{"Partition", "DeadlineAt", "TriggerReason", "PolicyVersion", "SlotNo", "SlotToken", "SlotGeneration", "AnalyzedAt"} {
		if !database.Migrator().HasColumn(&model.LeadAnalysisCycle{}, field) {
			t.Fatalf("cycle column missing: %s", field)
		}
	}
	if !database.Migrator().HasTable(&model.AgentSchedulerSlot{}) {
		t.Fatal("agent scheduler slots table missing")
	}
	if err := migration.Down(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	if !database.Migrator().HasTable(&model.AgentSchedulerSlot{}) {
		t.Fatal("down must retain agent scheduler slots")
	}
}
